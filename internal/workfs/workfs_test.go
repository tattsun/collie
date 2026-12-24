package workfs

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

// setup makes a work folder with an agent's tricks in it, next to a
// secret outside it, and opens it as a root.
func setup(t *testing.T) (*os.Root, string, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "work")
	secret := filepath.Join(base, "secret.txt")
	must(t, os.WriteFile(secret, []byte("server secret"), 0o600))
	must(t, os.MkdirAll(filepath.Join(dir, "src", "lib"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core]"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("# hi\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "src", "lib", "run.sh"), []byte("#!/bin/sh\n"), 0o755))
	must(t, os.Symlink("src/main.go", filepath.Join(dir, "main-link")))
	must(t, os.Symlink("src", filepath.Join(dir, "src-link")))
	must(t, os.Symlink(secret, filepath.Join(dir, "abs-out")))
	must(t, os.Symlink("../secret.txt", filepath.Join(dir, "rel-out")))
	must(t, os.Symlink("..", filepath.Join(dir, "up")))
	must(t, syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o644))
	root, err := os.OpenRoot(dir)
	must(t, err)
	t.Cleanup(func() { root.Close() })
	return root, dir, secret
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{"": ".", "/": ".", ".": ".", "src": "src", "/src/lib/": "src/lib", "a/../b": "b", "a//b/./c": "a/b/c"} {
		if got, err := Clean(in); err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"..", "../x", "a/../../x", "x\x00y"} {
		if got, err := Clean(in); err == nil {
			t.Errorf("Clean(%q) = %q, want an error", in, got)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{".env", "report (final).xlsx", "依頼書.docx", "a b", strings.Repeat("x", 255)} {
		if !ValidName(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "a/b", "a\nb", "a\x00b", "\x1b[31m", strings.Repeat("x", 256), "\xff"} {
		if ValidName(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestListShowsLinksOnlyInside(t *testing.T) {
	root, _, _ := setup(t)
	l, err := List(context.Background(), root, ".")
	must(t, err)
	got := map[string]Entry{}
	var order []string
	for _, e := range l.Entries {
		got[e.Name] = e
		order = append(order, e.Name)
	}
	want := map[string]struct {
		kind string
		link bool
	}{
		".git": {"dir", false}, "src": {"dir", false}, "src-link": {"dir", true}, "README.md": {"file", false},
		"main-link": {"file", true}, "abs-out": {"other", true}, "rel-out": {"other", true}, "up": {"other", true},
		"fifo": {"other", false},
	}
	if len(got) != len(want) {
		t.Errorf("entries %v", order)
	}
	for name, w := range want {
		if e := got[name]; e.Kind != w.kind || e.Link != w.link {
			t.Errorf("%s: %+v, want kind %s link %v", name, e, w.kind, w.link)
		}
	}
	if got["README.md"].Size != 5 || got["main-link"].Size != int64(len("package main\n")) || got["abs-out"].Size != 0 {
		t.Errorf("sizes: %+v %+v %+v", got["README.md"], got["main-link"], got["abs-out"])
	}
	// Folders first, then by name whatever the case.
	if strings.Join(order[:3], ",") != ".git,src,src-link" || !sort.SliceIsSorted(order[3:], func(i, j int) bool {
		return strings.ToLower(order[3+i]) < strings.ToLower(order[3+j])
	}) {
		t.Errorf("order %v", order)
	}
	if l.Path != "" {
		t.Errorf("root path %q", l.Path)
	}
	if l, err := List(context.Background(), root, ".git"); err != nil || l.Path != ".git" || len(l.Entries) != 2 {
		t.Errorf(".git: %+v %v", l, err)
	}
	if l, err := List(context.Background(), root, "src-link"); err != nil || l.Path != "src-link" || len(l.Entries) != 2 {
		t.Errorf("through a link inside: %+v %v", l, err)
	}
	for _, p := range []string{"up", "abs-out", "rel-out"} {
		if _, err := List(context.Background(), root, p); err == nil {
			t.Errorf("listed %s, which leads out", p)
		}
	}
	if _, err := List(context.Background(), root, "README.md"); !errors.Is(err, ErrNotDir) {
		t.Errorf("a file listed: %v", err)
	}
	done := make(chan error, 1)
	go func() { _, err := List(context.Background(), root, "fifo"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO listed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("listing a FIFO hangs")
	}
}

// Past its time budget, a listing stops finding where links lead.
func TestListLinkBudget(t *testing.T) {
	root, _, _ := setup(t)
	defer func(d time.Duration) { linkBudget = d }(linkBudget)
	linkBudget = 0
	l, err := List(context.Background(), root, ".")
	must(t, err)
	for _, e := range l.Entries {
		if e.Link && e.Kind != "other" {
			t.Errorf("%s resolved: %+v", e.Name, e)
		}
	}
}

func TestListCapsEntries(t *testing.T) {
	root, dir, _ := setup(t)
	defer func(n int) { MaxEntries = n }(MaxEntries)
	MaxEntries = 3
	_ = dir
	l, err := List(context.Background(), root, ".")
	must(t, err)
	if len(l.Entries) != 3 || !l.Truncated {
		t.Errorf("%d entries, truncated %v", len(l.Entries), l.Truncated)
	}
}

// A huge folder is read only in part.
func TestReadDirStopsAtMax(t *testing.T) {
	dir := t.TempDir()
	for i := range 2500 {
		must(t, os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0o644))
	}
	for max, want := range map[int]bool{2000: true, 2500: false, 3000: false} {
		f, err := os.Open(dir)
		must(t, err)
		ents, more, err := readDir(f, max)
		f.Close()
		if err != nil || more != want || len(ents) != min(max, 2500) {
			t.Errorf("max %d: %d entries, more %v, %v", max, len(ents), more, err)
		}
	}
}

func TestOpenReadsOnlyRegularFilesInside(t *testing.T) {
	root, _, _ := setup(t)
	for _, p := range []string{"README.md", "main-link", "src-link/main.go"} {
		f, fi, err := Open(root, p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if fi.Size() == 0 {
			t.Errorf("%s: empty", p)
		}
		f.Close()
	}
	for p, want := range map[string]error{"src": ErrIsDir, "fifo": ErrNotFile} {
		done := make(chan error, 1)
		go func() {
			f, _, err := Open(root, p)
			if f != nil {
				f.Close()
			}
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", p, err, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("opening %s hangs", p)
		}
	}
	for _, p := range []string{"abs-out", "rel-out", "up/secret.txt", "../secret.txt"} {
		if f, _, err := Open(root, p); err == nil {
			b, _ := io.ReadAll(f)
			f.Close()
			t.Errorf("%s read: %q", p, b)
		}
	}
}

func TestWrite(t *testing.T) {
	root, dir, secret := setup(t)
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(dir, p))
		return string(b)
	}
	e, err := Write(root, "data/in/new.csv", strings.NewReader("a,b\n"), false)
	if err != nil || e.Name != "new.csv" || e.Kind != "file" || e.Size != 4 || read("data/in/new.csv") != "a,b\n" {
		t.Fatalf("new file in new folders: %+v %v", e, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "data/in/new.csv")); fi.Mode().Perm()&0o600 != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if _, err := Write(root, "README.md", strings.NewReader("over"), false); !errors.Is(err, ErrExists) || read("README.md") != "# hi\n" {
		t.Errorf("replaced without asking: %v %q", err, read("README.md"))
	}
	if _, err := Write(root, "README.md", strings.NewReader("over"), true); err != nil || read("README.md") != "over" {
		t.Errorf("replace: %v %q", err, read("README.md"))
	}
	for _, p := range []string{"src", "src-link"} {
		if _, err := Write(root, p, strings.NewReader("x"), true); !errors.Is(err, ErrIsDir) {
			t.Errorf("over the folder %s: %v", p, err)
		}
	}
	// A link in the file's place is replaced, never written through.
	if _, err := Write(root, "abs-out", strings.NewReader("pwned"), false); !errors.Is(err, ErrExists) {
		t.Errorf("onto a link without replace: %v", err)
	}
	if _, err := Write(root, "abs-out", strings.NewReader("pwned"), true); err != nil {
		t.Errorf("replace a link: %v", err)
	}
	if b, _ := os.ReadFile(secret); string(b) != "server secret" {
		t.Fatalf("wrote through a link: %q", b)
	}
	if fi, _ := os.Lstat(filepath.Join(dir, "abs-out")); !fi.Mode().IsRegular() || read("abs-out") != "pwned" {
		t.Errorf("the link is still there: %v", fi.Mode())
	}
	// Folders on the way must stay inside.
	for _, p := range []string{"up/x.txt", "rel-out/x.txt", "README.md/x.txt"} {
		if _, err := Write(root, p, strings.NewReader("x"), true); err == nil {
			t.Errorf("wrote %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "x.txt")); err == nil {
		t.Error("wrote outside the folder")
	}
	for _, p := range []string{".", "a/\x01b", "x\x7f"} {
		if _, err := Write(root, p, strings.NewReader("x"), true); !errors.Is(err, ErrBadName) {
			t.Errorf("%q: %v", p, err)
		}
	}
	defer func(n int64) { MaxUpload = n }(MaxUpload)
	MaxUpload = 10
	if _, err := Write(root, "big.bin", bytes.NewReader(make([]byte, 11)), false); !errors.Is(err, ErrTooBig) {
		t.Errorf("too big: %v", err)
	}
	if _, err := Write(root, "fits.bin", bytes.NewReader(make([]byte, 10)), false); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	// A failed upload leaves nothing behind.
	if _, err := Write(root, "cut.bin", io.MultiReader(strings.NewReader("part"), errReader{}), false); err == nil {
		t.Error("a cut upload succeeded")
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".collie-upload-") || e.Name() == "big.bin" || e.Name() == "cut.bin" {
			t.Errorf("left %s", e.Name())
		}
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestMkdir(t *testing.T) {
	root, dir, _ := setup(t)
	must(t, Mkdir(root, "src/new"))
	if fi, err := os.Stat(filepath.Join(dir, "src/new")); err != nil || !fi.IsDir() {
		t.Errorf("not made: %v", err)
	}
	if err := Mkdir(root, "src/new"); !errors.Is(err, ErrIsDir) {
		t.Errorf("again: %v", err)
	}
	if err := Mkdir(root, "README.md"); !errors.Is(err, ErrExists) {
		t.Errorf("over a file: %v", err)
	}
	if err := Mkdir(root, "no/such/parent"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("without its parent: %v", err)
	}
	if err := Mkdir(root, "up/escaped"); err == nil {
		t.Error("made a folder outside")
	}
	if err := Mkdir(root, "."); !errors.Is(err, ErrBadName) {
		t.Errorf("the root: %v", err)
	}
}

func TestEdit(t *testing.T) {
	root, dir, secret := setup(t)
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(dir, p))
		return string(b)
	}
	fi, err := root.Lstat("src/lib/run.sh")
	must(t, err)
	v := Version(fi)
	e, err := Edit(root, "src/lib/run.sh", strings.NewReader("#!/bin/sh\necho hi\n"), v)
	if err != nil || e.Size != 18 || read("src/lib/run.sh") != "#!/bin/sh\necho hi\n" {
		t.Fatalf("edit: %+v %v", e, err)
	}
	// A script stays one.
	if fi, _ := os.Stat(filepath.Join(dir, "src/lib/run.sh")); fi.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", fi.Mode())
	}
	// Written since it was read: refused, unless asked to anyway.
	if _, err := Edit(root, "src/lib/run.sh", strings.NewReader("stale"), v); !errors.Is(err, ErrChanged) || read("src/lib/run.sh") != "#!/bin/sh\necho hi\n" {
		t.Errorf("over a newer file: %v %q", err, read("src/lib/run.sh"))
	}
	if _, err := Edit(root, "src/lib/run.sh", strings.NewReader("mine"), ""); err != nil || read("src/lib/run.sh") != "mine" {
		t.Errorf("overwrite: %v", err)
	}
	// Gone since: refused with a version, made again without.
	must(t, os.Remove(filepath.Join(dir, "README.md")))
	if _, err := Edit(root, "README.md", strings.NewReader("x"), v); !errors.Is(err, ErrChanged) {
		t.Errorf("a deleted file: %v", err)
	}
	if _, err := Edit(root, "README.md", strings.NewReader("back"), ""); err != nil || read("README.md") != "back" {
		t.Errorf("made again: %v", err)
	}
	// Never a link (inside or out), a folder or a FIFO, and never through one.
	for p, want := range map[string]error{"main-link": ErrLink, "abs-out": ErrLink, "src": ErrIsDir, "fifo": ErrNotFile, ".": ErrBadName} {
		if _, err := Edit(root, p, strings.NewReader("pwned"), ""); !errors.Is(err, want) {
			t.Errorf("edit %s: %v, want %v", p, err, want)
		}
	}
	if _, err := Edit(root, "up/secret.txt", strings.NewReader("pwned"), ""); err == nil {
		t.Error("edited outside the folder")
	}
	if b, _ := os.ReadFile(secret); string(b) != "server secret" {
		t.Fatalf("wrote through a link: %q", b)
	}
	if read("src/main.go") != "package main\n" {
		t.Error("wrote through main-link")
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "src/lib"))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".collie-upload-") {
			t.Errorf("left %s", e.Name())
		}
	}
}

func TestRemove(t *testing.T) {
	root, dir, secret := setup(t)
	gone := func(p string) bool {
		_, err := os.Lstat(filepath.Join(dir, p))
		return errors.Is(err, fs.ErrNotExist)
	}
	must(t, Remove(root, "README.md"))
	must(t, Remove(root, "src/lib"))
	if !gone("README.md") || !gone("src/lib") || gone("src/main.go") {
		t.Error("removed the wrong things")
	}
	// A link goes, not what it leads to.
	must(t, Remove(root, "abs-out"))
	must(t, Remove(root, "src-link"))
	must(t, Remove(root, "up"))
	if !gone("abs-out") || !gone("src-link") || gone("src/main.go") || gone("../secret.txt") {
		t.Error("followed a link")
	}
	if b, _ := os.ReadFile(secret); string(b) != "server secret" {
		t.Fatal("the secret changed")
	}
	if err := Remove(root, "rel-out/x"); err == nil {
		t.Error("removed through a link out")
	}
	for p, want := range map[string]error{".": ErrBadPath, ".git": ErrGit, "nope": fs.ErrNotExist} {
		if err := Remove(root, p); !errors.Is(err, want) {
			t.Errorf("remove %s: %v, want %v", p, err, want)
		}
	}
	if gone(".git/config") || gone("../work") {
		t.Error("removed .git or the folder")
	}
}

func TestRename(t *testing.T) {
	root, dir, secret := setup(t)
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(dir, p))
		return string(b)
	}
	must(t, Rename(root, "README.md", "docs.md"))
	must(t, Rename(root, "src/lib", "lib"))
	if read("docs.md") != "# hi\n" || read("lib/run.sh") != "#!/bin/sh\n" {
		t.Error("not renamed")
	}
	// Nothing is replaced.
	must(t, os.WriteFile(filepath.Join(dir, "other.md"), []byte("other"), 0o644))
	if err := Rename(root, "docs.md", "other.md"); !errors.Is(err, ErrExists) || read("other.md") != "other" {
		t.Errorf("over a file: %v", err)
	}
	if err := Rename(root, "docs.md", "src"); !errors.Is(err, ErrIsDir) {
		t.Errorf("over a folder: %v", err)
	}
	// A link is renamed itself.
	must(t, Rename(root, "abs-out", "moved-link"))
	if l, err := os.Readlink(filepath.Join(dir, "moved-link")); err != nil || l != secret {
		t.Errorf("the link: %q %v", l, err)
	}
	if b, _ := os.ReadFile(secret); string(b) != "server secret" {
		t.Fatal("the secret changed")
	}
	for _, c := range []struct {
		from, to string
		want     error
	}{
		{".", "x", ErrBadPath},
		{"lib", ".", ErrBadPath},
		{".git", "git", ErrGit},
		{"docs.md", ".git", ErrGit},
		{"src", "src/inner", ErrInto},
		{"docs.md", "bad\x01name", ErrBadName},
		{"nope", "x", fs.ErrNotExist},
		{"docs.md", "no/such/folder.md", fs.ErrNotExist},
		{"docs.md", "other.md/x", ErrNotDir},
	} {
		if err := Rename(root, c.from, c.to); !errors.Is(err, c.want) {
			t.Errorf("rename %s to %s: %v, want %v", c.from, c.to, err, c.want)
		}
	}
	// Into itself through a link to it.
	if err := Rename(root, "src", "src-link/inner"); err == nil {
		t.Error("moved a folder into itself")
	}
	for _, to := range []string{"up/escaped.md", "rel-out/x.md"} {
		if err := Rename(root, "docs.md", to); err == nil {
			t.Errorf("moved outside the folder to %s", to)
		}
	}
	if read("docs.md") != "# hi\n" {
		t.Error("docs.md moved")
	}
	must(t, Rename(root, "docs.md", "docs.md"))
}

