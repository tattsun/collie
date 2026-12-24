package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// The docs' relative links and #anchors must lead somewhere, and so must the
// links to the docs that the code and the install scripts print.

var (
	mdFence      = regexp.MustCompile("(?ms)^\\s*```.*?^\\s*```[^\\n]*$")
	mdInlineCode = regexp.MustCompile("`[^`\\n]*`")
	mdHTMLTag    = regexp.MustCompile(`<[^>]+>`)
	mdHeading    = regexp.MustCompile(`(?m)^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdLink       = regexp.MustCompile(`\]\(([^)\s]+)\)|(?:src|srcset)="([^"]+)"`)
	mdHTMLAnchor = regexp.MustCompile(`<a\s+(?:id|name)="([^"]+)"`)
	// docs/setup.md#previews in code, scripts and UI text.
	codeDocLink = regexp.MustCompile(`docs/([a-z-]+(?:\.ja)?\.md)(#[^\s"'` + "`" + `)<>{}$]*[^\s"'` + "`" + `)<>{}$.,;:])?`)
	// “Update” in docs/setup.md, \"Roll back an update\" in docs/setup.md
	codeDocSection = regexp.MustCompile(`(?:“([^”\n]+)”|\\"([^"\\\n]+)\\") in docs/([a-z-]+(?:\.ja)?\.md)`)
	// docs/setup.ja.md の「アップデート」 (also with escaped slashes and dots)
	codeDocSectionJA = regexp.MustCompile(`docs\\?/([a-z-]+(?:\\?\.ja)?)\\?\.md の「([^」]+)」`)
)

// githubSlug is the anchor GitHub gives a heading: lower case, without
// punctuation and symbols (hyphens and underscores stay), spaces as hyphens.
func githubSlug(heading string) string {
	h := mdHTMLTag.ReplaceAllString(heading, "")
	h = strings.ToLower(h)
	var b strings.Builder
	for _, r := range h {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_':
			b.WriteRune(r)
		case unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func mdText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return mdFence.ReplaceAllString(string(b), "")
}

func mdAnchors(t *testing.T, path string) map[string]bool {
	t.Helper()
	text := mdText(t, path)
	out := map[string]bool{}
	seen := map[string]int{}
	for _, m := range mdHeading.FindAllStringSubmatch(text, -1) {
		s := githubSlug(m[2])
		if n := seen[s]; n > 0 {
			out[fmt.Sprintf("%s-%d", s, n)] = true
		} else {
			out[s] = true
		}
		seen[s]++
	}
	for _, m := range mdHTMLAnchor.FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
	}
	return out
}

// hasSection: a heading of the file is name, or starts with it ("Host-run
// projects" for "Host-run projects (optional)").
func hasSection(t *testing.T, path, name string) bool {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		return false
	}
	for _, m := range mdHeading.FindAllStringSubmatch(mdText(t, path), -1) {
		if strings.HasPrefix(strings.TrimSpace(m[2]), name) {
			return true
		}
	}
	return false
}

func docFiles(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("*.md")
	more, _ := filepath.Glob("docs/*.md")
	files = append(files, more...)
	if len(more) == 0 {
		t.Fatal("no docs/*.md")
	}
	manual, _ := filepath.Glob("docs/manual/*.md")
	if len(manual) == 0 {
		t.Fatal("no docs/manual/*.md")
	}
	return append(files, manual...)
}

