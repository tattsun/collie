// Package help is the documentation Collie shows under Help and hands to
// the Home agent: Collie's own docs folder (the user manual in manual/ and
// the topic docs), and the pages a build of Collie adds next to it.
//
// Pages are Markdown files, name.md in English and name.ja.md in
// Japanese; a page with only one of the two is shown in either language.
// A page's path is its file's path without .md or .ja.md
// ("manual/sessions"), and its title is its first "# " heading.
package help

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
)

// Pages are what a build adds: Markdown pages with their images, starting
// from a README.md (or README.ja.md). Help shows them in a folder of their
// own named Dir, next to Collie's docs, so their links to Collie's pages
// start with ../ (../manual/sessions.md).
type Pages struct {
	Dir string
	FS  fs.FS
}

// Page is one page of the index.
type Page struct {
	Path string `json:"path"`
	// Title by language ("en", "ja"): the languages the page is written in.
	Title map[string]string `json:"title"`
}

// Index lists the pages, in the order of their paths.
type Index struct {
	Pages []Page `json:"pages"`
	// Extra is the folder of the pages a build adds ("" if none).
	Extra string `json:"extra,omitempty"`
}

// Library is Collie's docs with the pages a build adds.
type Library struct {
	base  fs.FS
	extra Pages
	// own are folders of Collie's own docs made as it starts (the release
	// notes, see relnotes), next to base's.
	own []Pages

	once  sync.Once
	index Index
	files map[string]fs.FS // a file's path → the FS it is read from (under its own path there)
	names map[string]string
}

// New makes the library of base (Collie's docs folder) and the pages a
// build adds (none if extra.FS is nil). own are more folders of Collie's
// docs, made as it starts rather than kept in base: they are Collie's own
// pages, not the build's (Extra doesn't name them). Pages whose Dir is not
// a single folder name, or is taken by Collie's docs, are left out; the
// build's pages also when one of own has their name.
func New(base fs.FS, extra Pages, own ...Pages) *Library {
	l := &Library{base: base}
	taken := func(p Pages) bool {
		if !fs.ValidPath(p.Dir) || p.Dir == "." || strings.Contains(p.Dir, "/") {
			log.Printf("help: pages under %q left out: not a folder name", p.Dir)
			return true
		}
		if base != nil {
			if _, err := fs.Stat(base, p.Dir); err == nil {
				log.Printf("help: pages under %q left out: Collie's docs have that name", p.Dir)
				return true
			}
		}
		return false
	}
	for _, p := range own {
		if p.FS != nil && !taken(p) && !slices.ContainsFunc(l.own, func(q Pages) bool { return q.Dir == p.Dir }) {
			l.own = append(l.own, p)
		}
	}
	if extra.FS != nil && !taken(extra) {
		if slices.ContainsFunc(l.own, func(q Pages) bool { return q.Dir == extra.Dir }) {
			log.Printf("help: pages under %q left out: Collie's docs have that name", extra.Dir)
		} else {
			l.extra = extra
		}
	}
	return l
}

// kinds are the files a library serves, by extension.
var kinds = map[string]string{
	".md":   "text/markdown; charset=utf-8",
	".png":  "image/png",
	".webp": "image/webp",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	// The docs' diagrams (tools/diagrams): Help puts them into the page.
	".svg": "image/svg+xml",
}

func (l *Library) load() {
	l.once.Do(func() {
		l.files = map[string]fs.FS{}
		l.names = map[string]string{}
		titles := map[string]map[string]string{}
		add := func(fsys fs.FS, prefix string) {
			if fsys == nil {
				return
			}
			_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || kinds[strings.ToLower(path.Ext(p))] == "" {
					return nil
				}
				full := path.Join(prefix, p)
				l.files[full] = fsys
				l.names[full] = p
				if !strings.HasSuffix(p, ".md") {
					return nil
				}
				page, lang := pageOf(full)
				if titles[page] == nil {
					titles[page] = map[string]string{}
				}
				b, _ := fs.ReadFile(fsys, p)
				titles[page][lang] = title(b, path.Base(page))
				return nil
			})
		}
		add(l.base, "")
		for _, p := range l.own {
			add(p.FS, p.Dir)
		}
		if l.extra.FS != nil {
			add(l.extra.FS, l.extra.Dir)
			l.index.Extra = l.extra.Dir
		}
		for p, t := range titles {
			l.index.Pages = append(l.index.Pages, Page{Path: p, Title: t})
		}
		slices.SortFunc(l.index.Pages, func(a, b Page) int { return strings.Compare(a.Path, b.Path) })
	})
}

// pageOf is the page a Markdown file is, and its language.
func pageOf(file string) (page, lang string) {
	if p, ok := strings.CutSuffix(file, ".ja.md"); ok {
		return p, "ja"
	}
	return strings.TrimSuffix(file, ".md"), "en"
}

// title is a page's first "# " heading (or def without one).
func title(b []byte, def string) string {
	fence := false
	for line := range bytes.Lines(b) {
		s := strings.TrimSpace(string(line))
		if strings.HasPrefix(s, "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(s, "# ") {
			return strings.TrimSpace(strings.TrimLeft(s, "# "))
		}
	}
	return def
}

// Index lists the pages.
func (l *Library) Index() Index {
	l.load()
	return l.index
}

// Extra is the folder of the pages a build adds ("" if none).
func (l *Library) Extra() string { return l.Index().Extra }

// ReadFile reads a file of the library by its path ("manual/sessions.ja.md").
func (l *Library) ReadFile(name string) ([]byte, error) {
	l.load()
	fsys, ok := l.files[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return fs.ReadFile(fsys, l.names[name])
}

// Markdown calls f with each Markdown file, in the order of their paths.
func (l *Library) Markdown(f func(name string, b []byte) error) error {
	l.load()
	var names []string
	for n := range l.files {
		if strings.HasSuffix(n, ".md") {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		b, err := l.ReadFile(n)
		if err != nil {
			return err
		}
		if err := f(n, b); err != nil {
			return err
		}
	}
	return nil
}

// Handler serves the library to signed-in users: GET /api/help is the
// index, GET /api/help/<file> a page's Markdown or an image.
func (l *Library) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/help", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-cache")
		_ = json.NewEncoder(w).Encode(l.Index())
	})
	mux.HandleFunc("GET /api/help/{file...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		b, err := l.ReadFile(name)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		ct := kinds[strings.ToLower(path.Ext(name))]
		if ct == "" {
			ct = mime.TypeByExtension(path.Ext(name))
		}
		sum := sha256.Sum256(b)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", ct)
		// The pages are read by Collie's script, never shown as documents.
		// A diagram opened on its own may style itself, nothing more.
		csp := "sandbox; default-src 'none'"
		if ct == kinds[".svg"] {
			csp += "; style-src 'unsafe-inline'"
		}
		w.Header().Set("Content-Security-Policy", csp)
		_, _ = w.Write(b)
	})
	return mux
}
