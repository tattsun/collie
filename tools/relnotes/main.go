// Command relnotes collects the release notes of the version to come
// (docs/releases/next/<change>.md and <change>.ja.md, one pair for each
// change) into that version's notes, docs/releases/<tag>.md and
// <tag>.ja.md, and removes them from next/. Run it before tagging, then
// read and edit what it wrote (docs/releasing.md):
//
//	go run ./tools/relnotes v0.7.68      (mise run release-notes v0.7.68)
//
// Notes already in <tag>.md stay first, so it can run again for changes
// that came after. The changes' items go in the order of their files'
// names, the parts for admins together at the end.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/relnotes"
)

var tagName = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

func main() {
	dir := flag.String("dir", "docs/releases", "the release notes' folder")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/relnotes [-dir docs/releases] <tag>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	written, err := collect(*dir, flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "relnotes:", err)
		os.Exit(1)
	}
	for _, f := range written {
		fmt.Println("wrote", f)
	}
	fmt.Println("Read them through, make them read as one version's notes, and commit them before tagging.")
}

// collect writes the tag's notes from dir/next and removes what it took
// from there; it returns the files it wrote.
func collect(dir, tag string) ([]string, error) {
	if !tagName.MatchString(tag) {
		return nil, fmt.Errorf("%q is not a version tag (v0.7.68)", tag)
	}
	next := filepath.Join(dir, "next")
	entries, err := os.ReadDir(next)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var changes []string // without .md / .ja.md
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".md") {
			return nil, fmt.Errorf("%s: only <change>.md and <change>.ja.md belong there", filepath.Join(next, name))
		}
		base := strings.TrimSuffix(strings.TrimSuffix(name, ".md"), ".ja")
		if !slices.Contains(changes, base) {
			changes = append(changes, base)
		}
	}
	if len(changes) == 0 {
		return nil, fmt.Errorf("no notes in %s", next)
	}
	slices.Sort(changes)
	// Everything is read before anything is written.
	outs := map[string]string{}
	var written, taken []string
	for _, lang := range []string{"en", "ja"} {
		ext := ".md"
		if lang == "ja" {
			ext = ".ja.md"
		}
		out := filepath.Join(dir, tag+ext)
		var all, admin []string
		if b, err := os.ReadFile(out); err == nil {
			a, ad := relnotes.Split(string(b))
			all, admin = appendPart(all, a), appendPart(admin, ad)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, c := range changes {
			f := filepath.Join(next, c+ext)
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, fmt.Errorf("%s: %w (every change has notes in English and Japanese)", c, err)
			}
			a, ad := relnotes.Split(string(b))
			all, admin = appendPart(all, a), appendPart(admin, ad)
			taken = append(taken, f)
		}
		text := strings.Join(all, "\n")
		if len(admin) > 0 {
			if text != "" {
				text += "\n\n"
			}
			text += "## " + relnotes.AdminHeading(lang) + "\n\n" + strings.Join(admin, "\n")
		}
		outs[out] = text + "\n"
		written = append(written, out)
	}
	for _, out := range written {
		if err := os.WriteFile(out, []byte(outs[out]), 0o644); err != nil {
			return nil, err
		}
	}
	for _, f := range taken {
		if err := os.Remove(f); err != nil {
			return written, err
		}
	}
	return written, nil
}

func appendPart(parts []string, s string) []string {
	if s = strings.TrimSpace(s); s != "" {
		parts = append(parts, s)
	}
	return parts
}