func TestZip(t *testing.T) {
	root, dir, _ := setup(t)
	must(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "src", ".git"), []byte("gitdir: /elsewhere"), 0o644))
	z, err := NewZip(context.Background(), root, ".")
	must(t, err)
	var buf bytes.Buffer
	must(t, z.Write(context.Background(), &buf, "app"))
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	must(t, err)
	got := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		must(t, err)
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[f.Name] = string(b)
		if f.Name == "app/src/lib/run.sh" && f.Mode().Perm()&0o100 == 0 {
			t.Errorf("run.sh lost its executable bit: %v", f.Mode())
		}
	}
	want := map[string]string{
		"app/README.md": "# hi\n", "app/src/": "", "app/src/main.go": "package main\n", "app/src/lib/": "",
		"app/src/lib/run.sh": "#!/bin/sh\n", "app/empty/": "",
	}
	if len(got) != len(want) {
		t.Errorf("zip holds %v", keys(got))
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: %q (there: %v)", k, g, ok)
		}
	}
	if z.Files() != 3 {
		t.Errorf("%d files", z.Files())
	}

	// A subfolder, reached through a link inside.
	z, err = NewZip(context.Background(), root, "src-link")
	must(t, err)
	buf.Reset()
	must(t, z.Write(context.Background(), &buf, "src-link"))
	zr, _ = zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if len(zr.File) != 3 || zr.File[0].Name != "src-link/lib/" {
		t.Errorf("subfolder: %v", zr.File)
	}
	for _, p := range []string{"up", "README.md", "fifo"} {
		if _, err := NewZip(context.Background(), root, p); err == nil {
			t.Errorf("zipped %s", p)
		}
	}

	defer func(n int) { MaxZipFiles = n }(MaxZipFiles)
	MaxZipFiles = 2
	if _, err := NewZip(context.Background(), root, "."); !errors.Is(err, ErrZipLarge) {
		t.Errorf("over the file limit: %v", err)
	}
	MaxZipFiles = 100
	defer func(n int64) { MaxZipBytes = n }(MaxZipBytes)
	MaxZipBytes = 10
	if _, err := NewZip(context.Background(), root, "."); !errors.Is(err, ErrZipLarge) {
		t.Errorf("over the size limit: %v", err)
	}
}

