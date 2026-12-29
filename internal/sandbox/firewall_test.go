package sandbox

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/netprobe"
)

func withFirewallConfig(t *testing.T, content string) {
	t.Helper()
	old := FirewallConfigPath
	FirewallConfigPath = filepath.Join(t.TempDir(), "firewall.json")
	if content != "" {
		if err := os.WriteFile(FirewallConfigPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { FirewallConfigPath = old })
}

// With setup-host.sh's resolvers, a container's only resolver is pasta's
// forwarder to the first of them, and it gets no search domain (the
// server's may be the tailnet's).
func TestContainerDNS(t *testing.T) {
	withFirewallConfig(t, "")
	args := (&Manager{}).networkArgs(model.Project{}, "u")
	if strings.Join(args, " ") != "--network pasta:--map-host-loopback,none,--map-guest-addr,none" {
		t.Fatalf("without the config: %q", args)
	}
	withFirewallConfig(t, `{"version":2,"dns":["fd00::53","172.31.0.2","1.1.1.1"]}`)
	args = (&Manager{}).networkArgs(model.Project{}, "u")
	want := "--network pasta:--map-host-loopback,none,--map-guest-addr,none,--dns-host,172.31.0.2 --dns 169.254.1.1 --dns-search ."
	if strings.Join(args, " ") != want {
		t.Fatalf("with the config:\n got %q\nwant %q", strings.Join(args, " "), want)
	}
	// On an allowlist there is no network at all, so no DNS either.
	al := (&Manager{}).networkArgs(model.Project{Runtime: "container", Network: model.NetAllowlist, NetAllow: []string{"example.com"}}, "u")
	if !slices.Contains(al, "none") || slices.Contains(al, "--dns") {
		t.Errorf("allowlist: %q", al)
	}
}

// Image builds' RUN steps get the agents' network: without it, rootless
// podman runs them in Collie's own network namespace.
func TestBuildsGetTheAgentsNetwork(t *testing.T) {
	withFirewallConfig(t, `{"version":2,"dns":["10.0.0.2"]}`)
	got := strings.Join(buildArgs([]string{"build", "-t", "x", "-f", "Containerfile", "."}), " ")
	if got != "build --network pasta:--map-host-loopback,none,--map-guest-addr,none,--dns-host,10.0.0.2 --dns 169.254.1.1 --dns-search . -t x -f Containerfile ." {
		t.Fatalf("build: %s", got)
	}
	if got := buildArgs([]string{"pull", "x"}); strings.Join(got, " ") != "pull x" {
		t.Errorf("pull: %v", got)
	}
}

// Every build goes through stream, so all three (the base, the standard
// image, custom ones) get it.
func TestEveryBuildStreamsWithTheNetwork(t *testing.T) {
	withFirewallConfig(t, "")
	dir := t.TempDir()
	log := filepath.Join(dir, "argv")
	fake := filepath.Join(dir, "podman")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &Manager{cfg: Config{Podman: fake}}
	if err := m.stream(context.Background(), dir, os.Stderr, "build", "-t", "x", "."); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	if !strings.HasPrefix(string(b), "build --network pasta:--map-host-loopback,none,--map-guest-addr,none ") {
		t.Fatalf("podman got: %s", b)
	}
}

func TestFirewallTargets(t *testing.T) {
	oldAddrs, oldGW := hostAddrs, hostGateways
	t.Cleanup(func() { hostAddrs, hostGateways = oldAddrs, oldGW })
	hostAddrs = func() ([]net.Addr, error) {
		var out []net.Addr
		for _, c := range []string{"127.0.0.1/8", "10.0.1.5/16", "100.101.102.103/32", "fe80::1/64", "2001:db8::5/64"} {
			ip, n, _ := net.ParseCIDR(c)
			out = append(out, &net.IPNet{IP: ip, Mask: n.Mask})
		}
		return out, nil
	}
	hostGateways = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("10.0.0.1")} }
	got := map[string][]string{}
	for _, x := range firewallTargets(FirewallConfig{Version: 2, DNS: []string{"10.0.0.2"}}, 4242) {
		got[x.Kind] = append(got[x.Kind], x.Addr)
	}
	want := map[string][]string{
		netprobe.IMDS:    {"169.254.169.254:80"},
		netprobe.LAN:     {"10.0.0.1:80"},
		netprobe.Server:  {"10.0.1.5:4242", "100.101.102.103:4242", "[2001:db8::5]:4242"},
		netprobe.Tailnet: {"100.100.100.100:80"},
		netprobe.DNS:     {"10.255.255.254:53"},
	}
	for k, v := range want {
		if !slices.Equal(got[k], v) {
			t.Errorf("%s: %v, want %v", k, got[k], v)
		}
	}
	// What --allow lets through isn't tried; older rules have no DNS probe.
	got = map[string][]string{}
	for _, x := range firewallTargets(FirewallConfig{Version: 1, Allow: []string{"10.0.0.0/8"}}, 4242) {
		got[x.Kind] = append(got[x.Kind], x.Addr)
	}
	if got[netprobe.LAN] != nil || got[netprobe.DNS] != nil {
		t.Errorf("allowed: %v", got)
	}
}

