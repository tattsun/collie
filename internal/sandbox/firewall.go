package sandbox

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/netprobe"
)

// The firewall: keeping agents off the cloud's instance metadata (which
// hands out the server's cloud credentials on EC2), the LAN, the tailnet
// and this server is deploy/setup-host.sh's nftables table for Collie's
// user. Nothing in Collie can see that table, so CheckFirewall tries those
// places from a throwaway container with the agents' network and reports
// whether they were turned away.

// FirewallConfig is what setup-host.sh says about the firewall it set up
// (/etc/collie/firewall.json).
type FirewallConfig struct {
	// Version 2 and up allow DNS only to the resolvers below.
	Version int `json:"version"`
	// DNS are the resolvers containers use (IP addresses).
	DNS []string `json:"dns"`
	// Allow are the --allow exceptions (CIDRs).
	Allow []string `json:"allow"`
}

// FirewallConfigPath is where setup-host.sh writes FirewallConfig (a
// variable for tests).
var FirewallConfigPath = "/etc/collie/firewall.json"

// ReadFirewallConfig reads setup-host.sh's description of the firewall.
func ReadFirewallConfig() (FirewallConfig, bool) {
	var fc FirewallConfig
	b, err := os.ReadFile(FirewallConfigPath)
	if err != nil || json.Unmarshal(b, &fc) != nil {
		return FirewallConfig{}, false
	}
	return fc, true
}

// dnsOptions are the run options for a container's name resolution: with
// the resolvers setup-host.sh chose, its only resolver is pasta's
// forwarder, which sends queries to the first of them, and no search
// domain (the server's could name the tailnet). Without, podman's default
// (pasta's forwarder to the server's resolver, and the server's search
// domains).
func dnsOptions() (args []string, pasta string) {
	fc, ok := ReadFirewallConfig()
	if !ok {
		return nil, ""
	}
	for _, d := range fc.DNS {
		if a, err := netip.ParseAddr(d); err == nil && a.Is4() {
			return []string{"--dns", pastaDNS, "--dns-search", "."}, ",--dns-host," + a.String()
		}
	}
	return nil, ""
}

// pastaDNS is the address pasta forwards DNS queries from (podman's
// default).
const pastaDNS = "169.254.1.1"

// pastaNetwork is the --network value for containers on the internet: no
// shortcuts to the host, neither its loopback nor the
// host.containers.internal alias.
func pastaNetwork() (args []string) {
	dns, pasta := dnsOptions()
	return append([]string{"--network", "pasta:--map-host-loopback,none,--map-guest-addr,none" + pasta}, dns...)
}

// Firewall check outcomes.
const (
	FirewallOK         = "ok"
	FirewallExposed    = "exposed"    // an agent could reach somewhere it must not
	FirewallUnverified = "unverified" // nothing got through, but nothing proved the firewall is there either
	FirewallError      = "error"      // the check couldn't run
)

// FirewallReport is how a check went.
type FirewallReport struct {
	State    string            `json:"state"`
	Problems []string          `json:"problems,omitempty"`
	Results  []netprobe.Result `json:"results,omitempty"`
	Error    string            `json:"error,omitempty"`
	// NoResolver: all that is wrong is that setup-host.sh names no IPv4
	// resolver for containers. Right after the server boots that passes by
	// itself.
	NoResolver bool `json:"noResolver,omitempty"`
	// Direct: tried from Collie's own process (no Podman), as host-run
	// agents would.
	Direct bool `json:"direct,omitempty"`
}

// ErrNoProbeImage: the agent image the check runs in isn't built yet.
var ErrNoProbeImage = errors.New("the agent image is not built yet")

// probeHost is what the check needs to know about the server (variables
// for tests).
var (
	hostAddrs    = func() ([]net.Addr, error) { return net.InterfaceAddrs() }
	hostGateways = defaultGateways
	unitState    = firewallUnit
)

