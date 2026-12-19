package github

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// In a paddock, projects without a choice of their own (and the Home
// there) use the paddock's connection, none until one is chosen: never
// the user's default.
func TestPaddockConnection(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, pub := newService(t, srv, &now)
	paddockOf := map[string]string{"p2": "pd-a", "p3": "pd-a"}
	s.cfg.PaddockOf = func(pid string) string { return paddockOf[pid] }
	ctx := context.Background()
	cli, pat := "gho_"+strings.Repeat("c", 36), "ghp_"+strings.Repeat("p", 36)
	f.mu.Lock()
	f.owners[cli], f.owners[pat] = alice, alice
	f.mu.Unlock()

	personal, _, err := s.AddToken(ctx, "alice", cli, KindGH)
	if err != nil {
		t.Fatal(err)
	}
	if s.Connections("alice").Default != personal.ID || pub.in("alice", "p1") != cli {
		t.Fatalf("default: %+v, p1 %q", s.Connections("alice"), pub.in("alice", "p1"))
	}
	// The paddock's projects get none from the default.
	if pub.in("alice", "p2") != "" || pub.in("alice", "p3") != "" || s.UsedIn("alice", "p2") != "" {
		t.Errorf("the default reached into a paddock: p2 %q p3 %q", pub.in("alice", "p2"), pub.in("alice", "p3"))
	}
	// A second token for the same account, with a name of its own, sits
	// next to the first.
	acme, updated, err := s.AddTokenAs(ctx, "alice", pat, KindToken, TokenOpts{Label: "Acme"})
	if err != nil || updated || acme.ID == personal.ID || !strings.HasPrefix(acme.ID, "token-42-") || acme.Label != "Acme" {
		t.Fatalf("named token: %+v %v %v", acme, updated, err)
	}
	if v := s.Connections("alice"); len(v.Conns) != 2 || v.Default != personal.ID {
		t.Fatalf("after the second token: %+v", v)
	}
	if err := s.SetPaddock("alice", "pd-a", acme.ID); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p2") != pat || pub.in("alice", "p3") != pat || pub.in("alice", "p1") != cli || s.PaddockChoice("alice", "pd-a") != acme.ID {
		t.Errorf("paddock's connection: p1 %q p2 %q p3 %q", pub.in("alice", "p1"), pub.in("alice", "p2"), pub.in("alice", "p3"))
	}
	if v := s.Connections("alice"); v.Paddocks["pd-a"] != acme.ID {
		t.Errorf("view: %+v", v.Paddocks)
	}
	// A project's own choice wins, in a paddock too.
	if err := s.SetProject("alice", "p3", personal.ID); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p3") != cli || s.UsedIn("alice", "p3") != personal.ID {
		t.Errorf("p3's own choice: %q", pub.in("alice", "p3"))
	}
	// Bob can't choose Alice's connection for a paddock.
	if err := s.SetPaddock("bob", "pd-a", acme.ID); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("bob chose alice's connection: %v", err)
	}
	// Pasting the same account's token again, unnamed, doesn't renew a
	// connection a paddock uses (p3 chose the unnamed one): the new token
	// may reach more. It is a connection of its own.
	cli2 := "gho_" + strings.Repeat("d", 36)
	f.mu.Lock()
	f.owners[cli2] = alice
	f.mu.Unlock()
	c, updated, err := s.AddTokenAs(ctx, "alice", cli2, KindGH, TokenOpts{})
	if err != nil || updated || c.ID == personal.ID || c.ID == acme.ID || pub.in("alice", "p1") != cli || pub.in("alice", "p3") != cli {
		t.Errorf("a connection a paddock uses renewed unasked: %+v %v %v; p1 %q p3 %q", c, updated, err, pub.in("alice", "p1"), pub.in("alice", "p3"))
	}
	if _, err := s.Disconnect(ctx, "alice", c.ID); err != nil {
		t.Fatal(err)
	}
	// Once no paddock uses it, it renews the unnamed connection, not the
	// named one.
	if err := s.SetProject("alice", "p3", ""); err != nil {
		t.Fatal(err)
	}
	c, updated, err = s.AddTokenAs(ctx, "alice", cli2, KindGH, TokenOpts{})
	if err != nil || !updated || c.ID != personal.ID || pub.in("alice", "p1") != cli2 || pub.in("alice", "p2") != pat || pub.in("alice", "p3") != pat {
		t.Errorf("renewed: %+v %v %v; p1 %q p2 %q", c, updated, err, pub.in("alice", "p1"), pub.in("alice", "p2"))
	}
	// Renewing the paddock's one by its name, or by its id, takes a fresh
	// passkey check.
	pat2 := "github_pat_" + strings.Repeat("q", 40)
	f.mu.Lock()
	f.owners[pat2] = alice
	f.mu.Unlock()
	if _, _, err := s.AddTokenAs(ctx, "alice", pat2, KindToken, TokenOpts{Label: "acme"}); !errors.Is(err, ErrFreshCheck) || pub.in("alice", "p2") != pat {
		t.Errorf("renewed by name without a fresh check: %v %q", err, pub.in("alice", "p2"))
	}
	if _, _, err := s.AddTokenAs(ctx, "alice", pat2, KindToken, TokenOpts{Replace: acme.ID}); !errors.Is(err, ErrFreshCheck) || pub.in("alice", "p2") != pat {
		t.Errorf("renewed by id without a fresh check: %v %q", err, pub.in("alice", "p2"))
	}
	if c, updated, err := s.AddTokenAs(ctx, "alice", pat2, KindToken, TokenOpts{Label: "acme", Fresh: true}); err != nil || !updated || c.ID != acme.ID || pub.in("alice", "p2") != pat2 {
		t.Errorf("renewed by name: %+v %v %v", c, updated, err)
	}
	if c, updated, err := s.AddTokenAs(ctx, "alice", pat, KindToken, TokenOpts{Replace: acme.ID, Fresh: true}); err != nil || !updated || c.ID != acme.ID || c.Label != "Acme" || pub.in("alice", "p2") != pat {
		t.Errorf("renewed by id: %+v %v %v", c, updated, err)
	}
	// The same token again changes nothing: no check.
	if _, _, err := s.AddTokenAs(ctx, "alice", pat, KindToken, TokenOpts{Replace: acme.ID}); err != nil {
		t.Errorf("the same token again: %v", err)
	}
	// Not with another account's token.
	corp := "ghp_" + strings.Repeat("k", 36)
	f.mu.Lock()
	f.owners[corp] = aliceCorp
	f.mu.Unlock()
	if _, _, err := s.AddTokenAs(ctx, "alice", corp, KindToken, TokenOpts{Replace: acme.ID}); !errors.Is(err, ErrOtherAccount) {
		t.Errorf("renewed with another account's token: %v", err)
	}
	if _, _, err := s.AddTokenAs(ctx, "alice", corp, KindToken, TokenOpts{Label: "a\nb"}); err == nil {
		t.Error("a name with a line break")
	}
	// Disconnecting the paddock's connection leaves it none, rather than
	// the default.
	if _, err := s.Disconnect(ctx, "alice", acme.ID); err != nil {
		t.Fatal(err)
	}
	if pub.in("alice", "p2") != "" || s.PaddockChoice("alice", "pd-a") != "" || pub.in("alice", "p3") != "" {
		t.Errorf("after disconnecting: p2 %q p3 %q", pub.in("alice", "p2"), pub.in("alice", "p3"))
	}
	// None, set explicitly.
	if err := s.SetPaddock("alice", "pd-a", personal.ID); err != nil || pub.in("alice", "p2") != cli2 {
		t.Fatalf("set: %v %q", err, pub.in("alice", "p2"))
	}
	if err := s.SetPaddock("alice", "pd-a", None); err != nil || pub.in("alice", "p2") != "" {
		t.Errorf("none: %v %q", err, pub.in("alice", "p2"))
	}
}

