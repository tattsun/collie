package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// The Files tab: what comes back is only ever downloaded (or shown in a
// sandbox), only those who see the session read files, and only its
// starter adds files to its folder (others' sessions are view-only).
func TestWorkFiles(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, _ := s.users.CreateUser("bob", "", false)
	carol, _ := s.users.CreateUser("carol", "", false)
	g, _ := s.users.CreateGroup("team", s.owner)
	_ = s.users.SetMember(g.ID, bob.ID, "member")
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 64))
	files := map[string]string{
		"README.md":        "# app\n",
		"page.html":        "<script>alert(document.cookie)</script>",
		"logo.svg":         `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"shot.png":         string(png),
		"src/main.go":      "package main\n",
		".git/config":      "[core]\n",
		"data/report.xlsx": "PK\x03\x04",
	}
	for p, c := range files {
		_ = os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink("/etc/passwd", filepath.Join(dir, "passwd"))
	s.m.Store().PutProject(model.Project{ID: "gp", Name: "app", Path: dir, OwnerGroup: g.ID, Runtime: "container"})
	s.m.Store().PutSession(model.Session{ID: "s1", ProjectID: "gp", Owner: s.owner, Shared: true, Cwd: dir})
	s.m.Store().PutSession(model.Session{ID: "s2", ProjectID: "gp", Owner: s.owner, Cwd: dir}) // private
	s.m.Store().PutSession(model.Session{ID: "s3", ProjectID: "gp", Owner: bob.ID, Shared: true, Cwd: dir})
	hostDir := t.TempDir()
	s.m.Store().PutProject(model.Project{ID: "hp", Name: "srv", Path: hostDir, OwnerGroup: g.ID, Runtime: "host"})
	as := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	asBob, asCarol, asOwner := as(bob.ID), as(carol.ID), as(s.owner)

	// Listing.
	w := s.do("GET", "/api/sessions/s3/files?path=", "", asBob)
	var l struct {
		Name     string
		Path     string
		Writable bool
		ReadOnly string
		Entries  []struct{ Name, Kind string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if l.Name != "app" || !l.Writable || len(l.Entries) != 8 || l.Entries[0].Name != ".git" {
		t.Errorf("list: %+v", l)
	}
	// Someone else's session: read, but view-only.
	w = s.do("GET", "/api/sessions/s1/files?path=", "", asBob)
	l.Writable, l.ReadOnly = true, ""
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil || w.Code != 200 || l.Writable || !strings.Contains(l.ReadOnly, "view-only") {
		t.Errorf("list someone else's session: %d %+v", w.Code, l)
	}
	for path, code := range map[string]int{
		"/api/sessions/s2/files":             404, // private to its starter
		"/api/projects/gp/files?path=..":     400,
		"/api/projects/gp/files?path=passwd": 400, // a link out
		"/api/projects/gp/files?path=nope":   404,
	} {
		if w := s.do("GET", path, "", asBob); w.Code != code {
			t.Errorf("GET %s: %d %s, want %d", path, w.Code, w.Body.String(), code)
		}
	}
	if w := s.do("GET", "/api/projects/gp/files", "", asCarol); w.Code != 404 {
		t.Errorf("an outsider lists the project: %d", w.Code)
	}
	if w := s.do("GET", "/api/projects/gp/files", ""); w.Code != 401 {
		t.Errorf("signed out: %d", w.Code)
	}

	// Downloads are attachments, whatever they hold.
	for _, p := range []string{"page.html", "logo.svg", "src/main.go"} {
		w := s.do("GET", "/api/sessions/s1/files/download?path="+p, "", asBob)
		h := w.Result().Header
		disp, params, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
		if w.Code != 200 || w.Body.String() != files[p] || h.Get("Content-Type") != "application/octet-stream" ||
			disp != "attachment" || params["filename"] != filepath.Base(p) ||
			!strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("download %s: %d %v", p, w.Code, h)
		}
	}
	// Shown inline only as an image or video, and sandboxed.
	for p, ctype := range map[string]string{"shot.png": "image/png", "logo.svg": "image/svg+xml", "page.html": "application/octet-stream", "README.md": "application/octet-stream"} {
		w := s.do("GET", "/api/projects/gp/files/download?inline=1&path="+p, "", asBob)
		h := w.Result().Header
		if w.Code != 200 || h.Get("Content-Type") != ctype || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("inline %s: %d %v", p, w.Code, h)
		}
		if inline := strings.HasPrefix(h.Get("Content-Disposition"), "inline"); inline != (ctype != "application/octet-stream") {
			t.Errorf("inline %s: %s", p, h.Get("Content-Disposition"))
		}
	}
	// The text preview asks for the start only.
	w = s.do("GET", "/api/projects/gp/files/download?path=src/main.go", "", asBob, header("Range", "bytes=0-6"))
	if w.Code != http.StatusPartialContent || w.Body.String() != "package" {
		t.Errorf("range: %d %q", w.Code, w.Body.String())
	}
	for _, p := range []string{"src", "passwd", "../etc/passwd"} {
		if w := s.do("GET", "/api/projects/gp/files/download?path="+p, "", asBob); w.Code == 200 {
			t.Errorf("downloaded %s: %q", p, w.Body.String())
		}
	}

	// A folder as a zip, without .git.
	w = s.do("GET", "/api/sessions/s1/files/zip?path=", "", asBob)
	if w.Code != 200 || w.Result().Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %v", w.Code, w.Result().Header)
	}
	if _, params, _ := mime.ParseMediaType(w.Result().Header.Get("Content-Disposition")); params["filename"] != "app.zip" {
		t.Errorf("zip name: %v", w.Result().Header.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["app/src/main.go"] || !names["app/data/report.xlsx"] || names["app/.git/config"] || names["app/passwd"] {
		t.Errorf("zip holds %v", names)
	}

	w = s.do("GET", "/api/sessions/s1/files/zip?check=1&path=src", "", asBob)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"files":1`) {
		t.Errorf("zip check: %d %s", w.Code, w.Body.String())
	}

	// Adding files.
	put := func(path, body string, opts ...reqOpt) int {
		return s.doBody("PUT", "/api/sessions/s3/files?path="+path, strings.NewReader(body), "application/octet-stream", opts...).Code
	}
	for _, sess := range []string{"s1", "s3"} {
		who := asBob
		if sess == "s3" {
			who = asOwner // an admin and the group's owner
		}
		if w := s.doBody("PUT", "/api/sessions/"+sess+"/files?path=planted.sh", strings.NewReader("x"), "application/octet-stream", who); w.Code != 403 {
			t.Errorf("upload into someone else's session %s: %d", sess, w.Code)
		}
		if w := s.do("POST", "/api/sessions/"+sess+"/files/folder", `{"path":"planted"}`, who); w.Code != 403 {
			t.Errorf("folder in someone else's session %s: %d", sess, w.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "planted.sh")); err == nil {
		t.Error("a file was added to someone else's session")
	}
	if c := put("uploads/依頼書.docx", "brief", asBob); c != 200 {
		t.Errorf("upload: %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "依頼書.docx")); string(b) != "brief" {
		t.Errorf("uploaded %q", b)
	}
	if c := put("README.md", "over", asBob); c != http.StatusConflict {
		t.Errorf("replaced without asking: %d", c)
	}
	if c := put("README.md&replace=1", "over", asBob); c != 200 {
		t.Errorf("replace: %d", c)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "README.md")); string(b) != "over" {
		t.Errorf("replaced with %q", b)
	}
	if c := put("src&replace=1", "x", asBob); c != http.StatusConflict {
		t.Errorf("a file over a folder: %d", c)
	}
	if c := put("../escape.txt", "x", asBob); c != 400 {
		t.Errorf("outside: %d", c)
	}
	if c := put("x.txt", "x", asCarol); c != 404 {
		t.Errorf("an outsider uploads: %d", c)
	}
	if c := put("x.txt", "x", asBob, header("Origin", "https://evil.example")); c != 403 {
		t.Errorf("cross-origin upload: %d", c)
	}
	if w := s.do("POST", "/api/projects/gp/files/folder", `{"path":"data/new"}`, asBob); w.Code != 200 {
		t.Errorf("new folder: %d %s", w.Code, w.Body.String())
	}
	if fi, err := os.Stat(filepath.Join(dir, "data", "new")); err != nil || !fi.IsDir() {
		t.Errorf("folder not made: %v", err)
	}
	if w := s.do("POST", "/api/projects/gp/files/folder", `{"path":"data/new"}`, asBob); w.Code != http.StatusConflict {
		t.Errorf("folder again: %d", w.Code)
	}

	// Editing: the ETag a file was read with guards against overwriting
	// what changed since.
	w = s.do("GET", "/api/sessions/s3/files/download?path=src/main.go", "", asBob)
	etag := w.Result().Header.Get("ETag")
	if w.Code != 200 || etag == "" {
		t.Fatalf("no ETag: %d %v", w.Code, w.Result().Header)
	}
	edit := func(path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
		return s.doBody("PUT", "/api/sessions/s3/files?edit=1&path="+path, strings.NewReader(body), "application/octet-stream", opts...)
	}
	if w := edit("src/main.go", "package app\n", asBob, header("If-Match", etag)); w.Code != 200 {
		t.Errorf("edit: %d %s", w.Code, w.Body.String())
	}
	if w := edit("src/main.go", "package stale\n", asBob, header("If-Match", etag)); w.Code != http.StatusPreconditionFailed || !strings.Contains(w.Body.String(), `"code":"changed"`) {
		t.Errorf("edit over a newer file: %d %s", w.Code, w.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src", "main.go")); string(b) != "package app\n" {
		t.Errorf("edited to %q", b)
	}
	if w := edit("passwd", "root::0:0::/root:/bin/sh\n", asBob); w.Code != 400 {
		t.Errorf("edit a link: %d %s", w.Code, w.Body.String())
	}
	if w := s.doBody("PUT", "/api/sessions/s1/files?edit=1&path=src/main.go", strings.NewReader("x"), "application/octet-stream", asBob); w.Code != 403 {
		t.Errorf("edit in someone else's session: %d", w.Code)
	}

	// Renaming and deleting.
	rename := func(sess, body string, opts ...reqOpt) int {
		return s.do("POST", "/api/sessions/"+sess+"/files/rename", body, opts...).Code
	}
	del := func(sess, path string, opts ...reqOpt) int {
		return s.do("DELETE", "/api/sessions/"+sess+"/files?path="+path, "", opts...).Code
	}
	if c := rename("s1", `{"from":"src","to":"lib"}`, asBob); c != 403 {
		t.Errorf("rename in someone else's session: %d", c)
	}
	if c := del("s1", "src", asBob); c != 403 {
		t.Errorf("delete in someone else's session: %d", c)
	}
	if c := del("s3", "src", asCarol); c != 404 {
		t.Errorf("an outsider deletes: %d", c)
	}
	if c := del("s3", "src", asBob, header("Origin", "https://evil.example")); c != 403 {
		t.Errorf("cross-origin delete: %d", c)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "main.go")); err != nil {
		t.Fatalf("src went: %v", err)
	}
	if c := rename("s3", `{"from":"src","to":"lib"}`, asBob); c != 200 {
		t.Errorf("rename: %d", c)
	}
	if c := rename("s3", `{"from":"lib/main.go","to":"README.md"}`, asBob); c != http.StatusConflict {
		t.Errorf("rename over a file: %d", c)
	}
	for body, code := range map[string]int{
		`{"from":"lib","to":"../out"}`:  400,
		`{"from":".git","to":"git"}`:    400,
		`{"from":"lib","to":"lib/sub"}`: 400,
		`{"from":"nope","to":"x"}`:      404,
	} {
		if c := rename("s3", body, asBob); c != code {
			t.Errorf("rename %s: %d, want %d", body, c, code)
		}
	}
	for path, code := range map[string]int{"": 400, "..": 400, ".git": 400, "nope": 404, "passwd": 200, "lib": 200} {
		if c := del("s3", path, asBob); c != code {
			t.Errorf("delete %q: %d, want %d", path, c, code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "lib")); err == nil {
		t.Error("lib is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "config")); err != nil {
		t.Errorf(".git: %v", err)
	}
	if _, err := os.Stat("/etc/passwd"); err != nil {
		t.Fatalf("deleted what a link led to: %v", err)
	}

	// A host-run project: members read, only admins add.
	_ = os.WriteFile(filepath.Join(hostDir, "notes.txt"), []byte("n"), 0o644)
	w = s.do("GET", "/api/projects/hp/files", "", asBob)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"writable":false`) {
		t.Errorf("member lists a host-run project: %d %s", w.Code, w.Body.String())
	}
	hput := func(opt reqOpt) int {
		return s.doBody("PUT", "/api/projects/hp/files?path=.git/hooks/pre-commit", strings.NewReader("#!/bin/sh\nid\n"), "application/octet-stream", opt).Code
	}
	if c := hput(asBob); c != 403 {
		t.Errorf("member adds to a host-run project: %d", c)
	}
	if w := s.do("POST", "/api/projects/hp/files/folder", `{"path":"x"}`, asBob); w.Code != 403 {
		t.Errorf("member makes a folder in a host-run project: %d", w.Code)
	}
	if _, err := os.Stat(filepath.Join(hostDir, ".git")); err == nil {
		t.Error("the member's hook is there")
	}
	if c := hput(asOwner); c != 200 {
		t.Errorf("admin adds to a host-run project: %d", c)
	}
	if w := s.do("DELETE", "/api/projects/hp/files?path=notes.txt", "", asBob); w.Code != 403 {
		t.Errorf("member deletes in a host-run project: %d", w.Code)
	}
	if w := s.do("POST", "/api/projects/hp/files/rename", `{"from":"notes.txt","to":"x.txt"}`, asBob); w.Code != 403 {
		t.Errorf("member renames in a host-run project: %d", w.Code)
	}
	if w := s.doBody("PUT", "/api/projects/hp/files?edit=1&path=notes.txt", strings.NewReader("x"), "application/octet-stream", asBob); w.Code != 403 {
		t.Errorf("member edits in a host-run project: %d", w.Code)
	}
	if b, _ := os.ReadFile(filepath.Join(hostDir, "notes.txt")); string(b) != "n" {
		t.Errorf("notes.txt: %q", b)
	}
}