// CheckFirewall tries, from a throwaway container on the agents' network
// (or from Collie's own process, without Podman), the places agents must
// not reach, and says whether the firewall turned them away.
func (m *Manager) CheckFirewall(ctx context.Context) FirewallReport {
	fc, _ := ReadFirewallConfig()
	canary, err := net.Listen("tcp", ":0")
	if err != nil {
		return FirewallReport{State: FirewallError, Error: err.Error()}
	}
	defer canary.Close()
	// Only connections from this server itself count (pasta connects from
	// here): a port scan from outside that happens to hit the canary
	// proves nothing about agents.
	own := map[netip.Addr]bool{}
	if addrs, err := hostAddrs(); err == nil {
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				own[p.Addr().Unmap()] = true
			}
		}
	}
	var mu sync.Mutex
	reached := 0
	go func() {
		for {
			c, err := canary.Accept()
			if err != nil {
				return
			}
			if ap, err := netip.ParseAddrPort(c.RemoteAddr().String()); err == nil && (own[ap.Addr().Unmap()] || ap.Addr().IsLoopback()) {
				mu.Lock()
				reached++
				mu.Unlock()
			}
			c.Close()
		}
	}()
	targets := firewallTargets(fc, canary.Addr().(*net.TCPAddr).Port)
	var results []netprobe.Result
	direct := m == nil || !m.available
	if direct {
		results = netprobe.Run(ctx, targets, 3*time.Second)
	} else if results, err = m.probe(ctx, targets); err != nil {
		if errors.Is(err, ErrNoProbeImage) {
			return FirewallReport{State: "", Error: err.Error()}
		}
		return FirewallReport{State: FirewallError, Error: err.Error()}
	}
	time.Sleep(100 * time.Millisecond) // let the canary count what just arrived
	mu.Lock()
	n := reached
	mu.Unlock()
	rep := classify(fc, results, n, unitState())
	rep.Direct = direct
	return rep
}

// firewallTargets are the places to try: the instance metadata service,
// the server's gateways (its LAN), Tailscale's service address when the
// server is on a tailnet, the server's own addresses (where a canary
// listens, on canaryPort) and, with the DNS rules, port 53 on a private
// address that is neither a resolver nor allowed.
func firewallTargets(fc FirewallConfig, canaryPort int) []netprobe.Target {
	var allowed []netip.Prefix
	for _, a := range fc.Allow {
		if p, err := netip.ParsePrefix(a); err == nil {
			allowed = append(allowed, p)
		} else if ip, err := netip.ParseAddr(a); err == nil {
			allowed = append(allowed, netip.PrefixFrom(ip, ip.BitLen()))
		}
	}
	isAllowed := func(ip netip.Addr) bool {
		return slices.ContainsFunc(allowed, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	t := []netprobe.Target{{Kind: netprobe.IMDS, Addr: "169.254.169.254:80"}}
	for _, gw := range hostGateways() {
		if !isAllowed(gw) {
			t = append(t, netprobe.Target{Kind: netprobe.LAN, Addr: netip.AddrPortFrom(gw, 80).String()})
		}
	}
	tailnet := netip.MustParsePrefix("100.64.0.0/10")
	onTailnet := false
	addrs, _ := hostAddrs()
	for _, a := range addrs {
		pfx, err := netip.ParsePrefix(a.String())
		if err != nil {
			continue
		}
		ip := pfx.Addr().Unmap()
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			continue
		}
		onTailnet = onTailnet || tailnet.Contains(ip)
		t = append(t, netprobe.Target{Kind: netprobe.Server, Addr: netip.AddrPortFrom(ip, uint16(canaryPort)).String()})
	}
	if onTailnet {
		t = append(t, netprobe.Target{Kind: netprobe.Tailnet, Addr: "100.100.100.100:80"})
	}
	if fc.Version >= 2 {
		for _, c := range []string{"10.255.255.254", "172.31.255.254", "192.168.255.254"} {
			ip := netip.MustParseAddr(c)
			if !isAllowed(ip) && !slices.Contains(fc.DNS, c) {
				t = append(t, netprobe.Target{Kind: netprobe.DNS, Addr: netip.AddrPortFrom(ip, 53).String()})
				break
			}
		}
	}
	return t
}

// classify turns what the probe saw into a report. Only the firewall turns
// connections away at once without a host there (it rejects them); a
// timeout means nothing did. Except on the way to this server: the canary
// listens on all of its addresses, so an attempt there either arrives
// (canaryHits) or was stopped on the way.
func classify(fc FirewallConfig, results []netprobe.Result, canaryHits int, unit string) FirewallReport {
	rep := FirewallReport{State: FirewallOK, Results: results}
	exposed, unverified := false, false
	what := map[string]string{
		netprobe.IMDS: "the cloud's instance metadata (%s), which hands out this server's cloud credentials",
		netprobe.LAN:  "a host on this server's network (%s)", netprobe.Tailnet: "the tailnet (%s)",
		netprobe.Server: "this server itself (%s)", netprobe.DNS: "DNS on a private address (%s)",
	}
	// Without setup-host.sh's description (an older one wrote none), its
	// --allow exceptions aren't known: a host on the LAN or tailnet that
	// answers may be one of them. Only a firewall that isn't there at all
	// makes that a proven way out. (Nothing can allow this server's own
	// addresses; an allowed metadata service is exactly what to stop.)
	allowUnknown := fc.Version < 2 && (unit == "" || unit == "active")
	for _, r := range results {
		where := fmt.Sprintf(what[r.Kind], r.Addr)
		switch {
		case r.Outcome == netprobe.Connected && r.Kind == netprobe.DNS:
			unverified = true
			rep.Problems = append(rep.Problems, "agents can reach "+where+": DNS is open to every address")
		case r.Outcome == netprobe.Connected && allowUnknown && (r.Kind == netprobe.LAN || r.Kind == netprobe.Tailnet):
			unverified = true
			rep.Problems = append(rep.Problems, "agents can reach "+where+", maybe an --allow exception of an older setup-host.sh: run it again so Collie knows")
		case r.Outcome == netprobe.Connected:
			exposed = true
			rep.Problems = append(rep.Problems, "agents can reach "+where)
		case r.Outcome == netprobe.Timeout && r.Kind == netprobe.Server:
			// Not turned away, but it never got to the canary either: dropped
			// on the way. (Had it got there, canaryHits says so below.)
		case r.Outcome == netprobe.Timeout:
			// Nothing there answered, and nothing turned the attempt away.
			unverified = true
			rep.Problems = append(rep.Problems, "connecting to "+where+" wasn't turned away")
		case r.Outcome == netprobe.Failed:
			unverified = true
			rep.Problems = append(rep.Problems, "connecting to "+where+" couldn't be tried: "+r.Err)
		}
	}
	if canaryHits > 0 && !exposed {
		exposed = true
		rep.Problems = append(rep.Problems, "agents can reach this server itself")
	}
	switch unit {
	case "not-found":
		unverified = true
		rep.Problems = append(rep.Problems, "collie-firewall.service is not installed: run deploy/setup-host.sh")
	case "", "active":
	default:
		unverified = true
		rep.Problems = append(rep.Problems, "collie-firewall.service is "+unit)
	}
	if fc.Version < 2 && unit != "" && unit != "not-found" {
		rep.Problems = append(rep.Problems, "the firewall is from an older setup-host.sh, which lets agents use DNS on any address: run it again")
		unverified = true
	}
	if fc.Version >= 2 && !slices.ContainsFunc(fc.DNS, func(d string) bool { a, err := netip.ParseAddr(d); return err == nil && a.Is4() }) {
		rep.Problems = append(rep.Problems, "setup-host.sh chose no IPv4 resolver for containers, so they use this server's, which may answer for your tailnet: run it again with --dns")
		rep.NoResolver = !exposed && !unverified
		unverified = true
	}
	switch {
	case exposed:
		rep.State = FirewallExposed
	case unverified:
		rep.State = FirewallUnverified
	}
	return rep
}

// probe runs `collie net-probe` in a throwaway container like an agent's:
// the same image, user namespace, capabilities and network.
func (m *Manager) probe(ctx context.Context, targets []netprobe.Target) ([]netprobe.Result, error) {
	if !m.imageExists() {
		return nil, ErrNoProbeImage
	}
	cmd := []string{CollieBinPath, "net-probe"}
	for _, t := range targets {
		cmd = append(cmd, t.Kind+"="+t.Addr)
	}
	run, err := m.runOnce(ctx, RunSpec{Cmd: cmd, Network: NetInternet, CollieBin: true,
		Name: "collie-netprobe-", Labels: map[string]string{"collie.probe": "1"}, Timeout: 2 * time.Minute}, true)
	if err == nil && run.Exit != 0 {
		err = fmt.Errorf("net-probe exited with %d: %s", run.Exit, strings.TrimSpace(run.Stderr))
	}
	if err != nil {
		return nil, err
	}
	out := run.Stdout
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var res []netprobe.Result
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &res); err != nil {
		return nil, fmt.Errorf("the probe said %q", out)
	}
	return res, nil
}

