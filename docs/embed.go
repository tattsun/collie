// Package docs embeds Collie's documentation, the user manual (manual/)
// and the topic docs, so that Collie can show it under Help and hand it
// to the Home agent. The README images (images/) stay out of the binary.
package docs

import (
	"embed"
	"io/fs"
)

//go:embed *.md manual
var files embed.FS

// The release notes of the versions released so far (releases/next/, the
// notes of the version to come, stays out: see docs/releasing.md).
//
//go:embed releases/*.md
var releases embed.FS

// FS is the docs folder.
func FS() fs.FS { return files }

// Releases is the release notes' folder: a file for each version and
// language, v0.7.68.md and v0.7.68.ja.md (see relnotes.Source).
func Releases() fs.FS {
	sub, err := fs.Sub(releases, "releases")
	if err != nil {
		panic(err)
	}
	return sub
}
