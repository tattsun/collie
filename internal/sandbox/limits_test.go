package sandbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// The limits a project's containers get, field by field: the project's
// own, else the admins' default, else the server's (Config). Every
// combination of the first two, the server's always being there (its
// flags or else the machine's: see app.containerFlags).
func TestLimitsPrecedence(t *testing.T) {
	server := Limits{Memory: "4g", CPUs: "4", Pids: 4096}
	for _, own := range []bool{false, true} {
		for _, admin := range []bool{false, true} {
			name := fmt.Sprintf("own %v, admin %v", own, admin)
			m := newTestManager(t)
			m.cfg.Memory, m.cfg.CPUs, m.cfg.Pids = server.Memory, server.CPUs, server.Pids
			var a Limits
			if admin {
				a = Limits{Memory: "8g", CPUs: "2", Pids: 2048}
			}
			m.SetDefaultLimits(func() Limits { return a })
			p := model.Project{ID: "p1", Path: "/x/p"}
			if own {
				p.Memory, p.CPUs, p.Pids = "1g", "1", 512
			}
			want, def := server, server
			if admin {
				want, def = a, a
			}
			if own {
				want = Limits{Memory: "1g", CPUs: "1", Pids: 512}
			}
			if got := m.Limits(p); got != want {
				t.Errorf("%s: %+v, want %+v", name, got, want)
			}
			if got := m.DefaultLimits(); got != def {
				t.Errorf("%s: default %+v, want %+v", name, got, def)
			}
			// The project's settings show the default in grey.
			if st := m.Status(); st.Memory != def.Memory || st.CPUs != def.CPUs || st.Pids != def.Pids {
				t.Errorf("%s: status %s %s %d, want %+v", name, st.Memory, st.CPUs, st.Pids, def)
			}
		}
	}

	// Field by field: an admin's memory alone leaves the server's CPUs and
	// processes, and a project's processes alone the admin's memory.
	m := newTestManager(t)
	m.cfg.Memory, m.cfg.CPUs, m.cfg.Pids = server.Memory, server.CPUs, server.Pids
	m.SetDefaultLimits(func() Limits { return Limits{Memory: "8g"} })
	if got, want := m.Limits(model.Project{Pids: 100}), (Limits{Memory: "8g", CPUs: "4", Pids: 100}); got != want {
		t.Errorf("field by field: %+v, want %+v", got, want)
	}
	// "0" is a limit of its own (none), not unset.
	m.SetDefaultLimits(func() Limits { return Limits{Memory: "0", CPUs: "0"} })
	if got, want := m.Limits(model.Project{}), (Limits{Memory: "0", CPUs: "0", Pids: 4096}); got != want {
		t.Errorf("no limit: %+v, want %+v", got, want)
	}
	if args := strings.Join(m.runArgs(Spec{Project: model.Project{ID: "p1", Path: "/x/p"}, UserID: "u1"}, nil), " "); strings.Contains(args, "--memory") || strings.Contains(args, "--cpus") {
		t.Errorf("a limit of 0 was passed on: %s", args)
	}
}