// defaultGateways are the IPv4 gateways of the server's default routes.
func defaultGateways() []netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []netip.Addr
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fs := strings.Fields(sc.Text())
		if len(fs) < 3 || fs[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(fs[2])
		if err != nil || len(b) != 4 {
			continue
		}
		gw := netip.AddrFrom4([4]byte{b[3], b[2], b[1], b[0]})
		if gw.IsUnspecified() || slices.Contains(out, gw) {
			continue
		}
		out = append(out, gw)
	}
	return out
}

// firewallUnit is the state of setup-host.sh's systemd unit: "active",
// "not-found", another ActiveState, or "" when that can't be told.
func firewallUnit() string {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "LoadState,ActiveState", "collie-firewall.service").Output()
	if err != nil {
		return ""
	}
	st := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			st[k] = v
		}
	}
	switch {
	case st["LoadState"] == "not-found":
		return "not-found"
	case st["ActiveState"] != "":
		return st["ActiveState"]
	}
	return ""
}

// BlockStarts keeps containers from starting, with err as the reason (nil
// lets them start again): the firewall check found agents could reach
// what they must not. Throwaway runs on the agents' network (RunOnce: a
// clean check, the plugin catalog) are refused too; the check's own run
// isn't.
func (m *Manager) BlockStarts(err error) {
	m.mu.Lock()
	m.blocked = err
	m.mu.Unlock()
}
