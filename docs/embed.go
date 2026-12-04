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

// FS is the docs folder.
func FS() fs.FS { return files }
