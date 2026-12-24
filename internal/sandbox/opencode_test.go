package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func prepareOpenCode(m *Manager, projectID, userID string) error {
	_, err := m.SyncOpenCode(projectID, userID)
	return err
}

// OpenCode's credentials are shared by all of a user's containers: the
// directory is mounted into each, and each home's auth.json links to it.
func TestOpenCodeAuthShared(t *testing.T) {
	m := newTestManager(t)
	for _, p := range []model.Project{{ID: "pa", Path: t.TempDir()}, {ID: "pb", Path: t.TempDir()}} {
		mv := mounts(m.runArgs(Spec{Project: p, UserID: "u1"}, nil))
		if got := mv[openCodeAuthMount]; got != m.OpenCodeAuthDir("u1") {
			t.Fatalf("%s: credentials dir mounted from %q", p.ID, got)
		}
		if err := m.prepare(Spec{Project: p, UserID: "u1"}); err != nil {
			t.Fatal(err)
		}
		home := m.HomeDir(p.ID, "u1")
		if got, _ := os.Readlink(filepath.Join(home, openCodeAuthName)); got != openCodeAuthLink {
			t.Fatalf("%s: auth.json links to %q", p.ID, got)
		}
		if fi, err := os.Lstat(filepath.Join(home, ".opencode-auth")); err != nil || !fi.IsDir() {
			t.Fatalf("%s: mount point: %v", p.ID, err)
		}
	}
}

