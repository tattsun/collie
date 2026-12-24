package help

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func testBase() fstest.MapFS {
	return fstest.MapFS{
		"setup.md":                     {Data: []byte("# Setup\n\ntext")},
		"setup.ja.md":                  {Data: []byte("# セットアップ\n")},
		"manual/README.md":             {Data: []byte("```\n# not a title\n```\n# Collie user manual\n")},
		"manual/README.ja.md":          {Data: []byte("# Collie ユーザーマニュアル\n")},
		"manual/images/changes.webp":   {Data: []byte("RIFF")},
		"manual/images/changes.ja.svg": {Data: []byte("<svg/>")},
		"manual/page.html":             {Data: []byte("<script></script>")},
		"manual/untitled.md":           {Data: []byte("no heading")},
	}
}

func TestIndex(t *testing.T) {
	l := New(testBase(), Pages{Dir: "extra", FS: fstest.MapFS{
		"README.ja.md":    {Data: []byte("# 追加の機能\n")},
		"images/a.ja.png": {Data: []byte("png")},
	}})
	got := l.Index()
	want := Index{Extra: "extra", Pages: []Page{
		{Path: "extra/README", Title: map[string]string{"ja": "追加の機能"}},
		{Path: "manual/README", Title: map[string]string{"en": "Collie user manual", "ja": "Collie ユーザーマニュアル"}},
		{Path: "manual/untitled", Title: map[string]string{"en": "untitled"}},
		{Path: "setup", Title: map[string]string{"en": "Setup", "ja": "セットアップ"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Index() = %+v\nwant %+v", got, want)
	}
	if b, err := l.ReadFile("extra/images/a.ja.png"); err != nil || string(b) != "png" {
		t.Errorf("ReadFile(extra image) = %q, %v", b, err)
	}
	if _, err := l.ReadFile("manual/page.html"); err == nil {
		t.Error("an HTML page was served")
	}
	var names []string
	_ = l.Markdown(func(n string, _ []byte) error { names = append(names, n); return nil })
	if want := []string{"extra/README.ja.md", "manual/README.ja.md", "manual/README.md", "manual/untitled.md", "setup.ja.md", "setup.md"}; !reflect.DeepEqual(names, want) {
		t.Errorf("Markdown names = %v, want %v", names, want)
	}
}

func TestExtraLeftOut(t *testing.T) {
	for _, dir := range []string{"", ".", "a/b", "../x", "manual"} {
		l := New(testBase(), Pages{Dir: dir, FS: fstest.MapFS{"README.md": {Data: []byte("# x")}}})
		if l.Extra() != "" {
			t.Errorf("Dir %q: Extra() = %q", dir, l.Extra())
		}
		for _, p := range l.Index().Pages {
			if p.Title["en"] == "x" {
				t.Errorf("Dir %q: the build's page is in the index as %q", dir, p.Path)
			}
		}
	}
}

func TestHandler(t *testing.T) {
	h := New(testBase(), Pages{}).Handler()
	get := func(path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := get("/api/help", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"manual/README"`) {
		t.Errorf("index: %d %s", w.Code, w.Body)
	}
	w := get("/api/help/setup.ja.md", "")
	if w.Code != 200 || w.Body.String() != "# セットアップ\n" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("page: %d %q %q", w.Code, w.Body, w.Header().Get("Content-Type"))
	}
	if w := get("/api/help/setup.ja.md", w.Header().Get("ETag")); w.Code != http.StatusNotModified {
		t.Errorf("with its ETag: %d", w.Code)
	}
	if w := get("/api/help/manual/images/changes.webp", ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/webp" {
		t.Errorf("image: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	// A diagram: drawing and its style, nothing that runs, even opened on its own.
	w = get("/api/help/manual/images/changes.ja.svg", "")
	if csp := w.Header().Get("Content-Security-Policy"); w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.HasPrefix(csp, "sandbox; default-src 'none'") || strings.Contains(csp, "script") {
		t.Errorf("diagram: %d %q %q", w.Code, w.Header().Get("Content-Type"), csp)
	}
	for _, p := range []string{"/api/help/nope.md", "/api/help/manual/page.html", "/api/help/../setup.md", "/api/help/manual"} {
		if w := get(p, ""); w.Code == 200 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}

// Collie's own folders made at start (the release notes) are its docs, not
// the build's: Extra doesn't name them, and the build can't take their name.
func TestOwnPages(t *testing.T) {
	notes := Pages{Dir: "releases", FS: fstest.MapFS{"README.md": {Data: []byte("# Release notes\n")}}}
	l := New(testBase(), Pages{Dir: "releases", FS: fstest.MapFS{"README.md": {Data: []byte("# theirs")}}}, notes,
		Pages{Dir: "manual", FS: fstest.MapFS{"README.md": {Data: []byte("# not Collie's manual")}}})
	if l.Extra() != "" {
		t.Errorf("Extra() = %q, want none (the name is Collie's)", l.Extra())
	}
	if b, err := l.ReadFile("releases/README.md"); err != nil || string(b) != "# Release notes\n" {
		t.Errorf("ReadFile(releases/README.md) = %q, %v", b, err)
	}
	if b, _ := l.ReadFile("manual/README.md"); strings.Contains(string(b), "not Collie's") {
		t.Error("an own folder replaced Collie's manual")
	}
	l = New(testBase(), Pages{Dir: "extra", FS: fstest.MapFS{"README.md": {Data: []byte("# x")}}}, notes)
	if l.Extra() != "extra" {
		t.Errorf("Extra() = %q, want extra", l.Extra())
	}
	found := false
	for _, p := range l.Index().Pages {
		found = found || p.Path == "releases/README"
	}
	if !found {
		t.Error("releases/README not in the index")
	}
}
