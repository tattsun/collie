package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tattsun/collie/internal/help"
)

func helpTestLibrary(extra help.Pages) *help.Library {
	return help.New(fstest.MapFS{
		"setup.md":                   {Data: []byte("# Setup\n")},
		"manual/README.md":           {Data: []byte("# Collie user manual\n")},
		"manual/README.ja.md":        {Data: []byte("# Collie ユーザーマニュアル\n")},
		"manual/images/changes.webp": {Data: []byte("RIFF")},
	}, extra)
}

// Home gets Collie's docs as a skill in its workspace: written when they
// changed, never through what the Home container left there.
func TestHomeHelpSkill(t *testing.T) {
	ws := t.TempDir()
	m := &Manager{}
	m.writeHomeHelp(ws) // no docs: nothing
	if _, err := os.Stat(filepath.Join(ws, homeHelpDir)); err == nil {
		t.Fatal("a skill without docs")
	}

	m.SetHelp(helpTestLibrary(help.Pages{Dir: "more", FS: fstest.MapFS{"README.ja.md": {Data: []byte("# 追加\n")}}}))
	m.writeHomeHelp(ws)
	dir := filepath.Join(ws, homeHelpDir)
	skill, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: collie-help", "docs/manual/README.md", "`docs/more/`", "#/help/manual/"} {
		if !strings.Contains(string(skill), want) {
			t.Errorf("SKILL.md lacks %q:\n%s", want, skill)
		}
	}
	for n, want := range map[string]string{"docs/setup.md": "# Setup\n", "docs/manual/README.ja.md": "# Collie ユーザーマニュアル\n", "docs/more/README.ja.md": "# 追加\n"} {
		if b, _ := os.ReadFile(filepath.Join(dir, n)); string(b) != want {
			t.Errorf("%s holds %q", n, b)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "docs/manual/images/changes.webp")); err == nil {
		t.Error("images were copied")
	}
	if !strings.Contains(homeInstructions, homeHelpDir) {
		t.Error("Home's instructions don't point to the skill")
	}

	// Unchanged docs: left alone (a file added there stays).
	stray := filepath.Join(dir, "docs/stray.md")
	if err := os.WriteFile(stray, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.writeHomeHelp(ws)
	if _, err := os.Stat(stray); err != nil {
		t.Error("rewritten although nothing changed")
	}

	// Changed docs: the folder is made again, whatever was put in its place.
	outside := t.TempDir()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	m.SetHelp(helpTestLibrary(help.Pages{}))
	m.writeHomeHelp(ws)
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("written through the link: %v", entries)
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("the skill's folder: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "SKILL.md")); strings.Contains(string(b), "docs/more") || strings.Contains(string(b), "release notes") {
		t.Error("SKILL.md still names the build's pages, or names release notes there are none of")
	}

	// The release notes, as Collie adds them: named, so that Home finds
	// them when asked what's new.
	m.SetHelp(help.New(fstest.MapFS{"manual/README.md": {Data: []byte("# Collie user manual\n")}}, help.Pages{},
		help.Pages{Dir: "releases", FS: fstest.MapFS{"README.md": {Data: []byte("# Release notes\n\n## v1.0.0\n\n- one\n")}}}))
	m.writeHomeHelp(ws)
	if b, _ := os.ReadFile(filepath.Join(dir, "SKILL.md")); !strings.Contains(string(b), "`docs/releases/README.md`: the release notes") {
		t.Errorf("SKILL.md doesn't name the release notes:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "docs/releases/README.md")); !strings.Contains(string(b), "## v1.0.0") {
		t.Errorf("docs/releases/README.md holds %q", b)
	}
}