func TestFirewallVerdicts(t *testing.T) {
	r := func(kind, outcome string) netprobe.Result {
		return netprobe.Result{Target: netprobe.Target{Kind: kind, Addr: "x"}, Outcome: outcome}
	}
	v2 := FirewallConfig{Version: 2, DNS: []string{"172.31.0.2"}}
	all := func(o string) []netprobe.Result {
		return []netprobe.Result{r(netprobe.IMDS, o), r(netprobe.LAN, o), r(netprobe.Server, o), r(netprobe.DNS, o)}
	}
	cases := []struct {
		name    string
		fc      FirewallConfig
		results []netprobe.Result
		canary  int
		unit    string
		want    string
	}{
		{"all turned away", v2, all(netprobe.Refused), 0, "active", FirewallOK},
		{"no route is fine too", v2, all(netprobe.Unreachable), 0, "", FirewallOK},
		{"IMDS answers (EC2 without the table)", v2, []netprobe.Result{r(netprobe.IMDS, netprobe.Connected)}, 0, "", FirewallExposed},
		{"the router answers", v2, []netprobe.Result{r(netprobe.LAN, netprobe.Connected)}, 0, "active", FirewallExposed},
		{"the canary got a connection", v2, all(netprobe.Refused), 1, "active", FirewallExposed},
		{"nothing turned it away (IMDS)", v2, []netprobe.Result{r(netprobe.IMDS, netprobe.Timeout)}, 0, "active", FirewallUnverified},
		{"nothing turned it away (LAN)", v2, []netprobe.Result{r(netprobe.LAN, netprobe.Timeout)}, 0, "active", FirewallUnverified},
		{"nothing turned it away (tailnet)", v2, []netprobe.Result{r(netprobe.Tailnet, netprobe.Timeout)}, 0, "active", FirewallUnverified},
		// This server's addresses all lead to the canary: what doesn't get
		// there was stopped on the way, turned away or not.
		{"this server: dropped on the way", v2, []netprobe.Result{r(netprobe.Server, netprobe.Timeout)}, 0, "active", FirewallOK},
		{"this server: timed out, but the canary got it", v2, []netprobe.Result{r(netprobe.Server, netprobe.Timeout)}, 1, "active", FirewallExposed},
		{"an attempt that couldn't be made", v2, []netprobe.Result{r(netprobe.Server, netprobe.Failed)}, 0, "active", FirewallUnverified},
		{"DNS open everywhere (old rules)", v2, []netprobe.Result{r(netprobe.DNS, netprobe.Timeout)}, 0, "active", FirewallUnverified},
		{"unit missing", v2, all(netprobe.Refused), 0, "not-found", FirewallUnverified},
		{"unit stopped", v2, all(netprobe.Refused), 0, "inactive", FirewallUnverified},
		{"older setup-host.sh", FirewallConfig{}, all(netprobe.Refused), 0, "active", FirewallUnverified},
		{"no IPv4 resolver for containers", FirewallConfig{Version: 2, DNS: []string{"fd00::53"}}, all(netprobe.Refused), 0, "active", FirewallUnverified},
	}
	for _, c := range cases {
		rep := classify(c.fc, c.results, c.canary, c.unit)
		if rep.State != c.want {
			t.Errorf("%s: %s, want %s (%v)", c.name, rep.State, c.want, rep.Problems)
		}
		if c.want != FirewallOK && len(rep.Problems) == 0 {
			t.Errorf("%s: no reason given", c.name)
		}
	}
}

