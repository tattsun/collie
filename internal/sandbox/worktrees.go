package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Each member's containers for a project see only that member's own
// sessions' worktrees. A worktree keeps the path it always had,
// WorktreeRoot/<session>, which the session, git and the agents' state
// (Claude Code keys its conversations by it) know it by. Its folder is in
// MemberWorktrees(project, owner), which the owner's containers mount at
// WorktreeRoot: there the path leads to the folder, and no other member's
// worktree is there at all. On the server, the path is a link to the
// folder, for Collie's own reading (the Files tab, sizes).
//
// Worktrees from before are folders at their path. adoptWorktree moves
// them into their owner's folder, leaving a link, when the owner's
// container is created anew, and never while a container may be using
// them: a process there would then find its working directory under the
// folder's name instead of the path.

// MembersDir, in a project's worktree root, holds each member's folder of
// worktrees.
const MembersDir = ".members"

// MemberWorktrees is the folder of the user's worktrees in the project.
func (m *Manager) MemberWorktrees(projectID, userID string) string {
	return filepath.Join(m.WorktreeRoot(projectID), MembersDir, userID)
}

// OwnRepoName, in a member's folder of worktrees, is their own repository
// for the project, which their sessions' worktrees are made from
// (gitutil/ownrepo.go).
const OwnRepoName = ".repo"

// OwnRepo is where a member's own repository for the project is in their
// containers (each mounts its owner's folder of worktrees at the
// project's worktree root).
func (m *Manager) OwnRepo(projectID string) string {
	return filepath.Join(m.WorktreeRoot(projectID), OwnRepoName)
}

// OwnRepoOnServer is where the user's own repository for the project is
// on the server.
func (m *Manager) OwnRepoOnServer(projectID, userID string) string {
	return filepath.Join(m.MemberWorktrees(projectID, userID), OwnRepoName)
}

// HasOwnWorktrees reports whether the user's container for the project
// has only their own worktrees mounted (rather than the project's whole
// worktree root, as containers from before did).
func (m *Manager) HasOwnWorktrees(projectID, userID string) bool {
	if !m.available {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := m.podman(ctx, "container", "inspect", "--format", "{{json .Mounts}}", Name(projectID, userID))
	if err != nil {
		return false
	}
	var ms []struct{ Source, Destination string }
	if json.Unmarshal([]byte(strings.TrimSpace(out)), &ms) != nil {
		return false
	}
	src, dst := m.MemberWorktrees(projectID, userID), m.WorktreeRoot(projectID)
	for _, x := range ms {
		if filepath.Clean(x.Source) == src && filepath.Clean(x.Destination) == dst {
			return true
		}
	}
	return false
}

// worktreeName is the name of a worktree path directly in the project's
// worktree root (the only ones Collie makes), or "".
func (m *Manager) worktreeName(projectID, path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	rel, err := filepath.Rel(m.WorktreeRoot(projectID), filepath.Clean(path))
	if err != nil || !simpleName(rel) || rel == MembersDir || rel == OwnRepoName {
		return ""
	}
	return rel
}

// simpleName: a name for one entry of a folder.
func simpleName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// RealWorktree is where on the server the folder of a worktree path of
// owner's is: in their folder of worktrees, or at the path itself for a
// worktree from before (or of a project that runs on the server). Any
// other path is itself.
func (m *Manager) RealWorktree(projectID, owner, path string) string {
	name := m.worktreeName(projectID, path)
	if name == "" || !simpleName(owner) {
		return path
	}
	if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
		return path
	}
	return filepath.Join(m.MemberWorktrees(projectID, owner), name)
}

// LinkWorktree puts the link to its folder at the path of a worktree just
// made (or made again) in owner's container. A folder at the path, from a
// container started before worktrees were each member's, stays there
// until the container is created anew.
func (m *Manager) LinkWorktree(projectID, owner, path string) error {
	return m.adoptWorktree(projectID, owner, path, false)
}

// adoptWorktree makes the worktree path (owner's) a link to its folder in
// the owner's folder of worktrees, first moving a folder that is at the
// path there if move. Through an os.Root: containers from before mount the
// whole worktree root, so their agents could have put anything at a path.
func (m *Manager) adoptWorktree(projectID, owner, path string, move bool) error {
	name := m.worktreeName(projectID, path)
	if name == "" || !simpleName(owner) {
		return nil // not a worktree Collie made
	}
	root, err := os.OpenRoot(m.WorktreeRoot(projectID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer root.Close()
	dir := filepath.Join(MembersDir, owner)
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	target := filepath.Join(dir, name)
	fi, err := root.Lstat(name)
	switch {
	case err == nil && fi.Mode()&fs.ModeSymlink != 0:
		if t, _ := root.Readlink(name); t == target {
			return nil
		}
		if err := root.Remove(name); err != nil {
			return err
		}
	case err == nil && fi.IsDir():
		if !move {
			return nil
		}
		if _, err := root.Lstat(target); err == nil {
			return fmt.Errorf("%s and %s are both there", name, target)
		}
		if err := root.Rename(name, target); err != nil {
			return err
		}
	case err == nil:
		return fmt.Errorf("%s isn't a folder", path)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return root.Symlink(target, name)
}

// adoptWorktrees moves the user's worktrees from before (among
// sp.SessionDirs) into their folder. Their container for the project is
// not there.
func (m *Manager) adoptWorktrees(sp Spec) {
	for _, d := range sp.SessionDirs {
		if err := m.adoptWorktree(sp.Project.ID, sp.UserID, d, true); err != nil {
			log.Printf("project %s: move the worktree %s into its owner's folder: %v", sp.Project.ID, d, err)
		}
	}
}
