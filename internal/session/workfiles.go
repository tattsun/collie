package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/workfs"
)

// The Files tab: people browse the folder a session works in (or a
// project's folder), download from it and add files to it, through Collie
// rather than an agent (see workfs).

// WorkDir is a folder opened for its Files tab.
type WorkDir struct {
	Root *os.Root
	// Name is what a download of the whole folder is called.
	Name string
	// Writable says whether the viewer may add files (or else why not).
	Writable bool
	whyNot   error
}

// CheckWrite says why the viewer may not add files, if they may not.
func (d *WorkDir) CheckWrite() error {
	if d.Writable {
		return nil
	}
	return d.whyNot
}

func (d *WorkDir) Close() error { return d.Root.Close() }

// errHostFiles: in a host-run project, what is added runs as Collie's user
// (a git hook, a script an agent starts), so only admins add files there.
var errHostFiles = fmt.Errorf("%w: this project runs directly on the server, so only admins can add files to it", ErrForbidden)

var errFolderGone = errors.New("this folder is no longer on the server")

// SessionWorkDir opens the folder session sid works in for a, who must be
// able to see it, and must have started it to add files.
func (m *Manager) SessionWorkDir(a Actor, sid string) (*WorkDir, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return nil, ErrNotFound
	}
	name := p.Name
	if s.Worktree {
		name += "-" + strings.TrimPrefix(s.Branch, "collie/")
	}
	if err := worktreeThere(s); err != nil {
		return nil, err
	}
	dir := s.Cwd
	if p.Isolated() && m.sb != nil && s.Worktree {
		dir = m.sb.RealWorktree(p.ID, s.Owner, s.Cwd) // the path is a link to it
	}
	d, err := m.openWorkDir(a, p, dir, name)
	if err == nil && s.Owner != a.ID {
		// What is added there, the session's agent picks up and runs with
		// its starter's accounts: other people's sessions are view-only.
		d.Writable, d.whyNot = false, ErrViewOnly
	}
	return d, err
}

// ProjectWorkDir opens a project's folder for a, who must be able to see
// the project.
func (m *Manager) ProjectWorkDir(a Actor, pid string) (*WorkDir, error) {
	p, err := m.visibleProject(a.ID, pid)
	if err != nil {
		return nil, err
	}
	return m.openWorkDir(a, p, p.Path, p.Name)
}

func (m *Manager) openWorkDir(a Actor, p model.Project, dir, name string) (*WorkDir, error) {
	root, err := m.workRoot(p, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errFolderGone
	} else if err != nil {
		return nil, err
	}
	d := &WorkDir{Root: root, Name: name, Writable: true}
	switch {
	case !p.Isolated() && !a.Admin:
		d.Writable, d.whyNot = false, errHostFiles
	case p.Status == model.ProjectCloning:
		d.Writable, d.whyNot = false, errCloning
	case p.Status == model.ProjectCloneFailed:
		d.Writable, d.whyNot = false, errCloneFailed
	}
	return d, nil
}

// workRoot opens dir, a project's folder or one of its sessions', as an
// os.Root. A project's folder is mounted into its containers as itself, so
// its agents can't swap it for a link; a worktree is a folder in the
// project's worktree folder, where they can replace it with a link or a
// FIFO, so it is opened from there, and only if it is still a folder.
func (m *Manager) workRoot(p model.Project, dir string) (*os.Root, error) {
	dir = filepath.Clean(dir)
	for _, base := range []string{p.Path, filepath.Join(m.st.WorktreesDir(), p.ID)} {
		rel, err := filepath.Rel(base, dir)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return nil, err
		}
		if rel == "." {
			return root, nil
		}
		defer root.Close()
		// Not Root.OpenRoot, which would wait on a FIFO swapped in.
		f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
		if errors.Is(err, syscall.ENOTDIR) {
			return nil, fs.ErrNotExist
		} else if err != nil {
			return nil, err
		}
		defer f.Close()
		// The folder itself, not one a link there led to.
		fi, err := f.Stat()
		if err != nil {
			return nil, err
		}
		if li, err := root.Lstat(rel); err != nil || !li.IsDir() || !os.SameFile(fi, li) {
			return nil, fs.ErrNotExist
		}
		return workfs.RootOf(f)
	}
	// Anywhere else, the container mounts the folder as itself, like the
	// project's.
	return os.OpenRoot(dir)
}