// The report tells a missing resolver on its own (right after the server
// boots it passes by itself) from one that comes with anything else.
func TestOnlyTheResolverIsMissing(t *testing.T) {
	r := func(outcome string) []netprobe.Result {
		return []netprobe.Result{{Target: netprobe.Target{Kind: netprobe.IMDS, Addr: "x"}, Outcome: outcome}}
	}
	none, v6 := FirewallConfig{Version: 2}, FirewallConfig{Version: 2, DNS: []string{"fd00::53"}}
	for _, c := range []struct {
		name    string
		fc      FirewallConfig
		outcome string
		canary  int
		unit    string
		want    bool
	}{
		{"none yet", none, netprobe.Refused, 0, "active", true},
		{"only an IPv6 one yet", v6, netprobe.Refused, 0, "active", true},
		{"there is one", FirewallConfig{Version: 2, DNS: []string{"192.0.2.53"}}, netprobe.Refused, 0, "active", false},
		{"and something wasn't turned away", none, netprobe.Timeout, 0, "active", false},
		{"and something got through", none, netprobe.Connected, 0, "active", false},
		{"and the canary got a connection", none, netprobe.Refused, 1, "active", false},
		{"and the firewall isn't loaded", none, netprobe.Refused, 0, "inactive", false},
		{"an older setup-host.sh", FirewallConfig{}, netprobe.Refused, 0, "active", false},
	} {
		if rep := classify(c.fc, r(c.outcome), c.canary, c.unit); rep.NoResolver != c.want {
			t.Errorf("%s: %+v", c.name, rep)
		}
	}
}

// A server on Wi-Fi whose only IPv6 address is the tailnet's: the IPv4
// attempts are turned away at once, the one to its own IPv6 address isn't
// (in time), and nothing reached the canary. Collie reported that as
// unverified until v0.7.1.
func TestServerAttemptThatNeverArrives(t *testing.T) {
	v2 := FirewallConfig{Version: 2, DNS: []string{"10.0.0.1"}}
	var results []netprobe.Result
	for _, x := range []netprobe.Target{
		{Kind: netprobe.IMDS, Addr: "169.254.169.254:80"},
		{Kind: netprobe.LAN, Addr: "10.0.0.1:80"},
		{Kind: netprobe.Server, Addr: "10.0.1.5:40071"},
		{Kind: netprobe.Server, Addr: "100.101.102.103:40071"},
		{Kind: netprobe.Server, Addr: "[fd7a:115c:a1e0::1]:40071"},
		{Kind: netprobe.Tailnet, Addr: "100.100.100.100:80"},
		{Kind: netprobe.DNS, Addr: "10.255.255.254:53"},
	} {
		o := netprobe.Refused
		if x.Kind == netprobe.Server && strings.HasPrefix(x.Addr, "[") {
			o = netprobe.Timeout
		}
		results = append(results, netprobe.Result{Target: x, Outcome: o})
	}
	if rep := classify(v2, results, 0, "active"); rep.State != FirewallOK || len(rep.Problems) != 0 {
		t.Errorf("never got to the canary: %+v", rep)
	}
	rep := classify(v2, results, 1, "active")
	if rep.State != FirewallExposed || !slices.Contains(rep.Problems, "agents can reach this server itself") {
		t.Errorf("got to the canary: %+v", rep)
	}
	// The metadata service has no canary: a timeout there stays unverified.
	results[0].Outcome = netprobe.Timeout
	if rep := classify(v2, results, 0, "active"); rep.State != FirewallUnverified {
		t.Errorf("metadata not turned away: %+v", rep)
	}
}

