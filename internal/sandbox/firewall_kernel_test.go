package sandbox

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/netprobe"
)

// TestFirewallInARealKernel runs Collie's firewall check against the
// nftables rules really loaded where it runs, as the user they filter.
// tools/firewall-check runs it in a throwaway container (as Collie's user,
// under setup-host.sh's rulesets); elsewhere it is skipped.
//
//	COLLIE_FIREWALL_E2E=old   the previous setup-host.sh's ruleset, no firewall.json
//	COLLIE_FIREWALL_E2E=new   this setup-host.sh's ruleset and firewall.json
//	COLLIE_FIREWALL_E2E=none  no ruleset at all
func TestFirewallInARealKernel(t *testing.T) {
	mode := os.Getenv("COLLIE_FIREWALL_E2E")
	if mode == "" {
		t.Skip("run by tools/firewall-check")
	}
	if p := os.Getenv("COLLIE_FIREWALL_JSON"); p != "" {
		FirewallConfigPath = p
	}
	old := unitState
	t.Cleanup(func() { unitState = old })
	unitState = func() string { return "active" } // (no systemd in the container: as a server shows it)
	rep := (&Manager{}).CheckFirewall(context.Background())
	b, _ := json.MarshalIndent(rep, "", "  ")
	t.Logf("%s: %s", mode, b)
	has := func(s string) bool {
		return slices.ContainsFunc(rep.Problems, func(p string) bool { return strings.Contains(p, s) })
	}
	switch mode {
	case "old":
		if rep.State != FirewallUnverified || !has("older setup-host.sh") {
			t.Fatalf("the previous setup-host.sh's ruleset: %s, want only the older-setup-host.sh warning", rep.State)
		}
	case "new":
		if rep.State != FirewallOK {
			t.Fatalf("this setup-host.sh's ruleset: %s", rep.State)
		}
		if !slices.ContainsFunc(rep.Results, func(r netprobe.Result) bool { return r.Kind == "dns" && r.Outcome == "refused" }) {
			t.Fatalf("port 53 on a private address wasn't refused")
		}
	case "none":
		if rep.State != FirewallExposed {
			t.Fatalf("no ruleset: %s", rep.State)
		}
	default:
		t.Fatalf("COLLIE_FIREWALL_E2E=%q", mode)
	}
}
