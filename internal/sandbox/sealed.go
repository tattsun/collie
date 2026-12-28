package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/seal"
)

// A sealed session's agent (model.Session.Sealed) runs through `collie
// seal` (package seal), in a view of its container that leaves out what
// the owner's other sessions there left behind. It gets:
//
//   - a home of its own, in the container home's sealedDir, with the
//     profile Collie mounts into the home (read-only), the agents' sign-ins
//     (Antigravity's a copy, as it replaces its files whole) and mise's
//     tools (read-only) put back;
//   - temporary folders of its own;
//   - of the project folder and the worktrees, only its own worktree and
//     the repository behind it. The repository is read-only but for what
//     its own commits need (objects, refs, logs and its worktree's state):
//     a configuration, hook or commondir it wrote there would run in the
//     owner's other sessions, outside the view;
//   - its own folder of Collie's sockets (SealArgs.Run) at CollieRunDir,
//     instead of the one its owner's other agents share there.

// sealedDir, in a container home, holds a folder for each sealed session:
// its home and its temporary folder.
const sealedDir = ".collie-sealed"

// sealedIDRe: the session ids a folder in sealedDir is named by.
var sealedIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// SealArgs say which session a sealed view is for.
type SealArgs struct {
	Session string // its id
	Agent   string // "claude", "codex" or "antigravity"
	// Worktree is the session's worktree (its Cwd) and OwnRepo whether it
	// is of the owner's own repository for the project (group projects)
	// rather than the project's.
	Worktree string
	OwnRepo  bool
	// Run is the name of its own folder in CollieRunDir, which it sees
	// at CollieRunDir: its tools socket, and others Collie gives it.
	Run string
	// Hide are more folders to leave out: the owner's other sessions'
	// folders outside the project folder and the worktrees.
	Hide []string
}

