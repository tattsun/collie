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
		{"nothing turned it away", v2, []netprobe.Result{r(netprobe.IMDS, netprobe.Timeout)}, 0, "active", FirewallUnverified},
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
