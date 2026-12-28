package server

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// zipped are the handlers whose answers go out compressed: those that may be
// long, and hold no tokens, sign-in codes or links. Add one only after a
// look at everything its answer can hold.
var zipped = []string{
	"getIssue",          // GET /api/issues/{id} (which the state had, too)
	"items",             // GET /api/sessions/{id}/items
	"openCodeModels",    // GET /api/projects/{id}/opencode/models
	"openCodeProviders", // GET /api/opencode/providers
	"projectChanges",    // GET /api/projects/{id}/changes
	"sessionChanges",    // GET /api/sessions/{id}/changes
	"state",             // GET /api/state
}

func TestZippedAnswersAreListed(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "writeZipJSON" {
					got = append(got, fn.Name.Name)
				}
				return true
			})
		}
	}
	slices.Sort(got)
	if got = slices.Compact(got); !slices.Equal(got, zipped) {
		t.Errorf("handlers that compress their answer: %v, want %v", got, zipped)
	}
}

// What a page loads most of is sent small: the state, earlier messages and
// the changes.
func TestLongAnswersAreZipped(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=bob", "-c", "user.email=bob@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	code := func(what string) []byte {
		var b strings.Builder
		for i := range 400 {
			fmt.Fprintf(&b, "func step%d() string { return %q }\n", i, fmt.Sprintf("%s %d", what, i*i))
		}
		return []byte(b.String())
	}
	git("init", "-q")
	_ = os.WriteFile(filepath.Join(dir, "steps.go"), code("before"), 0o644)
	git("add", ".")
	git("commit", "-qm", "Steps")
	_ = os.WriteFile(filepath.Join(dir, "steps.go"), code("after"), 0o644)

	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "app", Path: dir, OwnerUser: bob.ID, Git: true})
	st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: bob.ID, Cwd: dir, UpdatedAt: 1000})
	for i := range 80 {
		st.PutSession(model.Session{ID: fmt.Sprint("old", i), ProjectID: "p1", Owner: bob.ID, Title: fmt.Sprintf("Read the tests of part %d", i), Archived: true, UpdatedAt: int64(i)})
	}
	for i := range 120 {
		if err := st.AppendItem("s1", &model.Item{ID: fmt.Sprint("i", i), Kind: "text", Text: fmt.Sprintf("Step %d: the parser reads an empty line as the end of the block, 終わりの行です 🐕.", i*i)}); err != nil {
			t.Fatal(err)
		}
	}
	secret, err := s.users.NewSession(bob.ID, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	asBob, zips := cookie(sessionCookie, secret), header("Accept-Encoding", "gzip, deflate, br, zstd")

	for _, path := range []string{"/api/state", "/api/sessions/s1/items?limit=300", "/api/sessions/s1/changes", "/api/projects/p1/changes"} {
		plain, zip := s.do("GET", path, "", asBob), s.do("GET", path, "", asBob, zips)
		if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || !json.Valid(plain.Body.Bytes()) {
			t.Fatalf("%s without gzip: %d %v %.200s", path, plain.Code, plain.Header(), plain.Body)
		}
		if zip.Code != 200 || zip.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: %d, encoding %q, %d bytes", path, zip.Code, zip.Header().Get("Content-Encoding"), plain.Body.Len())
			continue
		}
		for _, w := range []string{zip.Header().Get("Vary"), plain.Header().Get("Vary")} {
			if w != "Accept-Encoding" {
				t.Errorf("%s: Vary %q", path, w)
			}
		}
		if h := zip.Header(); h.Get("Cache-Control") != "no-store" || h.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %v", path, h)
		}
		if zip.Body.Len()*3 > plain.Body.Len() {
			t.Errorf("%s: %d bytes compressed, of %d", path, zip.Body.Len(), plain.Body.Len())
		}
		zr, err := gzip.NewReader(zip.Body)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := io.ReadAll(zr); err != nil || string(b) != plain.Body.String() {
			t.Errorf("%s: compressed, it says something else (%v)", path, err)
		}
	}
}

// Small answers stay as they are, and so do those about a sign-in, whatever
// the page takes.
func TestOtherAnswersAreNotZipped(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	s.m.Store().PutProject(model.Project{ID: "p1", Name: "app", Path: t.TempDir(), OwnerUser: bob.ID})
	s.m.Store().PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: bob.ID})
	secret, err := s.users.NewSession(bob.ID, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/sessions/s1/items", "/api/auth/status", "/api/me", "/api/me/env", "/api/me/claude/accounts"} {
		w := s.do("GET", path, "", cookie(sessionCookie, secret), header("Accept-Encoding", "gzip"))
		if w.Header().Get("Content-Encoding") != "" || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
	}
}
