package egress

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Proxy is Collie's side: one listener per container (project and user), a
// Unix socket in a directory mounted into that container.
type Proxy struct {
	// Rules returns a project's allowlist; ok is false when the project no
	// longer has one (then nothing gets through).
	Rules func(projectID string) (entries []string, ok bool)
	// Extra, if set, lists what one of a project's containers may reach
	// besides its list (like AgentHosts): the Amazon Bedrock endpoints its
	// user's Claude account uses. Only consulted while the project has a
	// list.
	Extra func(projectID, userID string) []string

	mu   sync.Mutex
	srvs map[string]*listener // by project/user
	logs map[string]*history  // by project

	dialer    net.Dialer
	transport *http.Transport
	local     localAddrs
	anyAddr   bool // tests: let the loopback etc. through

	// The connections kept open for clients (tunnels, forwarded requests
	// and their WebSockets), checked against the list again as it changes.
	cmu   sync.Mutex
	conns map[*conn]bool
	watch sync.Once
}

type listener struct {
	path string
	hs   *http.Server
}

// conn is a connection the proxy keeps open for a client: a CONNECT
// tunnel, or a forwarded request (a WebSocket's included).
type conn struct {
	key       string // the listener's: project/user
	projectID string
	t         target
	addr      netip.Addr // where it connected, once known
	end       func()
}

// How often open connections are checked against their project's list
// (edits also check them at once: Recheck).
const recheckEvery = 2 * time.Second

func NewProxy() *Proxy {
	p := &Proxy{srvs: map[string]*listener{}, logs: map[string]*history{}}
	p.dialer = net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, ControlContext: p.checkAddr}
	p.transport = &http.Transport{
		Proxy:               nil,
		DialContext:         p.dialer.DialContext,
		MaxIdleConns:        64,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 30 * time.Second,
	}
	return p
}

// Most connections a container can have open through the proxy at once.
const maxConns = 512

