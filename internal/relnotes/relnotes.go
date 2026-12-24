// Package relnotes is the release notes Collie shows its users: what each
// version lets them do, in plain words, from notes written in the
// repository and built into the binary (docs/releases, see
// docs/releasing.md), never fetched from anywhere.
//
// Each user has read them up to a version, kept on the server so that it
// is the same on all their devices (state.go). The web app shows the
// versions after it until they open the notes, and Help and the Home agent
// get them all as one page (Pages).
package relnotes

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing/fstest"
)

// Source is where a build's release notes come from: a folder with a file
// for each version and language, <version>.md and <version>.ja.md
// ("v0.7.68.md", "acme-v1.52.0.md"). Its name is the version as Collie shows
// it and as it keeps who read what: a name of letters and hyphens, if any,
// then numbers with dots, and maybe a suffix ("v0.8.0-rc.1").
//
// A file is a Markdown list of what changed, for everyone, and may end
// with a section for admins only, under a heading "## For admins" (in a
// Japanese file "## 管理者向け"). Other files, and folders, are left out.
type Source struct {
	FS fs.FS
	// Lang is the language of the <version>.md files: "en" (also when
	// empty) or "ja". <version>.ja.md and <version>.en.md are always
	// in theirs.
	Lang string
}

// Note is the notes of one version.
type Note struct {
	Version string
	// Text and Admin by language ("en", "ja"): Markdown, for everyone and
	// for admins only ("" if none).
	Text  map[string]string
	Admin map[string]string
}

// In is the note in lang, or in the other language when it isn't written
// in lang, and which language that is.
func (n Note) In(lang string) (text, admin, shown string) {
	shown = lang
	if _, ok := n.Text[lang]; !ok {
		shown = "en"
		if _, ok := n.Text["en"]; !ok {
			shown = "ja"
		}
	}
	return n.Text[shown], n.Admin[shown], shown
}

// Notes are a source's notes, newest first.
type Notes struct {
	list []Note
	// scheme is the versions' prefix ("v", "acme-v"): read state is kept
	// by it, so that another source's names start over (state.go).
	scheme string
}

// version is a version's name taken apart.
type version struct {
	prefix string
	nums   []int
	suffix string
}

var versionName = regexp.MustCompile(`^([A-Za-z][A-Za-z-]*)?(\d+(?:\.\d+)*)(?:-([0-9A-Za-z.-]+))?$`)

func parseVersion(s string) (version, bool) {
	m := versionName.FindStringSubmatch(s)
	if m == nil {
		return version{}, false
	}
	v := version{prefix: m[1], suffix: m[3]}
	for _, p := range strings.Split(m[2], ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return version{}, false
		}
		v.nums = append(v.nums, n)
	}
	return v, true
}

// compareVersions orders two versions of one prefix: by their numbers, a
// release after its pre-releases ("v0.8.0" after "v0.8.0-rc.1").
func compareVersions(a, b version) int {
	for i := range max(len(a.nums), len(b.nums)) {
		var x, y int
		if i < len(a.nums) {
			x = a.nums[i]
		}
		if i < len(b.nums) {
			y = b.nums[i]
		}
		if c := cmp.Compare(x, y); c != 0 {
			return c
		}
	}
	switch {
	case a.suffix == b.suffix:
		return 0
	case a.suffix == "":
		return 1
	case b.suffix == "":
		return -1
	}
	return strings.Compare(a.suffix, b.suffix)
}

// fileOf is the version and language of a notes file ("v0.7.68.ja.md").
func fileOf(name, plain string) (ver, lang string, ok bool) {
	base, ok := strings.CutSuffix(name, ".md")
	if !ok {
		return "", "", false
	}
	lang = plain
	for _, l := range []string{"en", "ja"} {
		if v, ok := strings.CutSuffix(base, "."+l); ok {
			base, lang = v, l
		}
	}
	if _, ok := parseVersion(base); !ok {
		return "", "", false
	}
	return base, lang, true
}

// adminHeadings start the part of a note for admins only.
var adminHeadings = []string{"For admins", "管理者向け"}

// AdminHeading is the heading of the part for admins in lang.
func AdminHeading(lang string) string {
	if lang == "ja" {
		return adminHeadings[1]
	}
	return adminHeadings[0]
}

// Split takes a note's Markdown apart into what is for everyone and what
// is for admins only (after a heading of adminHeadings), both trimmed.
func Split(md string) (all, admin string) {
	fence := false
	lines := strings.SplitAfter(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	for i, line := range lines {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
			fence = !fence
		}
		if h, ok := strings.CutPrefix(s, "## "); ok && !fence && slices.Contains(adminHeadings, strings.TrimSpace(h)) {
			return strings.TrimSpace(strings.Join(lines[:i], "")), strings.TrimSpace(strings.Join(lines[i+1:], ""))
		}
	}
	return strings.TrimSpace(md), ""
}

// ErrNoNotes: the source has no notes.
var ErrNoNotes = errors.New("no release notes")

