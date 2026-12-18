package relnotes

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tattsun/collie/docs"
	"github.com/tattsun/collie/internal/auth"
)

func mapFS(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for k, v := range files {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return m
}

func versions(ns []Note) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Version)
	}
	return out
}

func TestLoad(t *testing.T) {
	n, err := Load(Source{FS: mapFS(map[string]string{
		"v0.7.9.md":         "- nine",
		"v0.7.9.ja.md":      "- 九",
		"v0.7.10.md":        "- ten\n\n## For admins\n\n- for admins\n",
		"v0.8.0-rc.1.md":    "- rc",
		"v0.8.0.md":         "- eight",
		"README.md":         "# not a version",
		"next/v0.9.0.md":    "- not yet",
		"v0.7.8.txt":        "- not Markdown",
		"v0.7.10.ja.md":     "- 十\n\n## 管理者向け\n\n- 管理者に\n",
		"notes-v0.7.11.md":  "- named like another build's",
		"notes-v0.7.12.md":  "- also",
		"v0.7.7.en.md":      "- seven",
		"v0.7.7.md.orig":    "- left out",
		"v0.7.6.draft.md":   "- left out too",
		"v0.7.5.ja.md":      "- 五だけ",
		"v0.7.3.ja.ja.md":   "- left out",
		"v0.7.4.ja.md.orig": "- left out",
	})})
	if err == nil || !strings.Contains(err.Error(), "notes-v0.7.11, notes-v0.7.12") {
		t.Errorf("Load error = %v, want the versions named otherwise", err)
	}
	if got, want := versions(n.List()), []string{"v0.8.0", "v0.8.0-rc.1", "v0.7.10", "v0.7.9", "v0.7.7", "v0.7.5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
	ten := n.List()[2]
	if ten.Text["en"] != "- ten" || ten.Admin["en"] != "- for admins" || ten.Text["ja"] != "- 十" || ten.Admin["ja"] != "- 管理者に" {
		t.Errorf("v0.7.10 = %+v", ten)
	}
	if text, _, shown := n.List()[0].In("ja"); text != "- eight" || shown != "en" {
		t.Errorf("v0.8.0 in ja = %q (%s), want the English", text, shown)
	}
	if text, _, shown := n.List()[5].In("en"); text != "- 五だけ" || shown != "ja" {
		t.Errorf("v0.7.5 in en = %q (%s), want the Japanese", text, shown)
	}
}

// A build's notes in Japanese only, named after its own versions, as the
// enterprise edition writes them.
func TestLoadJapaneseSource(t *testing.T) {
	n, err := Load(Source{FS: mapFS(map[string]string{
		"ee-v1.9.0.md":  "- 九",
		"ee-v1.51.0.md": "- 五十一",
		"ee-v1.6.1.md":  "- 六",
	}), Lang: "ja"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := versions(n.List()), []string{"ee-v1.51.0", "ee-v1.9.0", "ee-v1.6.1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
	if text, _, shown := n.List()[0].In("en"); text != "- 五十一" || shown != "ja" {
		t.Errorf("in en = %q (%s)", text, shown)
	}
	b, err := fs.ReadFile(n.Pages(), "README.ja.md")
	if err != nil || !strings.Contains(string(b), "## ee-v1.51.0\n\n- 五十一\n") {
		t.Errorf("page = %q, %v", b, err)
	}
	if _, err := fs.ReadFile(n.Pages(), "README.md"); err == nil {
		t.Error("an English page of notes written in Japanese only")
	}
	if _, err := Load(Source{FS: mapFS(map[string]string{"v1.md": "- x"}), Lang: "fr"}); err == nil {
		t.Error("notes in French loaded")
	}
	if _, err := Load(Source{FS: mapFS(map[string]string{"README.md": "x"})}); err != ErrNoNotes {
		t.Errorf("no notes: %v", err)
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string][2]string{
		"- a\n- b\n":                            {"- a\n- b", ""},
		"- a\n\n## For admins\n\n- b\n":         {"- a", "- b"},
		"## 管理者向け\n- b":                         {"", "- b"},
		"- a\n```\n## For admins\n```\n":        {"- a\n```\n## For admins\n```", ""},
		"- a\r\n## For admins  \r\n- b\r\n":     {"- a", "- b"},
		"- a\n### For admins\n- b":              {"- a\n### For admins\n- b", ""},
		"- a\n## For admins of the server\n- b": {"- a\n## For admins of the server\n- b", ""},
	} {
		all, admin := Split(in)
		if all != want[0] || admin != want[1] {
			t.Errorf("Split(%q) = %q, %q; want %q, %q", in, all, admin, want[0], want[1])
		}
	}
}

func TestPages(t *testing.T) {
	n, err := Load(Source{FS: mapFS(map[string]string{
		"v1.1.0.md":    "- one one\n\n## For admins\n\n- admins",
		"v1.1.0.ja.md": "- 一一",
		"v1.0.0.md":    "## For admins\n\n- only admins",
	})})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := fs.ReadFile(n.Pages(), "README.md")
	want := "# Release notes\n\n" + pageText["en"][1] + "\n\n## v1.1.0\n\n- one one\n\n### For admins\n\n- admins\n\n## v1.0.0\n\n### For admins\n\n- only admins\n"
	if string(b) != want {
		t.Errorf("README.md =\n%s\nwant\n%s", b, want)
	}
	b, _ = fs.ReadFile(n.Pages(), "README.ja.md")
	if !strings.HasPrefix(string(b), "# リリースノート\n") || !strings.Contains(string(b), "## v1.1.0\n\n- 一一\n\n## v1.0.0\n\n### For admins\n\n- only admins\n") {
		t.Errorf("README.ja.md =\n%s", b)
	}
	if err := fstest.TestFS(n.Pages(), "README.md", "README.ja.md"); err != nil {
		t.Error(err)
	}
}

func testNotes(t *testing.T, vs ...string) *Notes {
	t.Helper()
	files := map[string]string{}
	for _, v := range vs {
		files[v+".md"] = "- " + v
	}
	n, err := Load(Source{FS: mapFS(files)})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReadState(t *testing.T) {
	dir := t.TempDir()
	start := time.UnixMilli(1_000_000)
	n := testNotes(t, "v0.7.60", "v0.7.61", "v0.7.62", "v0.7.63", "v0.7.64")
	s, err := Open(dir, n, start)
	if err != nil {
		t.Fatal(err)
	}
	old := auth.User{ID: "old", CreatedAt: start.UnixMilli() - 1}
	unknown := auth.User{ID: "older"} // from before users had a creation time
	fresh := auth.User{ID: "new", CreatedAt: start.UnixMilli() + 1}
	unread := func(u auth.User) []string {
		t.Helper()
		v, err := s.View(u, "en", false)
		if err != nil {
			t.Fatal(err)
		}
		return v.Unread
	}
	// Those who were there see the newest few; someone new, none.
	if got, want := unread(old), []string{"v0.7.64", "v0.7.63", "v0.7.62"}; !reflect.DeepEqual(got, want) {
		t.Errorf("old user's unread = %v, want %v", got, want)
	}
	if got := unread(unknown); len(got) != FirstUnread {
		t.Errorf("user without a creation time: unread = %v", got)
	}
	if got := unread(fresh); len(got) != 0 {
		t.Errorf("new user's unread = %v, want none", got)
	}

	// A restart on a newer version: the first time stays as it was, the
	// new user has read up to what was there when they first looked.
	n = testNotes(t, "v0.7.60", "v0.7.61", "v0.7.62", "v0.7.63", "v0.7.64", "v0.7.65", "v0.7.66")
	if s, err = Open(dir, n, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, want := unread(old), []string{"v0.7.66", "v0.7.65", "v0.7.64", "v0.7.63", "v0.7.62"}; !reflect.DeepEqual(got, want) {
		t.Errorf("old user's unread after skipping = %v, want %v", got, want)
	}
	if got, want := unread(fresh), []string{"v0.7.66", "v0.7.65"}; !reflect.DeepEqual(got, want) {
		t.Errorf("new user's unread after an update = %v, want %v", got, want)
	}
	newer := auth.User{ID: "newer", CreatedAt: start.Add(2 * time.Hour).UnixMilli()}
	if got := unread(newer); len(got) != 0 {
		t.Errorf("a user made after the update: unread = %v", got)
	}

	// Reading: up to a version, never back.
	if err := s.MarkRead(old, "v0.7.65"); err != nil {
		t.Fatal(err)
	}
	if got, want := unread(old), []string{"v0.7.66"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after reading up to v0.7.65: unread = %v, want %v", got, want)
	}
	if err := s.MarkRead(old, "v0.7.61"); err != nil {
		t.Fatal(err)
	}
	if got := unread(old); len(got) != 1 {
		t.Errorf("reading an older version went back: unread = %v", got)
	}
	if err := s.MarkRead(old, "v9.9.9"); err != ErrUnknownVersion {
		t.Errorf("MarkRead(unknown version) = %v", err)
	}
	if err := s.MarkRead(old, "v0.7.66"); err != nil {
		t.Fatal(err)
	}
	if got := unread(old); len(got) != 0 {
		t.Errorf("after reading everything: unread = %v", got)
	}

	// The same on another device: it is the server's.
	if s, err = Open(dir, n, start.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := unread(old); len(got) != 0 {
		t.Errorf("after a restart: unread = %v", got)
	}

	// Rolled back to an older version: nothing read is new again.
	if s, err = Open(dir, testNotes(t, "v0.7.60", "v0.7.61"), start.Add(4*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := unread(old); len(got) != 0 {
		t.Errorf("after a rollback: unread = %v", got)
	}
}

// A server file that can't be read starts over: the store still works.
func TestOpenDamaged(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "release-notes.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, testNotes(t, "v1.0.0"), time.UnixMilli(10))
	if err == nil || s == nil {
		t.Fatalf("Open = %v, %v", s, err)
	}
	if v, _ := s.View(auth.User{ID: "u", CreatedAt: 1}, "en", false); len(v.Unread) != 1 {
		t.Errorf("unread = %v", v.Unread)
	}
	if s, err = Open(dir, testNotes(t, "v1.0.0"), time.UnixMilli(20)); err != nil || s.since.At != 10 {
		t.Errorf("after starting over: %v, since %+v", err, s.since)
	}
}

// Notes named otherwise (another build's) start over, as the first time.
func TestReadStateOtherNames(t *testing.T) {
	dir := t.TempDir()
	start := time.UnixMilli(1_000_000)
	u := auth.User{ID: "u", CreatedAt: 1}
	s, err := Open(dir, testNotes(t, "v0.7.66", "v0.7.67"), start)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRead(u, "v0.7.67"); err != nil {
		t.Fatal(err)
	}
	ee := testNotes(t, "ee-v1.49.0", "ee-v1.50.0", "ee-v1.51.0", "ee-v1.52.0")
	if s, err = Open(dir, ee, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	v, _ := s.View(u, "en", false)
	if want := []string{"ee-v1.52.0", "ee-v1.51.0", "ee-v1.50.0"}; !reflect.DeepEqual(v.Unread, want) {
		t.Errorf("unread = %v, want %v", v.Unread, want)
	}
	if err := s.MarkRead(u, "ee-v1.52.0"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "users", "u", "release-notes.json"))
	var f userFile
	if err := json.Unmarshal(b, &f); err != nil || !reflect.DeepEqual(f.Read, map[string]string{"v": "v0.7.67", "ee-v": "ee-v1.52.0"}) {
		t.Errorf("kept %s (%v)", b, err)
	}
}

func TestViewForAdmins(t *testing.T) {
	n, err := Load(Source{FS: mapFS(map[string]string{
		"v1.2.0.md": "- for everyone\n\n## For admins\n\n- for admins",
		"v1.1.0.md": "## For admins\n\n- for admins only",
		"v1.0.0.md": "- one",
	})})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(t.TempDir(), n, time.UnixMilli(10))
	if err != nil {
		t.Fatal(err)
	}
	member, _ := s.View(auth.User{ID: "m", CreatedAt: 1}, "ja", false)
	if !reflect.DeepEqual(member.Unread, []string{"v1.2.0", "v1.0.0"}) || len(member.Notes) != 2 || member.Notes[0].Admin != "" || member.Notes[0].Lang != "en" {
		t.Errorf("a member's view = %+v", member)
	}
	admin, _ := s.View(auth.User{ID: "a", CreatedAt: 1, Admin: true}, "en", true)
	if !reflect.DeepEqual(admin.Unread, []string{"v1.2.0", "v1.1.0", "v1.0.0"}) || len(admin.Notes) != 3 || admin.Notes[1].Admin != "- for admins only" {
		t.Errorf("an admin's view = %+v", admin)
	}
}

func TestHandler(t *testing.T) {
	s, err := Open(t.TempDir(), testNotes(t, "v1.0.0", "v1.1.0"), time.UnixMilli(10))
	if err != nil {
		t.Fatal(err)
	}
	u := auth.User{ID: "u", CreatedAt: 1}
	h := s.Handler(func(r *http.Request) auth.User {
		if r.Header.Get("X-Test-User") == "" {
			return auth.User{}
		}
		return u
	})
	do := func(method, target, body string, signedIn bool) (int, View) {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		if signedIn {
			r.Header.Set("X-Test-User", "u")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var v View
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	if code, _ := do("GET", "/api/release-notes", "", false); code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", code)
	}
	code, v := do("GET", "/api/release-notes?lang=ja&unread=1", "", true)
	if code != 200 || !reflect.DeepEqual(v.Unread, []string{"v1.1.0", "v1.0.0"}) || len(v.Notes) != 2 || v.Notes[0].Text != "- v1.1.0" {
		t.Errorf("GET = %d %+v", code, v)
	}
	if code, _ := do("POST", "/api/release-notes/read", `{"version":"v2"}`, true); code != http.StatusBadRequest {
		t.Errorf("unknown version: %d", code)
	}
	if code, _ := do("POST", "/api/release-notes/read", `{`, true); code != http.StatusBadRequest {
		t.Errorf("bad body: %d", code)
	}
	code, v = do("POST", "/api/release-notes/read?unread=1", `{"version":"v1.1.0"}`, true)
	if code != 200 || v.Read != "v1.1.0" || len(v.Unread) != 0 || len(v.Notes) != 0 {
		t.Errorf("POST read = %d %+v", code, v)
	}
	if code, v = do("GET", "/api/release-notes", "", true); len(v.Notes) != 2 || len(v.Unread) != 0 {
		t.Errorf("GET after reading = %d %+v", code, v)
	}
}

// Collie's own notes (docs/releases): every version in both languages,
// named alike, and written as docs/releasing.md says: lists of what
// changed, an admins' part at most, no links or images (the notes are
// also the GitHub release's text, where links between the docs don't
// lead anywhere), no raw HTML. The notes of the version to come
// (docs/releases/next) too.
func TestCollieNotes(t *testing.T) {
	n, err := Load(Source{FS: docs.Releases()})
	if err != nil {
		t.Fatal(err)
	}
	if len(n.List()) == 0 || n.scheme != "v" {
		t.Fatalf("notes %v, named like %q", versions(n.List()), n.scheme)
	}
	for _, x := range n.List() {
		for _, l := range []string{"en", "ja"} {
			if _, ok := x.Text[l]; !ok {
				t.Errorf("%s has no notes in %s", x.Version, l)
			}
		}
	}
	files := map[string][]byte{}
	_ = fs.WalkDir(docs.Releases(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files[p], _ = fs.ReadFile(docs.Releases(), p)
		}
		return nil
	})
	next, _ := filepath.Glob("../../docs/releases/next/*")
	for _, p := range next {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files["next/"+filepath.Base(p)] = b
	}
	for name, b := range files {
		checkNote(t, name, string(b))
	}
	for name := range files {
		other := strings.TrimSuffix(name, ".md") + ".ja.md"
		if base, ok := strings.CutSuffix(name, ".ja.md"); ok {
			other = base + ".md"
		}
		if _, ok := files[other]; !ok {
			t.Errorf("%s has no %s", name, other)
		}
	}
}

var (
	noteLink = regexp.MustCompile(`\]\(|<[a-zA-Z/!]`)
	listItem = regexp.MustCompile(`^(  )*- \S`)
)

// checkNote checks a notes file is as docs/releasing.md says.
func checkNote(t *testing.T, name, text string) {
	t.Helper()
	if !strings.HasSuffix(name, ".md") {
		t.Errorf("%s: not a notes file (<version>.md, <version>.ja.md)", name)
		return
	}
	if !strings.HasPrefix(name, "next/") {
		if _, _, ok := fileOf(name, "en"); !ok {
			t.Errorf("%s: not named like a version (v0.7.68.md)", name)
		}
	}
	if strings.TrimSpace(text) == "" {
		t.Errorf("%s: empty", name)
	}
	if noteLink.MatchString(text) {
		t.Errorf("%s: has a link, an image or HTML: name the screen and its buttons instead", name)
	}
	all, admin := Split(text)
	for _, part := range []string{all, admin} {
		for i, line := range strings.Split(part, "\n") {
			if line != "" && !listItem.MatchString(line) && !strings.HasPrefix(line, "    ") {
				t.Errorf("%s: line %q: notes are list items (- …), sub-items indented by two spaces", name, line)
			}
			if i == 0 && line != "" && !strings.HasPrefix(line, "- ") {
				t.Errorf("%s: starts with %q, not an item", name, line)
			}
		}
	}
	if strings.Contains(text, "## ") && admin == "" {
		t.Errorf("%s: a heading other than %q / %q", name, adminHeadings[0], adminHeadings[1])
	}
	if bytes.Count([]byte(text), []byte("\n## ")) > 1 {
		t.Errorf("%s: more than one heading", name)
	}
	if !slices.Contains([]string{"\n"}, text[len(text)-1:]) {
		t.Errorf("%s: doesn't end with a line break", name)
	}
}