// The admins' default reaches every container that has no limits of its
// own: projects', Homes' (which have no rule of their own), and checks'
// throwaway ones; a project's own limits still come first.
func TestDefaultLimitsReachContainersAndChecks(t *testing.T) {
	m, mode, log := onceFake(t)
	m.cfg.Memory, m.cfg.CPUs, m.cfg.Pids = "4g", "4", 4096
	admin := Limits{Memory: "6g", CPUs: "3", Pids: 2048}
	m.SetDefaultLimits(func() Limits { return admin })
	const adminArgs, ownArgs = "--memory 6g --memory-swap 6g --cpus 3 --pids-limit 2048", "--memory 1g --memory-swap 1g --cpus 1 --pids-limit 512"

	for _, p := range []model.Project{
		{ID: "p1", Name: "app", Path: "/x/app", Runtime: "container"},
		{ID: "h1", Name: "Home", Path: "/x/home", Runtime: "container", Home: true},
	} {
		if args := strings.Join(m.runArgs(Spec{Project: p, UserID: "u1"}, nil), " "); !strings.Contains(args, adminArgs) {
			t.Errorf("%s: no admin default in\n%s", p.Name, args)
		}
		p.Memory, p.CPUs, p.Pids = "1g", "1", 512
		if args := strings.Join(m.runArgs(Spec{Project: p, UserID: "u1"}, nil), " "); !strings.Contains(args, ownArgs) {
			t.Errorf("%s: no own limits in\n%s", p.Name, args)
		}
	}
	// A new default makes a running container's configuration another
	// (Apply then restarts it once nothing is at work in it).
	p := model.Project{ID: "p1", Name: "app", Path: "/x/app", Runtime: "container"}
	before := configHash(m.runArgs(Spec{Project: p, UserID: "u1"}, nil))
	own := p
	own.Memory, own.CPUs, own.Pids = "1g", "1", 512
	ownBefore := configHash(m.runArgs(Spec{Project: own, UserID: "u1"}, nil))
	admin.Memory = "7g"
	if configHash(m.runArgs(Spec{Project: p, UserID: "u1"}, nil)) == before {
		t.Error("a new default left the container's configuration as it was")
	}
	// ...but not one with limits of its own, which needn't restart.
	if configHash(m.runArgs(Spec{Project: own, UserID: "u1"}, nil)) != ownBefore {
		t.Error("a new default changed the configuration of a container with limits of its own")
	}
	admin.Memory = "6g"

	// Checks: a throwaway container with the project's limits.
	t.Run("checks", func(t *testing.T) {
		skipUnlessSupported(t)
		repo := filepath.Join(t.TempDir(), "app")
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(mode, []byte("ok"), 0o644)
		check := func(p model.Project) string {
			t.Helper()
			_ = os.Remove(log)
			// (An allowlisted project's check has no network.)
			p.Path, p.Runtime, p.Network = repo, "container", model.NetAllowlist
			// (The fake prints no commit, so the check "fails": its run is
			// what counts here.)
			_, _ = m.RunCheck(context.Background(), CheckSpec{Project: p, Rev: "main", Command: "true"})
			b, _ := os.ReadFile(log)
			for _, l := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(l, "run ") {
					return l
				}
			}
			t.Fatalf("no run in\n%s", b)
			return ""
		}
		if run := check(model.Project{ID: "p1"}); !strings.Contains(run, adminArgs) {
			t.Errorf("check: no admin default in\n%s", run)
		}
		if run := check(model.Project{ID: "p1", Memory: "1g", CPUs: "1", Pids: 512}); !strings.Contains(run, ownArgs) {
			t.Errorf("check: no own limits in\n%s", run)
		}
		// Without an admin default, the server's.
		m.SetDefaultLimits(nil)
		if run := check(model.Project{ID: "p1"}); !strings.Contains(run, "--memory 4g --memory-swap 4g --cpus 4 --pids-limit 4096") {
			t.Errorf("check: no server default in\n%s", run)
		}
	})
}

func TestCheckDefaultLimits(t *testing.T) {
	m := newTestManager(t)
	m.cfg.MachineMemory, m.cfg.MachineCPUs = 16<<30, 8
	for _, l := range []Limits{
		{},
		{Memory: "8g", CPUs: "2", Pids: 4096},
		{Memory: "512m"}, {Memory: "16g"}, {Memory: "1.5G"}, {Memory: "2097152k"}, {Memory: "0"},
		{CPUs: "0.5"}, {CPUs: "8"}, {CPUs: "0"}, {CPUs: "0.01"},
		{Pids: 64}, {Pids: 4194304},
	} {
		if err := m.CheckDefaultLimits(l); err != nil {
			t.Errorf("%+v: %v", l, err)
		}
	}
	for _, c := range []struct {
		l    Limits
		want string
	}{
		{Limits{Memory: "8gb"}, "give a number"},
		{Limits{Memory: "-1g"}, "give a number"},
		{Limits{Memory: "g"}, "give a number"},
		{Limits{Memory: "8 g"}, "give a number"},
		{Limits{Memory: "8"}, "at least 512m"},     // 8 bytes, not 8 GB
		{Limits{Memory: "511m"}, "at least 512m"},  // too little to run agents
		{Limits{Memory: "17g"}, "this server has"}, // more than the machine
		{Limits{Memory: "99999999999999999999g"}, "give a number"},
		{Limits{CPUs: "2g"}, "give a number"},
		{Limits{CPUs: "two"}, "give a number"},
		{Limits{CPUs: "-1"}, "give a number"},
		{Limits{CPUs: "0.001"}, "at least 0.01"},
		{Limits{CPUs: "9"}, "this server has 8"},
		{Limits{Pids: -1}, "64 or more"},
		{Limits{Pids: 10}, "at least 64"},
		{Limits{Pids: 4194305}, "at most"},
	} {
		if err := m.CheckDefaultLimits(c.l); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.l, err, c.want)
		}
	}
	// Where the machine's memory is unknown, only its CPUs bound them.
	m.cfg.MachineMemory = -1
	if err := m.CheckDefaultLimits(Limits{Memory: "64g"}); err != nil {
		t.Errorf("unknown memory: %v", err)
	}
}

func TestMemoryBytes(t *testing.T) {
	for s, want := range map[string]int64{"512m": 512 << 20, "8g": 8 << 30, "8G": 8 << 30, "1.5g": 3 << 29, "1024k": 1 << 20, "1000": 1000} {
		if got, ok := MemoryBytes(s); !ok || got != want {
			t.Errorf("%s: %d %v, want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "g", "8gb", "8 g", "1e9", "-1"} {
		if _, ok := MemoryBytes(s); ok {
			t.Errorf("%q: accepted", s)
		}
	}
}