// Listen serves the project's proxy on the Unix socket at path for one of
// its containers (once per process and socket; again if the socket went
// away).
func (p *Proxy) Listen(path, projectID, userID string) error {
	key := projectID + "/" + userID
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.srvs[key]; l != nil {
		if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 && l.path == path {
			return nil
		}
		_ = l.hs.Close()
		delete(p.srvs, key)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	_ = os.Remove(path) // left over from an earlier run
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	// An old listener closing late must not take the new socket with it.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = os.Chmod(path, 0o600)
	hs := &http.Server{
		Handler:           p.handler(projectID, key),
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       5 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	p.srvs[key] = &listener{path: path, hs: hs}
	go func() { _ = hs.Serve(limitListener(ln, maxConns)) }()
	return nil
}

// Close stops the proxy of a project's container (userID "": all of the
// project's, and its log), and ends the connections it has open.
func (p *Proxy) Close(projectID, userID string) {
	mine := func(key string) bool {
		pid, uid, _ := cutLast(key, "/")
		return pid == projectID && (userID == "" || uid == userID)
	}
	p.mu.Lock()
	for key, l := range p.srvs {
		if mine(key) {
			_ = l.hs.Close()
			_ = os.Remove(l.path)
			delete(p.srvs, key)
		}
	}
	if userID == "" {
		delete(p.logs, projectID)
	}
	p.mu.Unlock()
	p.endWhere(func(c *conn) bool { return mine(c.key) })
}

// Recheck ends the project's open connections that its list no longer
// allows (call it when the list changes; it also runs every few seconds).
func (p *Proxy) Recheck(projectID string) {
	p.endWhere(func(c *conn) bool { return c.projectID == projectID && !p.stillAllowed(c) })
}

func (p *Proxy) recheckAll() {
	lists := map[string]*list{} // each project's looked up once
	p.endWhere(func(c *conn) bool { return !p.allowedBy(c, lists) })
}

type list struct {
	entries []string
	has     bool
}

// stillAllowed checks an open connection as a new one would be: its
// destination against the list as it is now, and the address it went to.
func (p *Proxy) stillAllowed(c *conn) bool { return p.allowedBy(c, nil) }

func (p *Proxy) allowedBy(c *conn, lists map[string]*list) bool {
	if p.Rules == nil {
		return false
	}
	l := lists[c.projectID]
	if l == nil {
		l = &list{}
		l.entries, l.has = p.Rules(c.projectID)
		if lists != nil {
			lists[c.projectID] = l
		}
	}
	entries, has := l.entries, l.has
	if !has {
		return false
	}
	rl, ok := matchRule(entries, c.t)
	if !ok {
		rl, ok = p.matchExtra(c.key, c.t)
	}
	if !ok {
		return false
	}
	if a := c.addr; a.IsValid() && !p.anyAddr {
		if neverReachable(a) || p.local.has(a) || (privateAddr(a) && !rl.prefix.IsValid()) {
			return false
		}
	}
	return true
}

// track notes a connection kept open for a client; untrack it when done.
func (p *Proxy) track(key, projectID string, t target, end func()) *conn {
	p.watch.Do(func() {
		go func() {
			for range time.Tick(recheckEvery) {
				p.recheckAll()
			}
		}()
	})
	c := &conn{key: key, projectID: projectID, t: t, end: end}
	p.cmu.Lock()
	if p.conns == nil {
		p.conns = map[*conn]bool{}
	}
	p.conns[c] = true
	p.cmu.Unlock()
	return c
}

func (p *Proxy) untrack(c *conn) {
	p.cmu.Lock()
	delete(p.conns, c)
	p.cmu.Unlock()
}

func (p *Proxy) setAddr(c *conn, addr net.Addr) {
	ap, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return
	}
	p.cmu.Lock()
	c.addr = ap.Addr().Unmap()
	p.cmu.Unlock()
}

// endWhere ends (and forgets) the open connections f picks. f runs
// without the lock held: it may look up the project's list.
func (p *Proxy) endWhere(f func(*conn) bool) {
	p.cmu.Lock()
	all := make([]conn, 0, len(p.conns))
	ptrs := make([]*conn, 0, len(p.conns))
	for c := range p.conns {
		all = append(all, *c)
		ptrs = append(ptrs, c)
	}
	p.cmu.Unlock()
	for i := range all {
		if f(&all[i]) {
			p.untrack(ptrs[i])
			ptrs[i].end()
		}
	}
}

// CloseUser stops the proxies of a user's containers.
func (p *Proxy) CloseUser(userID string) {
	p.mu.Lock()
	var pids []string
	for key := range p.srvs {
		if pid, uid, _ := cutLast(key, "/"); uid == userID {
			pids = append(pids, pid)
		}
	}
	p.mu.Unlock()
	for _, pid := range pids {
		p.Close(pid, userID)
	}
}

func cutLast(s, sep string) (string, string, bool) {
	for i := len(s) - len(sep); i >= 0; i-- {
		if s[i:i+len(sep)] == sep {
			return s[:i], s[i+len(sep):], true
		}
	}
	return s, "", false
}

func (p *Proxy) handler(projectID, key string) http.Handler {
	fwd := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			// The Host header follows the URL, the destination that was
			// checked.
			pr.Out.Host = ""
		},
		Transport: p.transport,
		ModifyResponse: func(res *http.Response) error {
			p.note(projectID, newTarget(res.Request.URL.Hostname(), urlPort(res.Request)), "")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			p.dialFailed(w, r, projectID, newTarget(r.URL.Hostname(), urlPort(r)), err)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var t target
		if r.Method == http.MethodConnect {
			h, ps, err := net.SplitHostPort(r.Host)
			n, perr := strconv.Atoi(ps)
			if err != nil || perr != nil || n < 1 || n > 65535 {
				http.Error(w, "Collie's proxy: CONNECT needs host:port", http.StatusBadRequest)
				return
			}
			t = newTarget(h, n)
		} else {
			if r.URL.Scheme != "http" || r.URL.Host == "" {
				http.Error(w, "Collie's proxy forwards only http:// URLs and CONNECT", http.StatusBadRequest)
				return
			}
			// After an upgrade the bytes go on as they come, past the
			// Host this request was checked for: only WebSocket's, which
			// stays on that host.
			if u := r.Header.Get("Upgrade"); u != "" && !strings.EqualFold(strings.TrimSpace(u), "websocket") {
				http.Error(w, "Collie's proxy forwards only WebSocket upgrades", http.StatusForbidden)
				return
			}
			t = newTarget(r.URL.Hostname(), urlPort(r))
		}
		var rl rule
		ok := false
		if p.Rules != nil {
			if entries, has := p.Rules(projectID); has {
				rl, ok = matchRule(entries, t)
				if !ok {
					rl, ok = p.matchExtra(key, t)
				}
			}
		}
		if !ok {
			p.note(projectID, t, BlockedList)
			deny(w, r, "Blocked by Collie (not on the project's network allowlist)",
				fmt.Sprintf("Collie: %s is not on this project's network allowlist, so this container can't connect to it. "+
					"The project's owner can allow it in Project → Settings → Network.", t.display()))
			return
		}
		// Only an address listed as such may be on a private network.
		ctx := context.WithValue(r.Context(), privateOK{}, rl.prefix.IsValid())
		if r.Method == http.MethodConnect {
			rule := helloRule{t: t, byAddr: rl.prefix.IsValid()}
			if rule.byAddr {
				// A name asked for through an address must be one the
				// list allows (by name: an address rule says nothing of
				// what is behind it).
				rule.nameOK = func(name string) bool {
					nt := newTarget(name, t.port)
					if r, ok := matchRule(p.entries(projectID), nt); ok && !r.prefix.IsValid() {
						return true
					}
					_, ok := p.matchExtra(key, nt)
					return ok
				}
			}
			p.tunnel(w, r.WithContext(ctx), projectID, key, rule)
			return
		}
		// A forwarded request (a download, a WebSocket) ends when the list
		// stops allowing it: ReverseProxy closes both sides of an upgraded
		// connection when the request's context ends.
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		c := p.track(key, projectID, t, cancel)
		defer p.untrack(c)
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			GotConn: func(i httptrace.GotConnInfo) { p.setAddr(c, i.Conn.RemoteAddr()) },
		})
		fwd.ServeHTTP(w, r.WithContext(ctx))
	})
}

