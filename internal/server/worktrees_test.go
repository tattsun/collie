package server

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@e")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// Removing an archived session's worktree waits for its terminals to be
// closed; no terminal opens in it while it is removed; Recreate worktree
// makes it again.
func TestRemoveWorktreeEndpoints(t *testing.T) {
	s := newTestServer(t, Options{})
	_ = s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c0")}, "")
	secret, _ := s.users.NewSession(s.owner, "x", "")
	as := cookie(sessionCookie, secret)
	st := s.m.Store()
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(st.WorktreesDir(), "p1", "5e55105e55105e51")
	if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "worktree", "add", "-q", "-b", "collie/s1", wt)
	st.PutProject(model.Project{ID: "p1", Name: "web", Path: repo, OwnerUser: s.owner, Runtime: "host", Git: true})
	st.PutSession(model.Session{ID: "5e55105e55105e51", ProjectID: "p1", Owner: s.owner, Cwd: wt, Worktree: true, Branch: "collie/s1",
		Archived: true, Agent: "claude", Status: model.StatusStopped})

	w := s.do("POST", "/api/terms", `{"sessionId":"5e55105e55105e51","cols":80,"rows":24}`, as)
	if w.Code != 200 {
		t.Fatalf("open a terminal: %d %s", w.Code, w.Body.String())
	}
	var ti struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &ti)
	tt, _ := s.terms.Get(ti.ID)

	remove := func() []map[string]any {
		t.Helper()
		w := s.do("POST", "/api/sessions/remove-worktrees", `{"ids":["5e55105e55105e51"]}`, as)
		if w.Code != 200 {
			t.Fatalf("remove: %d %s", w.Code, w.Body.String())
		}
		var res []map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &res)
		return res
	}
	if res := remove(); len(res) != 1 || res[0]["removed"] == true || !strings.Contains(res[0]["error"].(string), "terminal is open") {
		t.Fatalf("with a terminal open: %v", res)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("removed with a terminal open: %v", err)
	}
	tt.Close()
	for deadline := time.Now().Add(5 * time.Second); len(s.terms.List()) > 0; {
		if time.Now().After(deadline) {
			t.Fatal("the terminal didn't close")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if res := remove(); len(res) != 1 || res[0]["removed"] != true {
		t.Fatalf("remove: %v", res)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}

	if w := s.do("POST", "/api/terms", `{"sessionId":"5e55105e55105e51","cols":80,"rows":24}`, as); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "removed to free disk") {
		t.Fatalf("a terminal in a removed worktree: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "/api/sessions/archived-worktrees", "", as)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"worktrees":[]`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}

	w = s.do("POST", "/api/sessions/5e55105e55105e51/worktree", "", as)
	if w.Code != 200 || strings.Contains(w.Body.String(), "worktreeRemoved") {
		t.Fatalf("recreate: %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
		t.Fatalf("not made again: %v", err)
	}
}
