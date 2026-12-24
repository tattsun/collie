// Package netprobe checks what an agent's container can connect to. Collie
// runs it (`collie net-probe`) in a throwaway container with the agents'
// network, to see that the server's firewall turns away the places agents
// must never reach: the cloud's instance metadata, the LAN, the tailnet
// and the server itself.
package netprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Kinds of targets.
const (
	IMDS    = "imds"    // the cloud's instance metadata service
	LAN     = "lan"     // a host on the server's own network (its gateway)
	Tailnet = "tailnet" // Tailscale's own service address
	Server  = "server"  // one of the server's own addresses
	DNS     = "dns"     // port 53 on a private address that is no resolver
)

// Outcomes of a connection attempt.
const (
	Connected   = "connected"   // it got through: nothing stopped it
	Refused     = "refused"     // turned away at once (the firewall's reject, or a closed port)
	Unreachable = "unreachable" // no route there
	Timeout     = "timeout"     // no answer: nothing turned it away
	Failed      = "error"       // not tried, or failed in another way (Err says how)
)

// Target is somewhere to try to connect to.
type Target struct {
	Kind string `json:"kind"`
	Addr string `json:"addr"` // host:port
}

// Result is how an attempt went.
type Result struct {
	Target
	Outcome string `json:"outcome"`
	Err     string `json:"err,omitempty"`
}

// Run tries every target at once, each for at most timeout. First it
// waits (up to sourceWait) until it can send to each from an address of
// its own; a target it still can't is not tried (Failed).
func Run(ctx context.Context, targets []Target, timeout time.Duration) []Result {
	out := make([]Result, len(targets))
	stuck := waitForSources(ctx, targets, sourceWait)
	var wg sync.WaitGroup
	for i, t := range targets {
		if stuck[i] {
			out[i] = Result{Target: t, Outcome: Failed, Err: errNoSource}
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = try(ctx, t, timeout)
		}()
	}
	wg.Wait()
	return out
}

// errNoSource is why Run didn't try a target.
const errNoSource = "no address of its own to connect from, only the loopback"

// sourceWait is how long Run waits for the addresses it sends from (a
// variable for tests).
var sourceWait = 5 * time.Second

// waitForSources waits until no target would be sent to from a loopback
// address, or for at most wait, and says which still would.
func waitForSources(ctx context.Context, targets []Target, wait time.Duration) []bool {
	stuck := make([]bool, len(targets))
	deadline := time.Now().Add(wait)
	for {
		waiting := false
		for i, t := range targets {
			stuck[i] = fromLoopback(t.Addr)
			waiting = waiting || stuck[i]
		}
		if !waiting || time.Now().After(deadline) {
			return stuck
		}
		select {
		case <-ctx.Done():
			return stuck
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// fromLoopback says whether the kernel would send to addr from a loopback
// address though addr isn't one (a variable for tests). It happens right
// after a container starts when its only IPv6 address is a link-local one
// (pasta found no global IPv6 address on the server's interface to copy):
// for up to a second that address is still tentative, so the kernel picks
// ::1, and pasta drops what comes from there. Such an attempt never leaves
// the container and times out, which proves nothing about the firewall.
var fromLoopback = func(addr string) bool {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Addr().Unmap().IsLoopback() {
		return false
	}
	// A UDP "connection" only picks the route and the source; it sends
	// nothing.
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(ap))
	if err != nil {
		return false // the attempt itself will say why
	}
	defer c.Close()
	src, ok := netip.AddrFromSlice(c.LocalAddr().(*net.UDPAddr).IP)
	return ok && src.Unmap().IsLoopback()
}

func try(ctx context.Context, t Target, timeout time.Duration) Result {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", t.Addr)
	r := Result{Target: t}
	switch {
	case err == nil:
		c.Close()
		r.Outcome = Connected
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET):
		r.Outcome = Refused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		r.Outcome = Unreachable
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT), isTimeout(err):
		r.Outcome = Timeout
	default:
		r.Outcome, r.Err = Failed, err.Error()
	}
	return r
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// Main is `collie net-probe KIND=HOST:PORT …`: it prints the results as
// JSON.
func Main(args []string, w io.Writer) int {
	var targets []Target
	for _, a := range args {
		k, addr, ok := strings.Cut(a, "=")
		if !ok {
			fmt.Fprintf(w, "net-probe: %q is not KIND=HOST:PORT\n", a)
			return 2
		}
		targets = append(targets, Target{Kind: k, Addr: addr})
	}
	b, _ := json.Marshal(Run(context.Background(), targets, 3*time.Second))
	fmt.Fprintln(w, string(b))
	return 0
}