// matchExtra returns the rule of Extra that lets the container (by its
// listener's key) reach t.
func (p *Proxy) matchExtra(key string, t target) (rule, bool) {
	if p.Extra == nil {
		return rule{}, false
	}
	pid, uid, _ := cutLast(key, "/")
	for _, r := range rules(p.Extra(pid, uid)) {
		if r.match(t) {
			return r, true
		}
	}
	return rule{}, false
}

func urlPort(r *http.Request) int {
	if n, err := strconv.Atoi(r.URL.Port()); err == nil {
		return n
	}
	return 80
}

func (t target) display() string {
	return net.JoinHostPort(t.host, strconv.Itoa(t.port))
}

// entries is the project's list as it is now (nil without one).
func (p *Proxy) entries(projectID string) []string {
	if p.Rules == nil {
		return nil
	}
	e, _ := p.Rules(projectID)
	return e
}

// tunnel connects the client to rule's target, for what rule allows
// (tls.go).
func (p *Proxy) tunnel(w http.ResponseWriter, r *http.Request, projectID, key string, rule helloRule) {
	t := rule.t
	up, err := p.dialer.DialContext(r.Context(), "tcp", t.display())
	if err != nil {
		p.dialFailed(w, r, projectID, t, err)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "Collie's proxy: can't tunnel this connection", http.StatusInternalServerError)
		return
	}
	c, brw, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	// The tunnel lasts only while the list allows it.
	tc := p.track(key, projectID, t, func() {
		c.Close()
		up.Close()
	})
	p.setAddr(tc, up.RemoteAddr())
	defer p.untrack(tc)
	if !p.stillAllowed(tc) {
		// The list changed while connecting.
		c.Close()
		up.Close()
		return
	}
	_ = c.SetDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		c.Close()
		up.Close()
		return
	}
	if asked, err := p.handshake(c, brw.Reader, up, rule); err != nil {
		if refusal(err) {
			p.noteAsked(projectID, t, BlockedTLS, asked)
			refuseTunnel(c, t, err)
		} else {
			p.note(projectID, t, "")
		}
		c.Close()
		up.Close()
		return
	}
	p.note(projectID, t, "")
	Pipe(c, up)
}