// Load reads a source's notes. Their versions are named alike: those of
// another prefix than most of them have ("v", "acme-v") are left out, with
// an error saying so (the notes are still returned). A file that can't be
// read is an error.
func Load(src Source) (*Notes, error) {
	if src.FS == nil {
		return nil, ErrNoNotes
	}
	plain := src.Lang
	if plain == "" {
		plain = "en"
	}
	if plain != "en" && plain != "ja" {
		return nil, fmt.Errorf("release notes in %q: only en and ja", plain)
	}
	entries, err := fs.ReadDir(src.FS, ".")
	if err != nil {
		return nil, err
	}
	byVersion := map[string]*Note{}
	for _, e := range entries {
		ver, lang, ok := fileOf(e.Name(), plain)
		if e.IsDir() || !ok {
			continue
		}
		b, err := fs.ReadFile(src.FS, e.Name())
		if err != nil {
			return nil, err
		}
		n := byVersion[ver]
		if n == nil {
			n = &Note{Version: ver, Text: map[string]string{}, Admin: map[string]string{}}
			byVersion[ver] = n
		}
		all, admin := Split(string(b))
		n.Text[lang], n.Admin[lang] = all, admin
	}
	if len(byVersion) == 0 {
		return nil, ErrNoNotes
	}
	// One prefix: the one most versions have (a stray name stays out).
	count := map[string]int{}
	for v := range byVersion {
		p, _ := parseVersion(v)
		count[p.prefix]++
	}
	ns := &Notes{}
	best := 0
	for p, c := range count {
		if c > best || (c == best && p < ns.scheme) {
			ns.scheme, best = p, c
		}
	}
	var other []string
	for v, n := range byVersion {
		if ns.ofScheme(v) {
			ns.list = append(ns.list, *n)
		} else {
			other = append(other, v)
		}
	}
	slices.SortFunc(ns.list, func(a, b Note) int {
		va, _ := parseVersion(a.Version)
		vb, _ := parseVersion(b.Version)
		return compareVersions(vb, va)
	})
	if len(other) > 0 {
		slices.Sort(other)
		return ns, fmt.Errorf("release notes left out, not named like %s: %s", ns.list[0].Version, strings.Join(other, ", "))
	}
	return ns, nil
}

// List is the notes, newest first.
func (n *Notes) List() []Note {
	if n == nil {
		return nil
	}
	return n.list
}

// Newest is the newest version ("" with no notes).
func (n *Notes) Newest() string {
	if n == nil || len(n.list) == 0 {
		return ""
	}
	return n.list[0].Version
}

// Has says whether v is one of the versions.
func (n *Notes) Has(v string) bool {
	return slices.ContainsFunc(n.List(), func(x Note) bool { return x.Version == v })
}

// newer says whether version a comes after b ("": before every version).
// Both are of the notes' prefix.
func (n *Notes) newer(a, b string) bool {
	if b == "" {
		return true
	}
	va, ok1 := parseVersion(a)
	vb, ok2 := parseVersion(b)
	return ok1 && ok2 && compareVersions(va, vb) > 0
}

// ofScheme says whether v is named like the notes' versions.
func (n *Notes) ofScheme(v string) bool {
	p, ok := parseVersion(v)
	return ok && n != nil && p.prefix == n.scheme
}

// olderBy is the version k places below v in the list ("" if there is
// none: every version from v down counts).
func (n *Notes) olderBy(v string, k int) string {
	i := slices.IndexFunc(n.List(), func(x Note) bool { return !n.newer(x.Version, v) })
	if i < 0 || i+k >= len(n.list) {
		return ""
	}
	return n.list[i+k].Version
}

// PagesDir is the folder of Help the notes' page is in: releases/README.md
// (and README.ja.md), the notes of every version, newest first.
const PagesDir = "releases"

var pageText = map[string][2]string{
	"en": {"Release notes", "What changed in each version, newest first. When Collie has been updated, it shows the versions you haven't read yet the first time you open it."},
	"ja": {"リリースノート", "版ごとの変更です。新しい版から並べています。Collie が新しい版になると、まだ読んでいない版を、次に開いたときに知らせます。"},
}

// Pages is the notes as Help's page (in PagesDir), in each language a note
// is written in; a version not written in a page's language is in the
// other one there.
func (n *Notes) Pages() fs.FS {
	langs := map[string]bool{}
	for _, x := range n.List() {
		for l := range x.Text {
			langs[l] = true
		}
	}
	files := fstest.MapFS{}
	for l := range langs {
		var b bytes.Buffer
		fmt.Fprintf(&b, "# %s\n\n%s\n", pageText[l][0], pageText[l][1])
		for _, x := range n.list {
			text, admin, shown := x.In(l)
			fmt.Fprintf(&b, "\n## %s\n\n", x.Version)
			if text != "" {
				b.WriteString(text + "\n")
			}
			if admin != "" {
				if text != "" {
					b.WriteString("\n")
				}
				fmt.Fprintf(&b, "### %s\n\n%s\n", AdminHeading(shown), admin)
			}
		}
		name := "README.md"
		if l == "ja" {
			name = "README.ja.md"
		}
		files[name] = &fstest.MapFile{Data: b.Bytes(), Mode: 0o444}
	}
	return files
}

// PagePath is the page's path in Help ("releases/README").
var PagePath = path.Join(PagesDir, "README")
