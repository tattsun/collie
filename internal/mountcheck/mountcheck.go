// Package mountcheck makes sure a throwaway container has the folders and
// files that Collie looked at. Collie opens each mount's source without
// following links and notes which one it is (Open). Podman mounts it by its
// path, so Collie's own binary, mounted in the container, runs first there:
// it compares what is at each destination with what was noted, and only
// then becomes the container's command (Main). It needs nothing of the
// image's.
package mountcheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// Command is Collie's subcommand that runs in the container:
//
//	collie mount-check <mounts, JSON> -- <command> [argument…]
const Command = "mount-check"

// Failed starts what Main says when the command didn't run; the exit code
// is then ExitFailed, which is also Podman's own for that.
const (
	Failed     = "collie mount-check: "
	ExitFailed = 125
)

// ID tells a folder or file from any other on the machine, for as long as
// something keeps it open.
type ID struct {
	Dev  uint64 `json:"dev"`
	Ino  uint64 `json:"ino"`
	Type uint32 `json:"type"` // the mode's file type bits
}

// Mount is what must be at Dst in the container.
type Mount struct {
	Dst string `json:"dst"`
	ID
}

// Args is the command line (after the binary's path) that checks mounts
// and then runs cmd.
func Args(mounts []Mount, cmd []string) ([]string, error) {
	b, err := json.Marshal(mounts)
	if err != nil {
		return nil, err
	}
	return append([]string{Command, string(b), "--"}, cmd...), nil
}

// Main is `collie mount-check` (args are what follows the subcommand). It
// returns only when the command didn't run.
func Main(args []string, stderr io.Writer) int {
	if err := run(args); err != nil {
		fmt.Fprintln(stderr, Failed+err.Error())
	}
	return ExitFailed
}

func run(args []string) error {
	if len(args) < 3 || args[1] != "--" {
		return errors.New("usage: collie mount-check <mounts> -- <command>")
	}
	var mounts []Mount
	if err := json.Unmarshal([]byte(args[0]), &mounts); err != nil {
		return err
	}
	for _, m := range mounts {
		if err := check(m); err != nil {
			return err
		}
	}
	argv := args[2:]
	// As the container's runtime finds it: by the container's PATH.
	bin, err := exec.LookPath(argv[0])
	if err != nil && !errors.Is(err, exec.ErrDot) {
		return err
	}
	return fmt.Errorf("%s: %w", bin, syscall.Exec(bin, argv, os.Environ()))
}
