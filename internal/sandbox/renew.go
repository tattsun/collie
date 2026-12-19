package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// When a project moves to another paddock, each of its container homes
// (one per member: HomeDir) is made anew. What its agents and terminals
// left there would run in the paddock it went to, with what reaches in
// there: tools they installed, shell startup files, settings with hooks,
// MCP servers and plugins they added, sign-ins. Only the agents'
// conversations come along, so that they can be resumed there (carried):
// Claude Code's transcripts and Codex's threads, the same in sealed
// sessions' own homes. Not Claude Code's memory there, which loads into
// every conversation of the project, nor Antigravity's and OpenCode's
// conversations: OpenCode keeps them in one database with its accounts'
// tokens, and Antigravity's resume from its files is unverified. Their
// messages stay in Collie.
//
// A note outside the home (homeMadePath) says which paddock it was made
// for. Ensure makes a home anew, before anything starts in it, when the
// note says another paddock: so no home is used across a move, also when
// making it anew failed then, or a start came between.

// homeMadePath keeps which paddock the user's container home for the
// project was made for: outside the home, where its agents can't write
// it.
func (m *Manager) homeMadePath(projectID, userID string) string {
	return filepath.Join(m.UserDir(userID), "home-made", projectID)
}

// homeRenew is the note of a home to make anew before it is used.
const homeRenew = "-"