func TestLinkOpenCodeAuth(t *testing.T) {
	skipUnlessSupported(t) // (the link is in a container's home)
	m := newTestManager(t)
	home := t.TempDir()
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	link := filepath.Join(home, openCodeAuthName)
	shared := filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json")
	check := func(step string) {
		t.Helper()
		if err := m.linkOpenCodeAuth(root, SignIns{User: "u1"}); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if got, _ := os.Readlink(link); got != openCodeAuthLink {
			t.Fatalf("%s: auth.json links to %q", step, got)
		}
	}
	keys := func() map[string]string {
		t.Helper()
		var all map[string]struct {
			Key string `json:"key"`
		}
		b, _ := os.ReadFile(shared)
		json.Unmarshal(b, &all)
		out := map[string]string{}
		for k, v := range all {
			out[k] = v.Key
		}
		return out
	}
	check("fresh")
	check("again")

	os.Remove(link)
	os.Symlink("/etc/passwd", link)
	check("foreign link")

	// What OpenCode wrote there itself (before Collie linked it) joins the
	// user's; the newer file wins for a provider both have.
	os.MkdirAll(m.OpenCodeAuthDir("u1"), 0o700)
	os.WriteFile(shared, []byte(`{"openai":{"type":"api","key":"sk-ours"},"groq":{"type":"api","key":"gsk-ours"}}`), 0o600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(shared, old, old)
	os.Remove(link)
	os.WriteFile(link, []byte(`{"openai":{"type":"api","key":"sk-theirs"},"anthropic":{"type":"api","key":"sk-ant-theirs"}}`), 0o600)
	// (A while ago, so that the home's copy Collie writes now is newer: it
	// must not bring the user's older entries back.)
	newer := time.Now().Add(-time.Minute)
	os.Chtimes(link, newer, newer)
	check("newer file of its own")
	if got := keys(); got["openai"] != "sk-theirs" || got["anthropic"] != "sk-ant-theirs" || got["groq"] != "gsk-ours" {
		t.Fatalf("merged = %v", got)
	}
	os.Remove(link)
	os.WriteFile(link, []byte(`{"openai":{"type":"api","key":"sk-older"},"xai":{"type":"api","key":"xai-older"}}`), 0o600)
	os.Chtimes(link, old, old)
	check("older file of its own")
	if got := keys(); got["openai"] != "sk-theirs" || got["xai"] != "xai-older" {
		t.Fatalf("merged = %v, want ours kept and the new provider added", got)
	}

	// Written while the container didn't mount the directory yet (into
	// the copy it has of the user's).
	os.WriteFile(filepath.Join(home, openCodeCopy), []byte(`{"deepseek":{"type":"api","key":"sk-ds"}}`), 0o600)
	check("written under the mount point")
	if got := keys(); got["deepseek"] != "sk-ds" || got["openai"] != "sk-theirs" {
		t.Fatalf("merged = %v, want deepseek's", got)
	}
	var cp map[string]json.RawMessage
	if b, _ := os.ReadFile(filepath.Join(home, openCodeCopy)); json.Unmarshal(b, &cp) != nil || len(cp) != 5 {
		t.Fatalf("the copy under the mount point: %s", b)
	}

	// One Collie can't read is kept aside, not lost.
	os.Remove(link)
	os.WriteFile(link, []byte(`{"openai":`), 0o600)
	check("a file it can't read")
	aside, _ := filepath.Glob(link + ".collie-unmerged-*")
	if len(aside) != 1 {
		t.Fatalf("kept aside: %v", aside)
	}
	if b, _ := os.ReadFile(aside[0]); string(b) != `{"openai":` {
		t.Fatalf("kept aside: %q", b)
	}

	os.Remove(link)
	os.MkdirAll(filepath.Join(link, "x"), 0o700)
	check("directory in its place")
}

// Homes' own files merge in by when each entry was written, whichever
// home comes first; what the user removed stays removed.
func TestOpenCodeMergeOrder(t *testing.T) {
	m := newTestManager(t)
	jan, jun := time.Now().Add(-300*24*time.Hour), time.Now().Add(-100*24*time.Hour)
	own := func(project, body string, at time.Time) {
		t.Helper()
		f := filepath.Join(m.HomeDir(project, "u1"), openCodeAuthName)
		os.MkdirAll(filepath.Dir(f), 0o700)
		os.WriteFile(f, []byte(body), 0o600)
		os.Chtimes(f, at, at)
	}
	key := func(id string) string {
		t.Helper()
		var all map[string]struct {
			Key string `json:"key"`
		}
		b, _ := os.ReadFile(filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json"))
		json.Unmarshal(b, &all)
		return all[id].Key
	}
	own("pa", `{"anthropic":{"type":"api","key":"K-jan"}}`, jan)
	own("pb", `{"anthropic":{"type":"api","key":"K-jun"},"groq":{"type":"api","key":"G-jun"}}`, jun)
	own("pc", `{"anthropic":{"type":"api","key":"K-jan2"},"groq":{"type":"api","key":"G-jan"}}`, jan)
	for _, p := range []string{"pa", "pb", "pc"} {
		if err := prepareOpenCode(m, p, "u1"); err != nil {
			t.Fatal(err)
		}
	}
	if key("anthropic") != "K-jun" || key("groq") != "G-jun" {
		t.Fatalf("anthropic %q, groq %q: want June's", key("anthropic"), key("groq"))
	}

	// Removed in Account: an older file of a home not prepared since
	// doesn't bring it back.
	own("pd", `{"groq":{"type":"api","key":"G-old"}}`, jun)
	if err := m.RemoveOpenCodeProvider("u1", "groq"); err != nil {
		t.Fatal(err)
	}
	if err := prepareOpenCode(m, "pd", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := key("groq"); got != "" {
		t.Fatalf("groq came back: %q", got)
	}
	// ...one written later does.
	own("pe", `{"groq":{"type":"api","key":"G-new"}}`, time.Now().Add(time.Minute))
	if err := prepareOpenCode(m, "pe", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := key("groq"); got != "G-new" {
		t.Fatalf("groq signed in again: %q", got)
	}

	// Removed by OpenCode itself: the copy a home kept from before doesn't
	// bring it back either.
	f := filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json")
	os.WriteFile(f, []byte(`{"anthropic":{"type":"api","key":"K-jun"}}`), 0o600)
	later := time.Now().Add(2 * time.Minute)
	os.Chtimes(f, later, later)
	if err := prepareOpenCode(m, "pe", "u1"); err != nil {
		t.Fatal(err)
	}
	if got := key("groq"); got != "" {
		t.Fatalf("groq came back from the copy: %q", got)
	}
}

// Account doesn't write over a file it can't read, and saves made at once
// all hold.
func TestOpenCodeSaveSafely(t *testing.T) {
	m := newTestManager(t)
	f := filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json")
	os.MkdirAll(filepath.Dir(f), 0o700)
	os.WriteFile(f, []byte(`{"anthropic":{"type":"oauth","refr`), 0o600)
	if err := m.SaveOpenCodeKey("u1", "groq", "gsk-1"); err == nil {
		t.Fatal("wrote over a file it can't read")
	}
	if b, _ := os.ReadFile(f); string(b) != `{"anthropic":{"type":"oauth","refr` {
		t.Fatalf("file = %q", b)
	}
	os.Remove(f)
	ids := []string{"p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7"}
	errs := make(chan error, len(ids))
	for _, id := range ids {
		go func() { errs <- m.SaveOpenCodeKey("u1", id, "key-"+id) }()
	}
	for range ids {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if a := m.OpenCodeAuthOf("u1"); len(a.Providers) != len(ids) {
		t.Fatalf("providers = %+v", a.Providers)
	}
}

func TestOpenCodeProviders(t *testing.T) {
	m := newTestManager(t)
	if a := m.OpenCodeAuthOf("u1"); len(a.Providers) != 0 || a.At != 0 {
		t.Fatalf("no credentials: %+v", a)
	}
	if err := m.SaveOpenCodeKey("u1", "openrouter", "sk-or-123456"); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveOpenCodeKey("u1", "../x", "k"); err == nil {
		t.Fatal("took a provider ID that isn't one")
	}
	// What `opencode auth login` writes for a sign-in, as it is.
	b, _ := os.ReadFile(filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json"))
	var all map[string]json.RawMessage
	json.Unmarshal(b, &all)
	all["github-copilot"] = json.RawMessage(`{"type":"oauth","refresh":"ghu_refresh123","access":"tok_access123","expires":0}`)
	b, _ = json.Marshal(all)
	os.WriteFile(filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json"), b, 0o600)

	a := m.OpenCodeAuthOf("u1")
	want := []OpenCodeProvider{{ID: "github-copilot", Type: "oauth"}, {ID: "openrouter", Type: "api"}}
	if !slices.Equal(a.Providers, want) || a.At == 0 {
		t.Fatalf("providers = %+v at %d", a.Providers, a.At)
	}
	if out, _ := json.Marshal(a); strings.Contains(string(out), "sk-or") || strings.Contains(string(out), "ghu_") {
		t.Fatalf("status shows a secret: %s", out)
	}
	sec := m.OpenCodeSecrets("u1")
	var vals []string
	for _, s := range sec {
		vals = append(vals, s[1])
	}
	for _, v := range []string{"sk-or-123456", "ghu_refresh123", "tok_access123"} {
		if !slices.Contains(vals, v) {
			t.Fatalf("secrets %v lack %s", vals, v)
		}
	}

	if err := m.RemoveOpenCodeProvider("u1", "github-copilot"); err != nil {
		t.Fatal(err)
	}
	if a := m.OpenCodeAuthOf("u1"); !slices.Equal(a.Providers, []OpenCodeProvider{{ID: "openrouter", Type: "api"}}) {
		t.Fatalf("after removing: %+v", a.Providers)
	}

	// A planted link isn't followed, and saving replaces it.
	f := filepath.Join(m.OpenCodeAuthDir("u1"), "auth.json")
	os.Remove(f)
	os.Symlink("/etc/passwd", f)
	if a := m.OpenCodeAuthOf("u1"); len(a.Providers) != 0 {
		t.Fatalf("read through a link: %+v", a)
	}
	if err := m.SaveOpenCodeKey("u1", "groq", "gsk-1"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(f); !fi.Mode().IsRegular() {
		t.Fatal("the link is still there")
	}

	os.MkdirAll(m.UserDir("u1"), 0o700)
	os.WriteFile(m.UserEnvPath("u1"), []byte("ANTHROPIC_API_KEY=sk-ant\nGEMINI_API_KEY=\"\"\n"), 0o600)
	os.WriteFile(m.SharedEnvPath(), []byte("OPENROUTER_API_KEY=x\n"), 0o600)
	if got := m.OpenCodeEnvProviders("u1"); !slices.Equal(got, []string{"anthropic", "openrouter"}) {
		t.Fatalf("env providers = %v", got)
	}
}
