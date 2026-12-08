package seal

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestSpecCheck(t *testing.T) {
	ok := Spec{
		Home: "/home/agent/.collie-sealed/k/home", HomeAt: "/home/agent", Tmp: "/home/agent/.collie-sealed/k/tmp",
		Hide: []string{"/srv/p", "/data/worktrees/p"},
		Show: []Show{{From: "/run/collie/s1", At: "/run/collie"}},
		Keep: []Keep{
			{Path: "/srv/p/.git", Need: true}, {Path: "/srv/p/.git/config", ReadOnly: true},
			{Path: "/data/worktrees/p/s1", Need: true}, {Path: "/home/agent/.gitconfig", ReadOnly: true},
		},
		Dir: "/data/worktrees/p/s1",
	}
	if err := ok.Check(); err != nil {
		t.Fatalf("a good spec: %v", err)
	}
	for name, mod := range map[string]func(*Spec){
		"relative path":         func(s *Spec) { s.Hide = append(s.Hide, "srv") },
		"unclean path":          func(s *Spec) { s.Keep = append(s.Keep, Keep{Path: "/srv/p/../q"}) },
		"hiding the home":       func(s *Spec) { s.Hide = append(s.Hide, "/home") },
		"hiding everything":     func(s *Spec) { s.Hide = append(s.Hide, "/") },
		"home at the root":      func(s *Spec) { s.HomeAt = "/" },
		"keeping what is shown": func(s *Spec) { s.Keep = append(s.Keep, Keep{Path: "/usr/bin"}) },
		"starting where hidden": func(s *Spec) { s.Dir = "/data/worktrees/p/s2" },
		"starting in the home":  func(s *Spec) { s.Dir = "/home/agent/x" },
		"no home":               func(s *Spec) { s.Home = "" },
		"showing over the root": func(s *Spec) { s.Show = append(s.Show, Show{From: "/x", At: "/"}) },
		"showing in the home":   func(s *Spec) { s.Show = append(s.Show, Show{From: "/x", At: "/home/agent/y"}) },
		"showing where hidden":  func(s *Spec) { s.Show = append(s.Show, Show{From: "/x", At: "/srv/p/y"}) },
		"showing a relative":    func(s *Spec) { s.Show = append(s.Show, Show{From: "x", At: "/y"}) },
		"a git setting":         func(s *Spec) { s.GitConfig = []string{"gc.auto"} },
		"a git setting's key":   func(s *Spec) { s.GitConfig = []string{"=0"} },
		"a git setting's lines": func(s *Spec) { s.GitConfig = []string{"a.b=1\nc.d=2"} },
	} {
		s := ok
		s.Hide = append([]string(nil), ok.Hide...)
		s.Keep = append([]Keep(nil), ok.Keep...)
		s.Show = append([]Show(nil), ok.Show...)
		mod(&s)
		if s.Check() == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// Somewhere neither hidden nor in the home is fine to start in.
	s := ok
	s.Dir = "/opt"
	if err := s.Check(); err != nil {
		t.Errorf("starting in a shown folder: %v", err)
	}
}

// The git settings go after those the environment has (a credential
// helper), which stay; a count git wouldn't take is left alone.
func TestGitConfigEnv(t *testing.T) {
	set := []string{"gc.auto=0", "maintenance.auto=false"}
	for _, c := range []struct{ env, want []string }{
		{[]string{"A=1"}, []string{"A=1", "GIT_CONFIG_KEY_0=gc.auto", "GIT_CONFIG_VALUE_0=0", "GIT_CONFIG_KEY_1=maintenance.auto", "GIT_CONFIG_VALUE_1=false", "GIT_CONFIG_COUNT=2"}},
		{[]string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=x", "GIT_CONFIG_KEY_1=stale"},
			[]string{"GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=x", "GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0", "GIT_CONFIG_KEY_2=maintenance.auto", "GIT_CONFIG_VALUE_2=false", "GIT_CONFIG_COUNT=3"}},
		{[]string{"GIT_CONFIG_COUNT=x"}, []string{"GIT_CONFIG_COUNT=x"}},
		{[]string{"GIT_CONFIG_COUNT="}, []string{"GIT_CONFIG_KEY_0=gc.auto", "GIT_CONFIG_VALUE_0=0", "GIT_CONFIG_KEY_1=maintenance.auto", "GIT_CONFIG_VALUE_1=false", "GIT_CONFIG_COUNT=2"}},
	} {
		if got := gitConfigEnv(c.env, set); !slices.Equal(got, c.want) {
			t.Errorf("%q:\n got %q\nwant %q", c.env, got, c.want)
		}
	}
	if env := []string{"A=1"}; !slices.Equal(gitConfigEnv(env, nil), env) {
		t.Error("no settings changed the environment")
	}
}

func TestMainArgs(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{
		{Command},
		{Command, "{}", "sh"},
		{Command, "{", "--", "sh"},
		{Command, `{"home":"/h","homeAt":"/home/agent","dir":"/"}`, "sh", "x"},
		{Command, `{"home":"rel","homeAt":"/home/agent","dir":"/"}`, "--", "sh"},
	} {
		out.Reset()
		if code := Main(args, &out); code != 125 || !strings.Contains(out.String(), "collie seal:") {
			t.Errorf("%q: exit %d, %q", args, code, out.String())
		}
	}
}