func TestReach(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	f, srv := newFake(t)
	s, _ := newService(t, srv, &now)
	s.cfg.PaddockOf = func(pid string) string { return map[string]string{"p2": "pd-a"}[pid] }
	ctx := context.Background()
	pat := "ghp_" + strings.Repeat("p", 36)
	var many []string
	for i := range 230 {
		many = append(many, fmt.Sprintf("beta/r%03d", i))
	}
	f.mu.Lock()
	f.owners[pat] = alice
	f.repos = map[string][]string{pat: append([]string{"acme/api", "acme/web", "alice/dots"}, many...)}
	f.mu.Unlock()
	c, _, err := s.AddToken(ctx, "alice", pat, KindToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ReachOf("alice", c.ID); ok {
		t.Error("a reach before any check")
	}
	r, err := s.CheckReach(ctx, "alice", c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(r.Owners, map[string]int{"acme": 2, "alice": 1, "beta": 230}) || r.More || r.Total() != 233 || len(r.Repos) != maxReachRepos || r.Repos[0] != "acme/api" || r.CheckedAt != now.Unix() {
		t.Errorf("token's reach: %+v", r)
	}
	if got, ok := s.ReachOf("alice", c.ID); !ok || got.Total() != 233 {
		t.Errorf("kept: %+v %v", got, ok)
	}
	if st, _ := firstConn(s, "alice"); st.Reach == nil || st.Reach.Total() != 233 {
		t.Errorf("status: %+v", st)
	}
	// Renewing the token forgets where the old one reached.
	f.mu.Lock()
	f.repos[pat] = []string{"acme/api"}
	f.mu.Unlock()
	if _, _, err := s.AddToken(ctx, "alice", pat, KindToken); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ReachOf("alice", c.ID); ok {
		t.Error("the old reach stayed")
	}
	// Checked again within the hour only when used in a paddock.
	now = now.Add(2 * time.Hour)
	s.RefreshDue(ctx)
	if _, ok := s.ReachOf("alice", c.ID); ok {
		t.Error("checked a connection no paddock uses")
	}
	if err := s.SetProject("alice", "p2", c.ID); err != nil {
		t.Fatal(err)
	}
	s.RefreshDue(ctx)
	if r, ok := s.ReachOf("alice", c.ID); !ok || r.Owners["acme"] != 1 || len(r.Owners) != 1 {
		t.Errorf("after the refresh: %+v %v", r, ok)
	}
	// An owner's name in a form no login has still counts, as another's.
	f.mu.Lock()
	f.repos[pat] = []string{"acme/api", "alice_emu/notes", "alice_emu/x"}
	f.mu.Unlock()
	if r, err := s.CheckReach(ctx, "alice", c.ID); err != nil || !maps.Equal(r.Owners, map[string]int{"acme": 1, OtherOwner: 2}) || slices.ContainsFunc(r.Repos, func(n string) bool { return strings.HasPrefix(n, "alice_emu") }) {
		t.Errorf("with an owner Collie can't name: %+v %v", r, err)
	}

	// An app connection's: its installations' repositories.
	setUpApp(t, s, f)
	viaApp := connect(t, s, f, "alice")
	r, err = s.CheckReach(ctx, "alice", viaApp.ID)
	if err != nil || !maps.Equal(r.Owners, map[string]int{"alice": 3, "acme": 140}) {
		t.Errorf("app's reach: %+v %v", r, err)
	}
	if _, err := s.CheckReach(ctx, "alice", "nope"); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("unknown: %v", err)
	}
	if _, err := s.CheckReach(ctx, "bob", c.ID); !errors.Is(err, ErrUnknownConn) {
		t.Errorf("bob checked alice's: %v", err)
	}
}

func TestOwnerOf(t *testing.T) {
	s := New(Config{DataDir: t.TempDir(), UserDir: func(string) string { return "" }})
	for in, want := range map[string]string{
		"https://github.com/acme/api.git":       "acme",
		"https://github.com/acme/api":           "acme",
		"https://x-access-token@github.com/a/b": "a",
		"git@github.com:acme/api.git":           "acme",
		"ssh://git@github.com/Acme-Co/api.git":  "Acme-Co",
		"ssh://git@github.com:22/acme/api.git":  "acme",
		"https://github.com:8443/acme/api.git":  "acme",
		"https://gitlab.com/acme/api.git":       "",
		"https://github.com.evil.example/a/b":   "",
		"https://github.com/acme":               "",
		"https://github.com/acme/api/tree/main": "",
		"file:///srv/github.com/acme/api":       "",
		"git@evil.example:github.com/acme/api":  "",
		"/srv/repos/acme/api":                   "",
		"https://github.com/-bad/api":           "",
	} {
		if got := s.OwnerOf(in); got != want {
			t.Errorf("OwnerOf(%q) = %q, want %q", in, got, want)
		}
	}
}