func (m *Manager) noteHomeMade(projectID, userID, pd string) error {
	path := m.homeMadePath(projectID, userID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(pd), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// homeUserRe: the folders in homes/<project> are named by user ids.
var homeUserRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// homeUsers lists whose container homes the project has.
func (m *Manager) homeUsers(projectID string) []string {
	ents, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "homes", projectID))
	var out []string
	for _, e := range ents {
		if homeUserRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Homes is how many people have a container home for the project, which a
// move to another paddock makes anew.
func (m *Manager) Homes(projectID string) int { return len(m.homeUsers(projectID)) }

// RenewHomes makes the project's container homes anew, for a move to
// another paddock: its containers go, and of each home only the agents'
// conversations come along. It returns how many it made anew. One it
// couldn't stays noted to make anew: Ensure does before anything starts
// in it (and fails while it can't).
func (m *Manager) RenewHomes(projectID string) (int, error) {
	users := m.homeUsers(projectID)
	// All are noted first, so that none is used as it is should Collie
	// stop on the way: but one a start made anew meanwhile (madeHere).
	for _, uid := range users {
		l := m.lock(projectID + "/" + uid)
		l.Lock()
		if !m.madeHere(projectID, uid) {
			if err := m.noteHomeMade(projectID, uid, homeRenew); err != nil {
				log.Printf("make the container homes of %s anew: note %s's: %v", projectID, uid, err)
			}
		}
		l.Unlock()
	}
	n := 0
	var errs []error
	for _, uid := range users {
		l := m.lock(projectID + "/" + uid)
		l.Lock()
		var err error
		// A start made it anew meanwhile (settleHome): its container
		// may be at work already.
		if !m.madeHere(projectID, uid) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			_, err = m.renewHome(ctx, projectID, uid)
			cancel()
		}
		l.Unlock()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s's: %w", uid, err))
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

// madeHere: the user's container home for the project was made for the
// paddock it is in now.
func (m *Manager) madeHere(projectID, userID string) bool {
	b, err := os.ReadFile(m.homeMadePath(projectID, userID))
	return err == nil && string(b) == m.paddock(projectID)
}

// settleHome makes the user's container home for the project anew when it
// was made for another paddock than the project's (Ensure, with the
// container's start lock held, before anything is put in it).
func (m *Manager) settleHome(ctx context.Context, p model.Project, userID string) error {
	cur := m.paddock(p.ID)
	was, err := os.ReadFile(m.homeMadePath(p.ID, userID))
	switch {
	case err == nil && string(was) == cur:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		// A home from before Collie made them anew on a move (or none
		// yet). One of a project that never moved was made where it is
		// (and is still there: p may be from before a start waited for
		// its image). One that moved may hold what was left in it
		// before: made anew once nothing is at work in it.
		if p.PaddockAt <= p.CreatedAt && p.Paddock == cur {
			return m.noteHomeMade(p.ID, userID, cur)
		}
		if m.available && m.inspect(ctx, Name(p.ID, userID)).running {
			return nil
		}
	case err != nil:
		return err
	}
	old, err := m.renewHome(ctx, p.ID, userID)
	for _, o := range old {
		m.removeOld(o)
	}
	return err
}

// renewHome makes the user's container home for the project anew (its
// start lock held): the container goes, the home and the inner Podman's
// storage (NestedStorage: images, containers and volumes made there) are
// put aside, and the agents' conversations are copied into a new home.
// It returns what it put aside, for the caller to delete (removeOld, or
// EmptyHomeTrash later).
func (m *Manager) renewHome(ctx context.Context, projectID, userID string) ([]string, error) {
	hl := m.homeLock(projectID, userID)
	hl.Lock()
	defer hl.Unlock()
	pd := m.paddock(projectID)
	again := func(err error) ([]string, error) {
		_ = m.noteHomeMade(projectID, userID, homeRenew)
		return nil, err
	}
	// Nothing runs with the old home meanwhile (the next start makes the
	// container anew). Only "no such container" is taken for gone.
	if m.available {
		name := Name(projectID, userID)
		if _, err := m.podman(ctx, "rm", "-f", "-t", "5", name); err != nil {
			if there, ierr := m.containerThere(ctx, name); ierr != nil || there {
				return again(fmt.Errorf("remove its container: %w", errors.Join(err, ierr)))
			}
		}
	}
	var old []string
	stamp := fmt.Sprintf("%d-%s-%s", time.Now().UnixNano(), projectID, userID)
	if nested := m.NestedStorage(projectID, userID); pathThere(nested) {
		to := filepath.Join(m.nestedTrash(), stamp)
		if err := os.MkdirAll(m.nestedTrash(), 0o700); err != nil {
			return again(err)
		}
		// Moving a folder takes writing into it (its ".."): an agent may
		// have made it read-only.
		_ = os.Chmod(nested, 0o700)
		if err := os.Rename(nested, to); err != nil {
			return again(fmt.Errorf("put its containers' storage aside: %w", err))
		}
		old = append(old, to)
	}
	home := m.HomeDir(projectID, userID)
	fi, err := os.Lstat(home)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return old, m.noteHomeMade(projectID, userID, pd)
	case err != nil:
		return old, err
	case !fi.IsDir():
		if err := os.Remove(home); err != nil {
			return old, err
		}
		return old, m.noteHomeMade(projectID, userID, pd)
	}
	if err := os.MkdirAll(m.homeTrash(), 0o700); err != nil {
		return again(err)
	}
	aside := filepath.Join(m.homeTrash(), stamp)
	// EmptyHomeTrash leaves it while the conversations are copied.
	m.renewing(aside, true)
	defer m.renewing(aside, false)
	_ = os.Chmod(home, 0o700) // (as above)
	if err := os.Rename(home, aside); err != nil {
		_, e := again(fmt.Errorf("put the old home aside: %w", err))
		return old, e
	}
	old = append(old, aside)
	if err := os.Mkdir(home, 0o700); err != nil {
		_, e := again(err)
		return old, e
	}
	if n, err := carryConversations(ctx, aside, home); err != nil {
		// What wasn't copied can't be resumed: its messages stay in
		// Collie. The old home isn't used again in any case.
		log.Printf("make the container home of %s in %s anew: %d conversation file(s) carried, then: %v", userID, projectID, n, err)
	}
	if err := m.noteHomeMade(projectID, userID, pd); err != nil {
		return old, err
	}
	// The new home holds no sign-ins: the next start puts in those of the
	// paddock the project is in (signins.go).
	m.noteSignIns(projectID, userID, noPaddock)
	return old, nil
}

func pathThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// containerThere says whether the container exists: an error when podman
// can't say.
func (m *Manager) containerThere(ctx context.Context, name string) (bool, error) {
	_, err := m.podman(ctx, "container", "inspect", "--format", "{{.Id}}", name)
	switch {
	case err == nil:
		return true, nil
	case strings.Contains(err.Error(), "no such container"):
		return false, nil
	}
	return false, err
}

// homeTrash holds old container homes until they are deleted: in the
// same folder as the homes, so that putting one aside is a rename.
// nestedTrash is the same for the inner Podman's storage.
func (m *Manager) homeTrash() string   { return filepath.Join(m.cfg.DataDir, "homes", ".trash") }
func (m *Manager) nestedTrash() string { return filepath.Join(m.nestedDir(), ".trash") }

// renewing notes an old home put aside that a renewal still copies from.
func (m *Manager) renewing(dir string, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aside == nil {
		m.aside = map[string]bool{}
	}
	if on {
		m.aside[dir] = true
	} else {
		delete(m.aside, dir)
	}
}

// EmptyHomeTrash deletes the old container homes and storage that
// renewals put aside (RenewHomes leaves them, for a move not to wait), or
// left when Collie stopped on the way: all but those still copied from.
func (m *Manager) EmptyHomeTrash() {
	for _, dir := range []string{m.homeTrash(), m.nestedTrash()} {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			m.mu.Lock()
			busy := m.aside[p]
			m.mu.Unlock()
			if !busy {
				m.removeOld(p)
			}
		}
	}
}

// removeOld deletes an old home or storage, also what the container's
// other ids own there (removeNested).
func (m *Manager) removeOld(dir string) {
	removeTree(dir)
	if pathThere(dir) {
		m.removeNested(dir)
	}
}

// removeTree deletes a folder, also where tools left folders read-only
// (Go's module cache, for one).
func removeTree(dir string) {
	if err := os.RemoveAll(dir); err == nil {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = root.Chmod(p, 0o700)
		}
		return nil
	})
	root.Close()
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("delete %s: %v", dir, err)
	}
}