// How long a tunnel's TLS handshake may take to get as far as the server's
// hello (both hellos come at once from a client and server that speak
// TLS).
var helloTimeout = 15 * time.Second

// handshake passes the tunnel's TLS handshake on as far as the server's
// hello, checking each hello of the client's before it goes on (tls.go);
// then what either side sent past that, for Pipe to carry on from. cr is
// what reads the client. asked is the server name a refused hello asked
// for.
func (p *Proxy) handshake(c net.Conn, cr *bufio.Reader, up net.Conn, rule helloRule) (asked string, err error) {
	_ = c.SetDeadline(time.Now().Add(helloTimeout))
	_ = up.SetDeadline(time.Now().Add(helloTimeout))
	defer func() {
		_ = c.SetDeadline(time.Time{})
		_ = up.SetDeadline(time.Time{})
	}()
	ur := bufio.NewReader(up)
	// A private address on the list (only an address listed as such
	// reaches one: a NAS, a database on the LAN) is where the bytes go,
	// whatever they say; no shared front stands there.
	if !(rule.byAddr && privateAddr(rule.t.addr)) {
		hello, name, err := checkHello(cr, rule)
		if err != nil {
			return name, err
		}
		if _, err := up.Write(hello); err != nil {
			return "", err
		}
		srv, retry, err := serverHello(ur)
		if len(srv) > 0 {
			if _, werr := c.Write(srv); werr != nil {
				return "", werr
			}
		}
		if err != nil {
			return "", err
		}
		if retry {
			again, name, err := secondHello(cr, rule)
			if err != nil {
				return name, err
			}
			if _, err := up.Write(again); err != nil {
				return "", err
			}
		}
	}
	for _, x := range []struct {
		from *bufio.Reader
		to   net.Conn
	}{{cr, up}, {ur, c}} {
		if n := x.from.Buffered(); n > 0 {
			b, _ := x.from.Peek(n)
			if _, err := x.to.Write(b); err != nil {
				return "", err
			}
		}
	}
	return "", nil
}

