package session

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// In an isolated project, each member's containers have only their own
// sessions' worktrees (sandbox/worktrees.go). Git reads another member's
// worktree (for the Changes tab, its status, Home) in a throwaway
// container that has only the repository and that worktree, both
// read-only, and no accounts, tokens, home or network: what another
// member may have put in the repository's configuration finds nothing to
// take there.

// sessionGit is how to run git on the session's files for uid.
func (m *Manager) sessionGit(p model.Project, s model.Session, uid string) gitutil.Ops {
	if !p.Isolated() || !s.Worktree || s.Owner == uid {
		return m.git(p, uid, true)
	}
	if m.viewHelper != nil {
		return m.viewHelper(p, s)
	}
	return gitutil.Helper{Run: func(timeout time.Duration, _ bool, req []byte) ([]byte, error) {
		return m.runViewGit(p, s, timeout, req)
	}}
}

// runViewGit runs `collie git-helper` on another member's worktree in a
// container of its own.
func (m *Manager) runViewGit(p model.Project, s model.Session, timeout time.Duration, req []byte) ([]byte, error) {
	if m.sb == nil || !m.sb.Available() {
		return nil, errors.New("this project runs isolated, but podman is not installed on the server")
	}
	// A worktree from before worktrees were each member's is a folder at
	// its path, which no container has any more. Any other is in its
	// owner's folder of worktrees, mounted whole where their containers
	// have it: its path there is the folder's own (not one an agent of
	// theirs could swap for a link to somewhere else on the server), and
	// links in it lead only to what this container has.
	mounts := []sandbox.Mount{projectMount(p)}
	if dir := m.sb.RealWorktree(p.ID, s.Owner, s.Cwd); dir == s.Cwd {
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
			return nil, errors.New("the session's worktree folder is missing")
		}
		mounts = append(mounts, sandbox.Mount{Src: dir, Dst: s.Cwd})
	} else {
		folder := m.sb.MemberWorktrees(p.ID, s.Owner)
		if fi, err := os.Lstat(folder); err != nil || !fi.IsDir() {
			return nil, errors.New("the session's worktree folder is missing")
		}
		mounts = append(mounts, sandbox.Mount{Src: folder, Dst: m.sb.WorktreeRoot(p.ID)})
	}
	return m.runOnceGit(p, mounts, timeout, req)
}

// projectMount is the project's folder, read-only, where its containers
// have it. Whoever added the project may have given the path of a link to
// it.
func projectMount(p model.Project) sandbox.Mount {
	src := p.Path
	if real, err := filepath.EvalSymlinks(src); err == nil {
		src = real
	}
	return sandbox.Mount{Src: src, Dst: p.Path}
}

// runOnceGit runs `collie git-helper` in a throwaway container with only
// mounts (and Collie's binary), as the server's user, without accounts,
// tokens, home or network.
func (m *Manager) runOnceGit(p model.Project, mounts []sandbox.Mount, timeout time.Duration, req []byte) ([]byte, error) {
	image, err := m.sb.WaitImage(p.Image, 0, nil)
	if err != nil {
		return nil, err
	}
	res, err := m.sb.RunOnce(context.Background(), sandbox.RunSpec{
		Image:     image,
		Cmd:       []string{sandbox.CollieBinPath, "git-helper"},
		CollieBin: true,
		User:      sandbox.ServerUser(),
		// No optional locks: git status would refresh the index, which is
		// read-only here.
		Env:       []string{"HOME=/tmp", "GIT_OPTIONAL_LOCKS=0"},
		Mounts:    mounts,
		Dir:       "/",
		Timeout:   timeout,
		MaxOutput: maxHelperOutput,
		Stdin:     bytes.NewReader(req),
		Name:      "collie-git-",
	})
	if err != nil {
		return nil, fmt.Errorf("git in a container of its own: %w", err)
	}
	if res.Truncated {
		return nil, errors.New("git in a container of its own answered with too much")
	}
	if res.Exit != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", res.Exit)
		}
		return nil, &helperError{msg: msg}
	}
	return []byte(res.Stdout), nil
}

// linkWorktree: see sandbox.LinkWorktree.
func (m *Manager) linkWorktree(p model.Project, owner, path string) {
	if !p.Isolated() || m.sb == nil {
		return
	}
	if err := m.sb.LinkWorktree(p.ID, owner, path); err != nil {
		log.Printf("project %s: link the worktree %s: %v", p.ID, path, err)
	}
}

// lockOldWorktrees puts Collie's lock (gitutil.CollieLock) on the
// project's worktrees, all members', that may not have it yet, as uid
// (whose container for it is running): those made before Collie locked
// them, and those a container started before the update made with the
// older Collie it still runs. Until then, a prune in a container that
// doesn't have them would make git forget them. Each is locked once per
// run of Collie.
func (m *Manager) lockOldWorktrees(p model.Project, uid string) {
	if !p.Git {
		return
	}
	m.pruneMu.Lock()
	if m.locking[p.ID] {
		// Here again, through git starting the container (runGitHelper).
		m.pruneMu.Unlock()
		return
	}
	done := m.lockedOld[p.ID]
	var paths []string
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID && !s.WorktreeRemoved && !s.OwnRepo && m.ownWorktree(s) && !done[s.Cwd] {
			paths = append(paths, s.Cwd)
		}
	}
	if len(paths) == 0 {
		m.pruneMu.Unlock()
		return
	}
	if m.locking == nil {
		m.locking = map[string]bool{}
	}
	m.locking[p.ID] = true
	m.pruneMu.Unlock()
	defer func() {
		m.pruneMu.Lock()
		delete(m.locking, p.ID)
		m.pruneMu.Unlock()
	}()
	if err := m.git(p, uid, false).LockWorktrees(p.Path, paths); err != nil {
		// E.g. this container still runs an older Collie: again next time.
		log.Printf("project %s: lock its worktrees: %v", p.ID, err)
		return
	}
	m.pruneMu.Lock()
	if m.lockedOld == nil {
		m.lockedOld = map[string]map[string]bool{}
	}
	if m.lockedOld[p.ID] == nil {
		m.lockedOld[p.ID] = map[string]bool{}
	}
	for _, path := range paths {
		m.lockedOld[p.ID][path] = true
	}
	m.pruneMu.Unlock()
}

// lockAgain has lockOldWorktrees lock the worktree in path again, made
// anew in a container that may still run an older Collie.
func (m *Manager) lockAgain(projectID, path string) {
	m.pruneMu.Lock()
	delete(m.lockedOld[projectID], path)
	m.pruneMu.Unlock()
}