// What changes between NewZip and Write: a file swapped for a link, or a
// folder for a link out of the root, is left out, never followed; one
// that grew is written as large as it was when opened.
func TestZipDoesNotFollowSwappedLinks(t *testing.T) {
	root, dir, secret := setup(t)
	z, err := NewZip(context.Background(), root, "src")
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main\n// grown\n"), 0o644))
	must(t, os.Remove(filepath.Join(dir, "src", "lib", "run.sh")))
	must(t, os.Symlink("../../README.md", filepath.Join(dir, "src", "lib", "run.sh")))
	must(t, os.RemoveAll(filepath.Join(dir, "src", "lib")))
	must(t, os.Symlink(filepath.Dir(secret), filepath.Join(dir, "src", "lib")))
	var buf bytes.Buffer
	must(t, z.Write(context.Background(), &buf, "src"))
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	must(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "src/main.go" && string(b) != "package main\n// grown\n" {
			t.Errorf("main.go: %q", b)
		}
	}
	if strings.Join(names, ",") != "src/main.go" {
		t.Errorf("zip holds %v", names)
	}
}

func TestZipLimitsDepthAndNames(t *testing.T) {
	base := t.TempDir()
	deep := filepath.Join(base, "a", "a", "a", "a")
	must(t, os.MkdirAll(deep, 0o755))
	must(t, os.WriteFile(filepath.Join(deep, "f"), []byte("x"), 0o644))
	must(t, os.WriteFile(filepath.Join(base, `..\..\evil.bat`), []byte("x"), 0o644))
	root, err := os.OpenRoot(base)
	must(t, err)
	defer root.Close()
	defer func(n int) { MaxZipDepth = n }(MaxZipDepth)
	MaxZipDepth = 4
	if _, err := NewZip(context.Background(), root, "."); !errors.Is(err, ErrZipDeep) {
		t.Errorf("5 deep: %v", err)
	}
	if _, err := NewZip(context.Background(), root, "a"); err != nil {
		t.Errorf("4 deep: %v", err)
	}
	MaxZipDepth = 5
	z, err := NewZip(context.Background(), root, ".")
	must(t, err)
	var buf bytes.Buffer
	must(t, z.Write(context.Background(), &buf, "top"))
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	must(t, err)
	for _, f := range zr.File {
		if strings.Contains(f.Name, `\`) || !filepath.IsLocal(f.Name) {
			t.Errorf("name %q", f.Name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewZip(ctx, root, "."); !errors.Is(err, context.Canceled) {
		t.Errorf("after the request ended: %v", err)
	}
}

// RootOf opens the folder a file descriptor holds, even after its name
// is given to something else.
func TestRootOf(t *testing.T) {
	base := t.TempDir()
	must(t, os.Mkdir(filepath.Join(base, "wt"), 0o755))
	must(t, os.WriteFile(filepath.Join(base, "wt", "mine"), []byte("mine"), 0o644))
	f, err := os.Open(filepath.Join(base, "wt"))
	must(t, err)
	defer f.Close()
	must(t, os.Rename(filepath.Join(base, "wt"), filepath.Join(base, "moved")))
	must(t, syscall.Mkfifo(filepath.Join(base, "wt"), 0o644))
	r, err := RootOf(f)
	must(t, err)
	defer r.Close()
	if b, err := r.ReadFile("mine"); err != nil || string(b) != "mine" {
		t.Errorf("%q %v", b, err)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// NewZipOneName leaves out the files that have another name too.
func TestZipOneName(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"plain.txt": "plain", "elsewhere": "a sign-in"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "elsewhere"), filepath.Join(dir, "sub", "linked.txt")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	names := func(oneName bool) []string {
		mk := NewZip
		if oneName {
			mk = NewZipOneName
		}
		z, err := mk(context.Background(), root, "sub")
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := z.Write(context.Background(), &buf, "x"); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range zr.File {
			out = append(out, f.Name)
		}
		return out
	}
	if got := names(false); len(got) != 1 || got[0] != "x/linked.txt" {
		t.Errorf("NewZip: %v", got)
	}
	if got := names(true); len(got) != 0 {
		t.Errorf("NewZipOneName: %v", got)
	}
}
