package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/model"
)

// The review's L-1: a container that started while its project moved
// into a paddock, or while its network changed, was made (again, for the
// move) from the Spec it was asked for: labeled for the new paddock, with
// the old network (the whole internet). Now Ensure goes by the project as
// it is, before and after making the container.
func TestEnsureGoesByTheNetworkAsItIsNow(t *testing.T) {
	cases := []struct {
		name    string
		paddock bool // the change is a move into pdA (else only the network)
		before  bool // the change came before Ensure began
	}{
		// (Short names: the proxy's socket is in the test's folder.)
		{"moved", true, false},     // while podman ran
		{"net-late", false, false}, // the network changed while podman ran
		{"net-early", false, true}, // before Ensure began, the spec old

	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "podman")
			script := `#!/bin/sh
echo "$*" >> ` + dir + `/log
case "$*" in
  *"container inspect"*) [ -f ` + dir + `/state ] && { cat ` + dir + `/state; exit 0; }; exit 1 ;;
  *" run -d "*|"run -d "*)
    touch ` + dir + `/changed
    l=$(echo "$*" | sed -n 's/.*collie\.paddock=\([A-Za-z0-9_/-]*\).*/\1/p')
    n=$(echo "$*" | sed -n 's/.*collie\.network=\([a-z]*\).*/\1/p')
    echo "true|cfg|${n:-<no value>}|${l:-<no value>}" > ` + dir + `/state ;;
esac
exit 0
`
			if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.before {
				if err := os.WriteFile(filepath.Join(dir, "changed"), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			m := paddockManager(t)
			m.cfg.Podman, m.available = p, true
			m.egress = egress.NewProxy() // (as New makes it)
			t.Cleanup(m.Wait)
			changed := func() bool {
				_, err := os.Stat(filepath.Join(dir, "changed"))
				return err == nil
			}
			proj := model.Project{ID: "pc", Path: t.TempDir(), Runtime: "container"} // on the internet
			m.SetPaddockOf(func(pid string) string {
				if tc.paddock && changed() {
					return "pdA"
				}
				return ""
			})
			// As the session's netProject: the move (or the owner) put it on
			// an allowlist.
			m.SetNetRules(func(id string) (model.Project, bool) {
				np := proj
				if changed() {
					np.Network, np.NetAllow = model.NetAllowlist, []string{"api.acme.example"}
					if tc.paddock {
						np.Paddock = "pdA"
					}
				}
				return np, id == proj.ID
			})
			if err := m.Ensure(Spec{Project: proj, UserID: "u1", CollieBin: "/bin/true"}, false); err != nil {
				t.Fatal(err)
			}
			log, _ := os.ReadFile(filepath.Join(dir, "log"))
			var last string
			for _, l := range strings.Split(string(log), "\n") {
				if strings.Contains(l, "run -d ") {
					last = l
				}
			}
			if !strings.Contains(last, "--network none") || strings.Contains(last, "pasta") || !strings.Contains(last, "collie.network=allowlist") {
				t.Errorf("the container came up with the old network:\n%s", last)
			}
			if tc.paddock && !strings.Contains(last, "collie.paddock=pdA") {
				t.Errorf("the container isn't the new paddock's:\n%s", last)
			}
		})
	}
}