func TestDocsGithubSlug(t *testing.T) {
	for in, want := range map[string]string{
		"1. Prepare the host (once, with sudo)": "1-prepare-the-host-once-with-sudo",
		"What is *not* protected":               "what-is-not-protected",
		"Previews of the agents' servers":       "previews-of-the-agents-servers",
		"Mac で動かす":                              "mac-で動かす",
		"3. 最初の管理者になる":                          "3-最初の管理者になる",
		"Cloudflare Tunnel と Access（任意）":        "cloudflare-tunnel-と-access任意",
		"`collie` ユーザー・コマンド":                    "collie-ユーザーコマンド",
	} {
		if got := githubSlug(in); got != want {
			t.Errorf("githubSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDocsLinks(t *testing.T) {
	anchors := map[string]map[string]bool{}
	anchorsOf := func(path string) map[string]bool {
		if anchors[path] == nil {
			anchors[path] = mdAnchors(t, path)
		}
		return anchors[path]
	}
	for _, f := range docFiles(t) {
		text := mdInlineCode.ReplaceAllString(mdText(t, f), "")
		for _, m := range mdLink.FindAllStringSubmatch(text, -1) {
			link := m[1] + m[2]
			if regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`).MatchString(link) {
				continue
			}
			file, frag, _ := strings.Cut(link, "#")
			target := f
			if file != "" {
				target = filepath.Join(filepath.Dir(f), file)
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s: %s: no such file", f, link)
				continue
			}
			if frag != "" && strings.HasSuffix(target, ".md") && !anchorsOf(target)[frag] {
				t.Errorf("%s: %s: no such heading in %s", f, link, target)
			}
		}
	}
}

// Every chapter of the manual is in its contents (Help and the docs site
// take the chapters' order from there), in the same language.
func TestManualContents(t *testing.T) {
	for _, index := range []string{"docs/manual/README.md", "docs/manual/README.ja.md"} {
		ja := strings.HasSuffix(index, ".ja.md")
		linked := map[string]bool{}
		for _, m := range mdLink.FindAllStringSubmatch(mdText(t, index), -1) {
			file, _, _ := strings.Cut(m[1], "#")
			linked[file] = true
		}
		pages, _ := filepath.Glob("docs/manual/*.md")
		for _, p := range pages {
			name := filepath.Base(p)
			if name == filepath.Base(index) || strings.HasSuffix(name, ".ja.md") != ja {
				continue
			}
			if !linked[name] {
				t.Errorf("%s doesn't list %s", index, name)
			}
		}
	}
}

// Every docs/<topic>.md has its docs/<topic>.ja.md, and the other way round.
func TestDocsBothLanguages(t *testing.T) {
	for _, f := range append(docFiles(t), "README.md") {
		if strings.Count(f, "/") == 0 && f != "README.md" && f != "README.ja.md" {
			continue // CONTRIBUTING.md and SECURITY.md carry both languages
		}
		other := strings.TrimSuffix(f, ".md") + ".ja.md"
		if ja, ok := strings.CutSuffix(f, ".ja.md"); ok {
			other = ja + ".md"
		}
		if _, err := os.Stat(other); err != nil {
			t.Errorf("%s has no %s", f, other)
		}
	}
}

// The code, the install scripts and the UI point people at sections of the
// docs; renaming a heading must not leave them pointing nowhere.
func TestDocsLinksFromCode(t *testing.T) {
	type ref struct{ from, file, frag, heading string }
	var refs []ref
	// (built at run time, so the patterns above don't find them)
	refs = append(refs,
		ref{from: "web/src/components/Alerts.tsx", file: "security.md", frag: "firewall-check"},
		ref{from: "web/src/components/Alerts.tsx", file: "security.ja.md", frag: "ファイアウォールの確認"},
	)
	walk := func(dir string, exts ...string) {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if name := d.Name(); name == "node_modules" || name == "dist" || name == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			ok := false
			for _, e := range exts {
				ok = ok || strings.HasSuffix(path, e)
			}
			if !ok || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			s := string(b)
			for _, m := range codeDocLink.FindAllStringSubmatch(s, -1) {
				refs = append(refs, ref{from: path, file: m[1], frag: strings.TrimPrefix(m[2], "#")})
			}
			for _, m := range codeDocSection.FindAllStringSubmatch(s, -1) {
				refs = append(refs, ref{from: path, file: m[3], heading: m[1] + m[2]})
			}
			for _, m := range codeDocSectionJA.FindAllStringSubmatch(s, -1) {
				refs = append(refs, ref{from: path, file: strings.ReplaceAll(m[1], `\`, "") + ".md", heading: m[2]})
			}
			return nil
		})
	}
	walk(".", ".go")
	walk("deploy", ".sh")
	walk("web/src", ".ts", ".tsx")
	if len(refs) < 10 {
		t.Fatalf("found only %d links to the docs in the code", len(refs))
	}
	for _, r := range refs {
		path := filepath.Join("docs", r.file)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: docs/%s: no such file", r.from, r.file)
			continue
		}
		if r.frag != "" && !mdAnchors(t, path)[r.frag] {
			t.Errorf("%s: docs/%s#%s: no such heading", r.from, r.file, r.frag)
		}
		if r.heading != "" {
			// A Japanese section name may come with the English file's name.
			ja := strings.TrimSuffix(path, ".ja.md")
			ja = strings.TrimSuffix(ja, ".md") + ".ja.md"
			if !hasSection(t, path, r.heading) && !hasSection(t, ja, r.heading) {
				t.Errorf("%s: no section %q in docs/%s", r.from, r.heading, r.file)
			}
		}
	}
}
