// Package seal runs a command in a view of its container that leaves out
// what the container's other users left there: `collie seal`, which Collie
// puts in front of a sealed session's agent (session.CreateSessionReq.Seal).
// An agent that is measured on data it must not see (an AutoResearch trial
// agent) shares its container with its owner's other sessions, whose
// conversations, uploads, worktrees and scratch files may hold that data.
//
// The view is a mount namespace of the command's own, in a user namespace
// of its own that maps only the container's user (no privileges outside
// it): the home folder is replaced by one of the command's own, folders it
// is not to see (the project folder, the worktrees …) by empty, read-only
// ones with only what it needs put back, and /tmp, /var/tmp and /dev/shm
// by its own. Landlock then keeps it from reaching around the view: through
// /proc/<pid>/root, cwd, fd and the like of the container's other
// processes, which the kernel checks as ptrace access; from mounting or
// unmounting anything; and, where the kernel can (Landlock ABI 6), from
// signalling processes outside it or connecting to their abstract UNIX
// sockets. The command runs with no capabilities, and nothing it runs
// gains any (no_new_privs).
//
// What it still sees of the others: the list of processes and their
// command lines (/proc), and the TCP servers they listen on (the network
// namespace is the container's).
package seal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// Command is the subcommand that runs a command sealed off:
// `collie seal <spec> -- <command…>`, spec a Spec in JSON.
const Command = "seal"

// innerCommand is the subcommand Command runs itself as, in the new
// namespaces, to make the view and run the command there.
const innerCommand = "seal-inner"

// IsCommand reports whether a subcommand (os.Args[1]) is this package's.
func IsCommand(name string) bool { return name == Command || name == innerCommand }

// Spec is the view a command runs in. Paths are as the container has them.
type Spec struct {
	// Home is the folder shown at HomeAt (the container's home) instead of
	// what is there.
	Home   string `json:"home"`
	HomeAt string `json:"homeAt"`
	// Tmp, if set, is the folder shown at /tmp and /var/tmp.
	Tmp string `json:"tmp,omitempty"`
	// Shm: /dev/shm is a new, empty one.
	Shm bool `json:"shm,omitempty"`
	// Hide are folders shown empty and read-only.
	Hide []string `json:"hide,omitempty"`
	// Show are folders shown at another path, over what is there (a
	// sealed session's own folder of Collie's sockets, at the
	// container's), outside the home and the hidden folders.
	Show []Show `json:"show,omitempty"`
	// Keep are files and folders within Hide or HomeAt that are shown, at
	// the same paths: those within HomeAt as the container's home has
	// them, not Home.
	Keep []Keep `json:"keep,omitempty"`
	// Dir is the folder the command starts in.
	Dir string `json:"dir"`
}

// Show is a folder shown at another path.
type Show struct {
	From string `json:"from"`
	At   string `json:"at"`
}

// Keep is a file or folder a view shows.
type Keep struct {
	Path string `json:"path"`
	// ReadOnly: the command can't change it, nor put something else in
	// its place.
	ReadOnly bool `json:"ro,omitempty"`
	// Need: the command doesn't run without it (else one that is missing,
	// or reached through a symbolic link, is left out).
	Need bool `json:"need,omitempty"`
	// MakeDir: a missing one is made, as a folder, before the view is.
	MakeDir bool `json:"mkdir,omitempty"`
}

// within reports whether p is dir or inside it.
func within(p, dir string) bool {
	return p == dir || dir == "/" || strings.HasPrefix(p, dir+"/")
}

func clean(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p
}

// Check says what is wrong with the spec, if anything.
func (s Spec) Check() error {
	for _, p := range append([]string{s.Home, s.HomeAt, s.Dir}, s.Hide...) {
		if !clean(p) {
			return fmt.Errorf("%q is not a clean absolute path", p)
		}
	}
	if s.Tmp != "" && !clean(s.Tmp) {
		return fmt.Errorf("%q is not a clean absolute path", s.Tmp)
	}
	if s.HomeAt == "/" {
		return errors.New("the home can't be /")
	}
	for _, h := range s.Hide {
		if within(s.HomeAt, h) {
			return fmt.Errorf("%s would hide the home", h)
		}
	}
	for _, sh := range s.Show {
		if !clean(sh.From) || !clean(sh.At) {
			return fmt.Errorf("%q or %q is not a clean absolute path", sh.From, sh.At)
		}
		if sh.At == "/" || within(sh.At, s.HomeAt) || within(s.HomeAt, sh.At) {
			return fmt.Errorf("%s can't be shown over %s", sh.From, sh.At)
		}
		for _, h := range s.Hide {
			if within(sh.At, h) || within(h, sh.At) {
				return fmt.Errorf("%s can't be shown over %s, which is hidden", sh.From, sh.At)
			}
		}
	}
	shown := func(p string) bool {
		for _, h := range s.Hide {
			if within(p, h) {
				return false
			}
		}
		return !within(p, s.HomeAt)
	}
	for _, k := range s.Keep {
		if !clean(k.Path) {
			return fmt.Errorf("%q is not a clean absolute path", k.Path)
		}
		if shown(k.Path) {
			return fmt.Errorf("%s is neither hidden nor in the home: nothing to keep", k.Path)
		}
	}
	if !shown(s.Dir) && !s.kept(s.Dir) {
		return fmt.Errorf("the folder to start in, %s, isn't in the view", s.Dir)
	}
	return nil
}

// kept reports whether p is within one of the kept files and folders.
func (s Spec) kept(p string) bool {
	for _, k := range s.Keep {
		if within(p, k.Path) {
			return true
		}
	}
	return false
}

// Main runs the subcommand args[0] (Command or its inner part) with the
// rest of args, and returns the exit code.
func Main(args []string, stderr io.Writer) int {
	usage := func(msg string) int {
		fmt.Fprintf(stderr, "collie seal: %s\nusage: collie seal <spec> -- <command…>\n", msg)
		return 125
	}
	if len(args) < 4 || args[2] != "--" {
		return usage("wrong arguments")
	}
	var s Spec
	if err := json.Unmarshal([]byte(args[1]), &s); err != nil {
		return usage("bad spec: " + err.Error())
	}
	if err := s.Check(); err != nil {
		return usage("bad spec: " + err.Error())
	}
	if args[0] == innerCommand {
		return inner(s, args[3:], stderr)
	}
	return outer(args[1], args[3:], stderr)
}