// refusal: err is a hello the tunnel refuses (not just a connection that
// ended).
func refusal(err error) bool {
	for _, e := range []error{errNotTLS, errPlainHTTP, errBadHello, errOtherName, errNoName, errHiddenName, errNoHello} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// refuseTunnel tells the client why its tunnel ends: plain HTTP gets an
// HTTP answer, a TLS hello an alert.
func refuseTunnel(c net.Conn, t target, err error) {
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	switch {
	case errors.Is(err, errPlainHTTP):
		msg := fmt.Sprintf("Collie: a tunnel to %s carries only TLS (https://). Send plain http:// requests to the proxy as they are, "+
			"without CONNECT.\n", t.display())
		fmt.Fprintf(c, "HTTP/1.1 403 Blocked by Collie (only TLS through a tunnel)\r\nContent-Type: text/plain; charset=utf-8\r\n"+
			"Content-Length: %d\r\nConnection: close\r\n\r\n%s", len(msg), msg)
	case errors.Is(err, errNotTLS), errors.Is(err, errNoHello):
	default:
		_, _ = c.Write(alertFor(err))
	}
}

func (p *Proxy) dialFailed(w http.ResponseWriter, r *http.Request, projectID string, t target, err error) {
	var be *blockedAddrError
	if errors.As(err, &be) {
		p.note(projectID, t, BlockedAddress)
		deny(w, r, "Blocked by Collie (private or local address)",
			fmt.Sprintf("Collie: %s is at %s, which this container may not reach (loopback, this server, or a private network). "+
				"Private addresses can be allowed by listing the address itself.", t.display(), be.addr))
		return
	}
	p.note(projectID, t, "")
	http.Error(w, "Collie's proxy: "+err.Error(), http.StatusBadGateway)
}

// deny refuses a request with 403. For CONNECT the reason also goes in the
// status line: many clients show only that when a tunnel fails.
func deny(w http.ResponseWriter, r *http.Request, reason, msg string) {
	if hj, ok := w.(http.Hijacker); ok && r.Method == http.MethodConnect {
		if c, _, err := hj.Hijack(); err == nil {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(10 * time.Second))
			fmt.Fprintf(c, "HTTP/1.1 403 %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s\n",
				reason, len(msg)+1, msg)
			return
		}
	}
	http.Error(w, msg, http.StatusForbidden)
}

// Pipe copies between two connections in both directions until both sides
// are done, then closes them.
func Pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	cp := func(dst, src net.Conn) {
		defer wg.Done()
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = dst.Close()
		}
	}
	wg.Add(2)
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
	a.Close()
	b.Close()
}

// ---- addresses ----

type privateOK struct{}

type blockedAddrError struct{ addr netip.Addr }

func (e *blockedAddrError) Error() string { return "blocked address " + e.addr.String() }

// checkAddr runs for every address the proxy is about to connect to (after
// name resolution, so a name can't be pointed somewhere else later).
func (p *Proxy) checkAddr(ctx context.Context, network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	a := ap.Addr().Unmap()
	if p.anyAddr {
		return nil
	}
	ok, _ := ctx.Value(privateOK{}).(bool)
	if neverReachable(a) || p.local.has(a) || (privateAddr(a) && !ok) {
		return &blockedAddrError{a}
	}
	return nil
}

var (
	cgnat     = netip.MustParsePrefix("100.64.0.0/10") // incl. tailnets
	thisNet   = netip.MustParsePrefix("0.0.0.0/8")
	ietf      = netip.MustParsePrefix("192.0.0.0/24")
	bench     = netip.MustParsePrefix("198.18.0.0/15")
	reserved4 = netip.MustParsePrefix("240.0.0.0/4")
	siteLocal = netip.MustParsePrefix("fec0::/10")
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	nat64Loc  = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour = netip.MustParsePrefix("2002::/16")
	v4Compat  = netip.MustParsePrefix("::/96")
)