// SealPrefix readies a sealed session's home and temporary folder in the
// user's container home for the project and returns the command line that
// runs a command (which follows it) sealed off, in the container.
func (m *Manager) SealPrefix(p model.Project, userID string, a SealArgs) ([]string, error) {
	if !sealedIDRe.MatchString(a.Session) {
		return nil, fmt.Errorf("bad session id %q", a.Session)
	}
	if !m.HasOwnWorktrees(p.ID, userID) {
		return nil, errors.New("this project's container is from before Collie kept each member's worktrees apart, so it can't seal the agent off; it is made again once nothing in it is at work")
	}
	wt := filepath.Clean(a.Worktree)
	if filepath.Dir(wt) != m.WorktreeRoot(p.ID) {
		return nil, fmt.Errorf("%s isn't a session's worktree", a.Worktree)
	}
	// The repository, as the container has it (gitDir) and as the server
	// does (hostGitDir).
	gitDir, hostGitDir := filepath.Join(p.Path, ".git"), filepath.Join(p.Path, ".git")
	if a.OwnRepo {
		gitDir, hostGitDir = m.OwnRepo(p.ID), m.OwnRepoOnServer(p.ID, userID)
	}
	admin, err := worktreeAdmin(hostGitDir, filepath.Join(wt, ".git"))
	if err != nil {
		return nil, err
	}

	home := m.HomeDir(p.ID, userID)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	// Nothing of another paddock's sign-ins is taken in (signins.go).
	dir := sealedDir + "/" + a.Session
	if err := m.withSignIns(root, p.ID, userID, func(s SignIns) error {
		for _, d := range []string{dir + "/home", dir + "/tmp"} {
			if err := root.MkdirAll(d, 0o700); err != nil {
				return err
			}
		}
		// Its agent's sign-in and settings, where they aren't put back
		// from the container's home (below).
		var prepare func(*os.Root) error
		name := ""
		switch a.Agent {
		case "codex":
			prepare = func(r *os.Root) error { return m.prepareCodexIn(r, p.ID, userID, s) }
			name = "Codex"
		case "antigravity":
			prepare = func(r *os.Root) error { return m.prepareAntigravityIn(r, s) }
			name = "Antigravity"
		}
		if prepare == nil {
			return nil
		}
		own, err := root.OpenRoot(dir + "/home")
		if err != nil {
			return err
		}
		err = prepare(own)
		own.Close()
		if err != nil {
			return fmt.Errorf("prepare %s: %w", name, err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	at := func(rel string) string { return path.Join(Home, rel) }
	s := seal.Spec{
		Home: at(dir + "/home"), HomeAt: Home, Tmp: at(dir + "/tmp"), Shm: true,
		Hide: []string{p.Path, m.WorktreeRoot(p.ID)},
		Keep: []seal.Keep{
			{Path: gitDir, ReadOnly: true, Need: true},
			{Path: gitDir + "/objects", Need: true},
			{Path: gitDir + "/refs", Need: true},
			{Path: gitDir + "/logs", MakeDir: true},
			{Path: gitDir + "/reftable"},
			{Path: gitDir + "/worktrees/" + admin, Need: true},
			{Path: wt, Need: true},
			// Which repository it is a worktree of.
			{Path: gitDir + "/worktrees/" + admin + "/commondir", ReadOnly: true, Need: true},
			{Path: wt + "/.git", ReadOnly: true, Need: true},
			// The profile (see runArgs).
			{Path: at(".gitconfig"), ReadOnly: true},
			{Path: at(".claude/CLAUDE.md"), ReadOnly: true},
			{Path: at(".claude/skills"), ReadOnly: true},
			{Path: at(".claude/agents"), ReadOnly: true},
			{Path: at(".claude/commands"), ReadOnly: true},
			{Path: at(".codex/AGENTS.md"), ReadOnly: true},
			{Path: at(".codex/skills"), ReadOnly: true},
			// The toolchains projects install with mise (the image puts its
			// shims on PATH): read-only, else what the agent put there would
			// run in the other sessions.
			{Path: at(".local/share/mise"), ReadOnly: true},
		},
		Dir: wt,
		// git's housekeeping after a commit (gc --auto packs the refs
		// into the repository's packed-refs) can't write to the read-only
		// repository: it would say so after every commit that went
		// through.
		GitConfig: []string{"gc.auto=0", "maintenance.auto=false"},
	}
	if a.OwnRepo {
		// Its objects are borrowed from the project's repository.
		s.Keep = append(s.Keep, seal.Keep{Path: filepath.Join(p.Path, ".git", "objects"), ReadOnly: true})
	}
	switch a.Agent {
	case "claude":
		// A login made in the container (an account's token comes in the
		// environment instead).
		s.Keep = append(s.Keep, seal.Keep{Path: at(".claude/.credentials.json")})
	case "codex":
		s.Keep = append(s.Keep, seal.Keep{Path: codexAuthMount, Need: true})
	}
	if a.Run == "" || filepath.Base(a.Run) != a.Run || strings.HasPrefix(a.Run, ".") {
		return nil, fmt.Errorf("bad run folder %q", a.Run)
	}
	s.Show = []seal.Show{{From: CollieRunDir + "/" + a.Run, At: CollieRunDir}}
	for _, h := range a.Hide {
		h = filepath.Clean(h)
		if !filepath.IsAbs(h) || within(h, Home) || within(Home, h) || within(h, CollieRunDir) || within(CollieRunDir, h) || covered(h, s.Hide) {
			continue
		}
		s.Hide = append(s.Hide, h)
	}
	if err := s.Check(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return []string{CollieBinPath, seal.Command, string(b), "--"}, nil
}

// covered reports whether p is within one of dirs.
func covered(p string, dirs []string) bool {
	for _, d := range dirs {
		if within(p, d) {
			return true
		}
	}
	return false
}

// worktreeAdmin finds the folder in gitDir/worktrees (a path on the
// server) where git keeps the state of the worktree whose .git file is at
// dotGit (as the container has it): the one whose gitdir file names it.
// Only that one is the agent's to write: in another, a commondir would
// lead git in that worktree to a configuration of the agent's.
func worktreeAdmin(gitDir, dotGit string) (string, error) {
	root, err := os.OpenRoot(filepath.Join(gitDir, "worktrees"))
	if err != nil {
		return "", fmt.Errorf("the repository's worktrees: %w", err)
	}
	defer root.Close()
	ents, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if b, err := readRegular(root, e.Name()+"/gitdir", 4<<10); err == nil && strings.TrimSpace(string(b)) == dotGit {
			return e.Name(), nil
		}
	}
	return "", fmt.Errorf("git doesn't know %s as a worktree of %s", filepath.Dir(dotGit), gitDir)
}

// RemoveSealed deletes what a sealed session kept in the user's container
// home for the project: its home (with its agent's conversation, which
// can't be resumed then) and temporary files.
func (m *Manager) RemoveSealed(projectID, userID, sid string) error {
	if !sealedIDRe.MatchString(sid) {
		return fmt.Errorf("bad session id %q", sid)
	}
	root, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer root.Close()
	name := sealedDir + "/" + sid
	if _, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Some tools leave folders read-only (Go's module cache, for one).
	_ = fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = root.Chmod(p, 0o700)
		}
		return nil
	})
	return root.RemoveAll(name)
}