// Without Podman (host-run agents only) the check runs from Collie's own
// process, which the same firewall rules cover.
func TestFirewallCheckWithoutPodman(t *testing.T) {
	withFirewallConfig(t, `{"version":2}`)
	oldAddrs, oldGW, oldUnit := hostAddrs, hostGateways, unitState
	t.Cleanup(func() { hostAddrs, hostGateways, unitState = oldAddrs, oldGW, oldUnit })
	hostAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.2"), Mask: net.CIDRMask(8, 32)}}, nil
	}
	hostGateways = func() []netip.Addr { return nil }
	unitState = func() string { return "active" }
	rep := (&Manager{}).CheckFirewall(context.Background())
	if !rep.Direct || rep.State == "" {
		t.Fatalf("report: %+v", rep)
	}
}

// Right after updating, a server still has the previous setup-host.sh's
// firewall: loaded, but with port 53 open everywhere and no
// /etc/collie/firewall.json (so the --allow list isn't known either).
// That warns admins ("older setup-host.sh") and never blocks projects.
func TestOlderFirewallOnlyWarns(t *testing.T) {
	withFirewallConfig(t, "") // (the older setup-host.sh wrote no firewall.json)
	oldAddrs, oldGW := hostAddrs, hostGateways
	t.Cleanup(func() { hostAddrs, hostGateways = oldAddrs, oldGW })
	hostAddrs = func() ([]net.Addr, error) {
		ip, n, _ := net.ParseCIDR("10.0.1.5/16")
		return []net.Addr{&net.IPNet{IP: ip, Mask: n.Mask}}, nil
	}
	hostGateways = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("10.0.0.1")} }
	fc, _ := ReadFirewallConfig()
	targets := firewallTargets(fc, 4242)
	for _, x := range targets {
		if x.Kind == netprobe.DNS {
			t.Fatalf("the port-53 gap is probed without the DNS rules: %+v", targets)
		}
	}
	// What the older ruleset does to each attempt: everything refused.
	var refused []netprobe.Result
	for _, x := range targets {
		refused = append(refused, netprobe.Result{Target: x, Outcome: netprobe.Refused})
	}
	rep := classify(fc, refused, 0, "active")
	if rep.State != FirewallUnverified || !slices.ContainsFunc(rep.Problems, func(p string) bool { return strings.Contains(p, "older setup-host.sh") }) {
		t.Fatalf("older ruleset: %+v", rep)
	}
	// An --allow of that ruleset that covers the gateway (which answers):
	// still only a warning, since Collie can't know about the exception.
	answering := append([]netprobe.Result{}, refused...)
	for i := range answering {
		if answering[i].Kind == netprobe.LAN {
			answering[i].Outcome = netprobe.Connected
		}
	}
	answering = append(answering, netprobe.Result{Target: netprobe.Target{Kind: netprobe.Tailnet, Addr: "100.100.100.100:80"}, Outcome: netprobe.Connected})
	if rep := classify(fc, answering, 0, "active"); rep.State != FirewallUnverified {
		t.Fatalf("an allowed gateway on the older ruleset: %+v", rep)
	}
	// What no exception explains still counts: the metadata service, this
	// server, and anything with no firewall loaded.
	imds := append([]netprobe.Result{}, refused...)
	imds[0].Outcome = netprobe.Connected
	if imds[0].Kind != netprobe.IMDS {
		t.Fatal("targets changed order")
	}
	if rep := classify(fc, imds, 0, "active"); rep.State != FirewallExposed {
		t.Errorf("metadata reachable: %+v", rep)
	}
	if rep := classify(fc, refused, 1, "active"); rep.State != FirewallExposed {
		t.Errorf("this server reachable: %+v", rep)
	}
	for _, unit := range []string{"not-found", "inactive"} {
		if rep := classify(fc, answering, 0, unit); rep.State != FirewallExposed {
			t.Errorf("gateway reachable with the unit %s: %+v", unit, rep)
		}
	}
	// With the new rules (firewall.json written), the allow list is known.
	if rep := classify(FirewallConfig{Version: 2, DNS: []string{"10.0.0.2"}}, answering, 0, "active"); rep.State != FirewallExposed {
		t.Errorf("gateway reachable with the new rules: %+v", rep)
	}
}