// embeddedV4 is the IPv4 address an IPv6 one carries: NAT64's, 6to4's,
// and the old IPv4-compatible form's (::a.b.c.d).
func embeddedV4(a netip.Addr) (netip.Addr, bool) {
	if !a.Is6() || a.Is4In6() {
		return netip.Addr{}, false
	}
	b := a.As16()
	switch {
	case nat64.Contains(a), v4Compat.Contains(a) && a.Compare(netip.MustParseAddr("::1")) > 0:
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// neverReachable: the loopback, link-local (incl. cloud metadata services)
// and addresses that aren't a single host.
func neverReachable(a netip.Addr) bool {
	if v4, ok := embeddedV4(a); ok {
		return neverReachable(v4) || privateAddr(v4)
	}
	return !a.IsGlobalUnicast() || thisNet.Contains(a) || reserved4.Contains(a) || nat64Loc.Contains(a)
}

// privateAddr: private networks (LAN, tailnet, …).
func privateAddr(a netip.Addr) bool {
	return a.IsPrivate() || cgnat.Contains(a) || ietf.Contains(a) || bench.Contains(a) || siteLocal.Contains(a)
}

// localAddrs are this server's own addresses, looked up again every few
// seconds.
type localAddrs struct {
	mu  sync.Mutex
	at  time.Time
	set map[netip.Addr]bool
}

func (l *localAddrs) has(a netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.set == nil || time.Since(l.at) > 10*time.Second {
		l.set = map[netip.Addr]bool{}
		l.at = time.Now()
		addrs, _ := net.InterfaceAddrs()
		for _, ad := range addrs {
			if pn, ok := ad.(*net.IPNet); ok {
				if x, ok := netip.AddrFromSlice(pn.IP); ok {
					l.set[x.Unmap()] = true
				}
			}
		}
	}
	return l.set[a]
}

// ---- recent connections ----

// Why a connection was refused.
const (
	BlockedList    = "list"    // not on the allowlist
	BlockedAddress = "address" // on it, but at a private or local address
	// BlockedTLS: a tunnel to it carried something other than TLS for
	// that name (plain HTTP, TLS for another name or none, a hidden one).
	BlockedTLS = "tls"
)

// Entry is one destination a project's containers asked for recently.
type Entry struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Blocked string `json:"blocked,omitempty"`
	// Asked: the server name a tunnel refused for TLS asked for, when it
	// named another (the clearest sign of something reaching elsewhere).
	Asked string `json:"asked,omitempty"`
	Count int    `json:"count"`
	Last  int64  `json:"last"` // unix ms
}

const maxEntries = 200

type history struct {
	byKey map[string]*Entry
}

func (p *Proxy) note(projectID string, t target, blocked string) {
	p.noteAsked(projectID, t, blocked, "")
}

// noteAsked is note for a tunnel refused for TLS that asked for another
// server name.
func (p *Proxy) noteAsked(projectID string, t target, blocked, asked string) {
	if asked == t.host {
		asked = ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	h := p.logs[projectID]
	if h == nil {
		h = &history{byKey: map[string]*Entry{}}
		p.logs[projectID] = h
	}
	key := t.display() + " " + blocked + " " + asked
	e := h.byKey[key]
	if e == nil {
		if len(h.byKey) >= maxEntries {
			var oldest string
			for k, x := range h.byKey {
				if oldest == "" || x.Last < h.byKey[oldest].Last {
					oldest = k
				}
			}
			delete(h.byKey, oldest)
		}
		e = &Entry{Host: t.host, Port: t.port, Blocked: blocked, Asked: asked}
		h.byKey[key] = e
	}
	e.Count++
	e.Last = time.Now().UnixMilli()
}

// Recent lists the destinations a project's containers asked for since
// Collie started (the most recent first).
func (p *Proxy) Recent(projectID string) []Entry {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []Entry{}
	if h := p.logs[projectID]; h != nil {
		for _, e := range h.byKey {
			out = append(out, *e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

// ---- limits ----

func limitListener(ln net.Listener, n int) net.Listener {
	return &limited{Listener: ln, sem: make(chan struct{}, n)}
}

type limited struct {
	net.Listener
	sem chan struct{}
}

func (l *limited) Accept() (net.Conn, error) {
	l.sem <- struct{}{}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.sem
		return nil, err
	}
	return &limitedConn{Conn: c, release: func() { <-l.sem }}, nil
}

type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

// CloseWrite lets Pipe half-close a hijacked connection.
func (c *limitedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Conn.Close()
}

// ---- inside the container ----

// Bridge runs inside a container on an allowlist (which has no network):
// it listens on addr, the proxy address its programs are given, and
// connects each client to Collie's proxy through the Unix socket.
func Bridge(sock, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serveBridge(ln, sock)
}

func serveBridge(ln net.Listener, sock string) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) {
				time.Sleep(100 * time.Millisecond)
			}
			continue
		}
		go func() {
			u, err := net.Dial("unix", sock)
			if err != nil {
				c.Close()
				return
			}
			Pipe(c, u)
		}()
	}
}
