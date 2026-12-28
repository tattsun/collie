//go:build !linux

package mountcheck

import (
	"errors"
	"os"
)

var (
	// ErrLink: a mount's source is a link, or is reached through one.
	ErrLink = errors.New("a link, which Collie doesn't mount")

	errLinux = errors.New("containers need Linux")
)

// Open: there are no containers to mount anything in.
func Open(src, under string) (*os.File, ID, error) { return nil, ID{}, errLinux }

func check(Mount) error { return errLinux }