var (
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// claudeKeyRe: Claude Code's folder for a working directory
	// (claudeKey).
	claudeKeyRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,255}$`)
	// carriedNameRe: the files in a Claude Code conversation's own folder.
	carriedNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	rolloutRe     = regexp.MustCompile(`^rollout-[0-9T:.-]{1,40}-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.jsonl$`)
	datePartRe    = regexp.MustCompile(`^[0-9]{2,4}$`)
)

// carriedTops are the folders of a home the conversations are in.
var carriedTops = []string{".claude/projects", ".codex/sessions", ".codex/archived_sessions"}

// carried reports whether a file of a home (rel, slash-separated) comes
// along when the home is made anew: an agent's conversation.
//
//   - Claude Code: projects/<folder>/<id>.jsonl, and in
//     projects/<folder>/<id>/ its subagents' transcripts and the long
//     tool results it put aside.
//   - Codex: sessions/<yyyy>/<mm>/<dd>/rollout-…-<id>.jsonl, and the same
//     in archived_sessions.
func carried(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) < 3 {
		return false
	}
	switch {
	case parts[0] == ".claude" && parts[1] == "projects":
		if len(parts) < 4 || !claudeKeyRe.MatchString(parts[2]) {
			return false
		}
		if len(parts) == 4 {
			id, ok := strings.CutSuffix(parts[3], ".jsonl")
			return ok && uuidRe.MatchString(id)
		}
		return len(parts) == 6 && uuidRe.MatchString(parts[3]) &&
			(parts[4] == "subagents" || parts[4] == "tool-results") && carriedNameRe.MatchString(parts[5])
	case parts[0] == ".codex" && (parts[1] == "sessions" || parts[1] == "archived_sessions"):
		if len(parts) > 6 {
			return false
		}
		for _, d := range parts[2 : len(parts)-1] {
			if !datePartRe.MatchString(d) {
				return false
			}
		}
		return rolloutRe.MatchString(parts[len(parts)-1])
	}
	return false
}

// mayHold reports whether a folder of a home (rel) may hold files carried
// says come along.
func mayHold(rel string) bool {
	parts := strings.Split(rel, "/")
	switch {
	case len(parts) >= 2 && parts[0] == ".claude" && parts[1] == "projects":
		switch len(parts) {
		case 2:
			return true
		case 3:
			return claudeKeyRe.MatchString(parts[2])
		case 4:
			return uuidRe.MatchString(parts[3])
		case 5:
			return uuidRe.MatchString(parts[3]) && (parts[4] == "subagents" || parts[4] == "tool-results")
		}
	case len(parts) >= 2 && parts[0] == ".codex" && (parts[1] == "sessions" || parts[1] == "archived_sessions"):
		if len(parts) > 5 {
			return false
		}
		for _, d := range parts[2:] {
			if !datePartRe.MatchString(d) {
				return false
			}
		}
		return true
	}
	return false
}

// carryMaxFiles and carryMaxBytes are as much as a home's conversations
// may come to (agents can make files that are mostly holes, or very
// many): what is over stays behind.
var (
	carryMaxFiles       = 20000
	carryMaxBytes int64 = 2 << 30
)

var errCarryFull = errors.New("more conversations than a home carries")

// carryConversations copies the agents' conversations (carried) from the
// home in old to the new one, and those in the sealed sessions' own homes
// there: regular files only, in folders that are folders (no link is
// followed), up to carryMaxFiles and carryMaxBytes. It returns how many
// files it copied.
func carryConversations(ctx context.Context, old, dir string) (int, error) {
	src, err := os.OpenRoot(old)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	dst, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer dst.Close()
	homes := []string{""}
	if realDir(src, sealedDir) {
		ents, _ := fs.ReadDir(src.FS(), sealedDir)
		for _, e := range ents {
			if e.IsDir() && sealedIDRe.MatchString(e.Name()) {
				homes = append(homes, sealedDir+"/"+e.Name()+"/home")
			}
		}
	}
	n, left := 0, carryMaxBytes
	var errs []error
	for _, h := range homes {
		for _, top := range carriedTops {
			base := path.Join(h, top)
			if !realDirs(src, base) {
				continue
			}
			_ = fs.WalkDir(src.FS(), base, func(p string, d fs.DirEntry, err error) error {
				if ctx.Err() != nil {
					errs = append(errs, ctx.Err())
					return fs.SkipAll
				}
				if err != nil {
					if d != nil && d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				rel := strings.TrimPrefix(strings.TrimPrefix(p, h), "/")
				if d.IsDir() {
					if !mayHold(rel) {
						return fs.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() || !carried(rel) {
					return nil
				}
				if n >= carryMaxFiles {
					errs = append(errs, errCarryFull)
					return fs.SkipAll
				}
				size, err := copyFileIn(src, dst, p, left)
				if err != nil {
					errs = append(errs, err)
					return nil
				}
				n++
				left -= size
				return nil
			})
		}
	}
	return n, errors.Join(errs...)
}

// copyFileIn copies a regular file from one root to the same name in
// another, with its times: of at most max bytes (and no more than it had
// when opened). It returns its size.
func copyFileIn(src, dst *os.Root, name string, max int64) (int64, error) {
	f, fi, err := openRegular(src, name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if fi.Size() > max {
		return 0, fmt.Errorf("%s: %w", name, errCarryFull)
	}
	if err := writeInto(dst, name, io.LimitReader(f, fi.Size())); err != nil {
		return 0, err
	}
	_ = dst.Chtimes(name, fi.ModTime(), fi.ModTime())
	return fi.Size(), nil
}

// realDir: name in root is a folder, not a link to one.
func realDir(root *os.Root, name string) bool {
	fi, err := root.Lstat(name)
	return err == nil && fi.IsDir()
}

// realDirs: name and each folder above it in root are folders, not links.
func realDirs(root *os.Root, name string) bool {
	for p := name; p != "." && p != "/" && p != ""; p = path.Dir(p) {
		if !realDir(root, p) {
			return false
		}
	}
	return true
}
