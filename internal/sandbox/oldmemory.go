package sandbox

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"syscall"

	"github.com/tattsun/collie/internal/workfs"
)

// Earlier versions mounted one folder (MemoryDir) as Claude Code's memory
// in every member's container of a group project. What one member's agent
// noted about them (their accounts, how they like to work) then steered
// the other members' agents, which run with those members' own accounts
// and tokens. Now each member's memory stays in their own home, as in any
// other project, and the old folder is left for the group's owners to read
// and empty (Project → Settings), with its contents moved into the
// repository's CLAUDE.md where still useful.
//
// Containers started before the change keep the folder mounted until they
// are re-created (as with any other change of their configuration), so
// agents may still write to it meanwhile, symlinks and FIFOs included:
// everything here goes through an os.Root of it and reads regular files
// only.

// Limits on what OldMemory reads (variables, so that tests can lower them).
var (
	oldMemoryMaxEntries       = 1000
	oldMemoryMaxFiles         = 200
	oldMemoryMaxFile    int64 = 256 << 10
	oldMemoryMaxTotal   int64 = 4 << 20
)

// OldMemory is what a group project's old shared memory folder holds.
type OldMemory struct {
	Files []OldMemoryFile `json:"files"`
	// Other counts the entries that aren't regular files (folders, links)
	// or that didn't fit in the limits: they aren't shown, but emptying
	// the folder deletes them too.
	Other int `json:"other"`
}

// OldMemoryFile is a file in it, with its text (the start of it when
// Truncated).
type OldMemoryFile struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// OldMemory reads the project's old shared memory folder: its index
// (MEMORY.md) first, then the other files by name. Nothing there (or no
// folder) gives no files.
func (m *Manager) OldMemory(projectID string) (OldMemory, error) {
	out := OldMemory{Files: []OldMemoryFile{}}
	root, err := os.OpenRoot(m.MemoryDir(projectID))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	defer root.Close()
	d, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return out, err
	}
	defer d.Close()
	ents, err := d.ReadDir(oldMemoryMaxEntries)
	if err != nil && !errors.Is(err, io.EOF) {
		return out, err
	}
	if more, _ := d.ReadDir(1); len(more) > 0 {
		out.Other++ // at least one more, never read
	}
	sort.Slice(ents, func(i, j int) bool {
		a, b := ents[i].Name(), ents[j].Name()
		if (a == "MEMORY.md") != (b == "MEMORY.md") {
			return a == "MEMORY.md"
		}
		return a < b
	})
	budget := oldMemoryMaxTotal
	for _, e := range ents {
		// In a folder opened from a Root, Info is an lstat of the entry.
		fi, err := e.Info()
		if err != nil {
			continue // gone since
		}
		if !fi.Mode().IsRegular() || len(out.Files) >= oldMemoryMaxFiles || budget <= 0 {
			out.Other++
			continue
		}
		f, fi, err := workfs.Open(root, e.Name())
		if err != nil {
			out.Other++ // swapped for something else since
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, min(oldMemoryMaxFile, budget)))
		f.Close()
		if err != nil {
			out.Other++
			continue
		}
		budget -= int64(len(b))
		out.Files = append(out.Files, OldMemoryFile{
			Name:      strings.ToValidUTF8(e.Name(), "�"),
			Size:      fi.Size(),
			Text:      strings.ToValidUTF8(string(b), "�"),
			Truncated: int64(len(b)) < fi.Size(),
		})
	}
	return out, nil
}

// EmptyOldMemory deletes everything in the project's old shared memory
// folder. The folder itself stays: containers started before the change
// still mount it, and podman couldn't start them again without it.
func (m *Manager) EmptyOldMemory(projectID string) error {
	dir := m.MemoryDir(projectID)
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer root.Close()
	// What an agent made as the container's root is owned by a subuid.
	m.repairOwnership(dir)
	// A batch at a time, reading the folder anew after each: entries
	// removed while it is being read may make it skip others.
	for range 1000 {
		d, err := root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		names, err := d.Readdirnames(1024)
		d.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(names) == 0 {
			return nil
		}
		for _, n := range names {
			if err := root.RemoveAll(n); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return errors.New("the folder keeps getting new files")
}
