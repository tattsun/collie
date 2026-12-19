package sandbox

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The agents' own sign-ins (Codex's login, OpenCode's credentials,
// Antigravity's sign-in) are kept for each paddock. A user's own, in
// their folder, are those of the default paddock, as they always were.
// Each other paddock has its own, in the user's folder for it, and only
// their containers there see them. So an agent in one paddock can't change
// the login another paddock's agents use (making them work for an account
// it picked), and can't put there what they would run: OpenCode loads an
// organization's configuration, its MCP servers and plugins included,
// from the address of a "wellknown" sign-in, each time it starts.
//
// Nothing is copied from one paddock's to another's. A ChatGPT sign-in
// renews its refresh token as Codex uses it, and the old one stops
// working: each copy's renewal would sign the others out. A user signs
// each agent in once in each paddock where they use it.

// SignIns says whose sign-ins: a user's, in a paddock ("" the default
// one).
type SignIns struct {
	User    string
	Paddock string
}

// SignInsOf are the sign-ins the user's agents in the project use: those
// of the project's paddock.
func (m *Manager) SignInsOf(projectID, userID string) SignIns {
	return SignIns{User: userID, Paddock: m.paddock(projectID)}
}

// AllSignIns are all of the user's sign-ins: their own, and those for each
// paddock they have any for. For masking: what a container home kept from
// where its project was before may show them.
func (m *Manager) AllSignIns(userID string) []SignIns {
	out := []SignIns{{User: userID}}
	ents, _ := os.ReadDir(filepath.Join(m.UserDir(userID), "paddocks"))
	for _, e := range ents {
		if e.IsDir() && paddockIDRe.MatchString(e.Name()) {
			out = append(out, SignIns{User: userID, Paddock: e.Name()})
		}
	}
	return out
}

// signInDir holds the sign-ins: the user's folder, or theirs for the
// paddock. Those of a paddock Collie can't place go to a folder that is
// no paddock's.
func (m *Manager) signInDir(s SignIns) string {
	if s.Paddock == "" {
		return m.UserDir(s.User)
	}
	if d := m.paddockDir(s.User, s.Paddock); d != "" {
		return d
	}
	return filepath.Join(m.UserDir(s.User), "paddocks", "unknown")
}

// lockKey names a lock for the sign-ins (with what kind).
func (s SignIns) lockKey(kind string) string { return kind + ":" + s.User + "/" + s.Paddock }

// errUnknownPaddock: the project's paddock isn't one Collie can place (it
// was deleted while the project started, say). Its containers get no
// sign-ins then, not even a folder for them.
var errUnknownPaddock = errors.New("the project's paddock isn't known (any more): try again")

// checkSignIns refuses sign-ins of a paddock Collie can't place.
func (m *Manager) checkSignIns(s SignIns) error {
	if s.Paddock != "" && m.paddockDir(s.User, s.Paddock) == "" {
		return errUnknownPaddock
	}
	return nil
}

// homeLock is held while a container home's sign-ins are readied (settle,
// then link, copy or take in) and while a move drops them, so that the one
// can't come between the other's steps.
func (m *Manager) homeLock(projectID, userID string) *sync.Mutex {
	return m.lock("sign-ins:" + projectID + "/" + userID)
}

// noPaddock is a note that no paddock matches: the next settle drops the
// home's sign-ins.
const noPaddock = "-"

// DropSignIns removes the sign-ins from the project's container homes, for
// a move to another paddock: what is there is the old paddock's (or what
// its agents left). The containers have stopped (one that didn't is made
// anew, and the sign-ins dropped again then: dropAfterRemove): the next
// start links or copies in those of the paddock it is in now.
func (m *Manager) DropSignIns(projectID string) {
	m.dropPaddockCopies(projectID) // (its old paddock's secrets)
	homes, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "homes", projectID, "*"))
	for _, h := range homes {
		m.dropHomeSignIns(projectID, filepath.Base(h))
	}
}

// dropHomeSignIns removes the sign-ins from the user's container home for
// the project (and its sealed sessions' homes), whatever paddock it was
// readied for, and notes it readied for none.
func (m *Manager) dropHomeSignIns(projectID, userID string) int {
	l := m.homeLock(projectID, userID)
	l.Lock()
	defer l.Unlock()
	root, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if err != nil {
		return 0
	}
	defer root.Close()
	n := dropAll(root, time.Now())
	m.noteSignIns(projectID, userID, noPaddock)
	return n
}

// homeSignInsPath keeps which paddock's sign-ins the user's container home
// for the project was last readied with: outside the home, where its
// agents can't write it.
func (m *Manager) homeSignInsPath(projectID, userID string) string {
	return filepath.Join(m.UserDir(userID), "home-sign-ins", projectID)
}

func (m *Manager) noteSignIns(projectID, userID, pd string) {
	path := m.homeSignInsPath(projectID, userID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Printf("sign-ins of %s in %s: %v", userID, projectID, err)
		return
	}
	if err := os.WriteFile(path, []byte(pd), 0o600); err != nil {
		log.Printf("sign-ins of %s in %s: %v", userID, projectID, err)
	}
}

// errMovedMeanwhile: the project moved to another paddock while its
// container home was readied with the old one's sign-ins.
var errMovedMeanwhile = errors.New("the project moved to another paddock while its container was readied: try again")

// withSignIns readies sign-ins in a container home (root): it settles the
// home for the project's paddock (settleSignIns) and runs f with that
// paddock's sign-ins, holding the home's lock. Every step uses the paddock
// read once, here. If the project moved meanwhile, what f put there is
// dropped again (and the next start settles it anew), and it fails with
// errMovedMeanwhile: what f made for the start (Antigravity's key file)
// is of the old paddock.
func (m *Manager) withSignIns(home *os.Root, projectID, userID string, f func(SignIns) error) error {
	l := m.homeLock(projectID, userID)
	l.Lock()
	defer l.Unlock()
	s, err := m.settleSignIns(home, projectID, userID)
	if err != nil {
		return err
	}
	err = f(s)
	if m.paddock(projectID) != s.Paddock {
		dropAll(home, time.Now())
		m.noteSignIns(projectID, userID, noPaddock)
		return errMovedMeanwhile
	}
	return err
}

// settleSignIns makes sure a container home (root) holds no sign-ins of
// another paddock than the project's: once it moved, what an agent left
// in the home (a login Codex wrote in place of its link, OpenCode's file,
// Antigravity's token) would otherwise be taken in as the user's sign-in
// where it is now. It runs before anything is taken in from the home, with
// homeLock held, and says whose sign-ins the home is readied for now. A
// home with no note is of the default paddock (as all were before
// paddocks had sign-ins of their own).
func (m *Manager) settleSignIns(home *os.Root, projectID, userID string) (SignIns, error) {
	s := m.SignInsOf(projectID, userID)
	if err := m.checkSignIns(s); err != nil {
		return s, err
	}
	was, err := os.ReadFile(m.homeSignInsPath(projectID, userID))
	if err == nil && string(was) == s.Paddock || errors.Is(err, fs.ErrNotExist) && s.Paddock == "" {
		return s, nil
	}
	dropAll(home, time.Now())
	m.noteSignIns(projectID, userID, s.Paddock)
	return s, nil
}

// dropAll removes the sign-ins in a container home and in its sealed
// sessions' own homes, and says how many it couldn't remove.
func dropAll(home *os.Root, now time.Time) int {
	n := dropSignIns(home, now)
	if ents, err := fs.ReadDir(home.FS(), sealedDir); err == nil {
		for _, e := range ents {
			if !e.IsDir() || !sealedIDRe.MatchString(e.Name()) {
				continue
			}
			if own, err := home.OpenRoot(sealedDir + "/" + e.Name() + "/home"); err == nil {
				n += dropSignIns(own, now)
				own.Close()
			}
		}
	}
	return n
}

// signInFiles are the sign-ins agents and tools keep in a home themselves:
// GitHub's logins of gh and git (which Collie never checked, and which
// they would take where no connection is used), and Claude Code's and
// Codex's own logins and MCP servers' OAuth tokens (a login made in a
// terminal there; an account's token comes in the environment instead).
var signInFiles = []string{".config/gh/hosts.yml", ".git-credentials", ".claude/.credentials.json", ".codex/.credentials.json"}

// dropSignIns removes the sign-ins in a home: the agents', and the logins
// tools keep there (signInFiles), and says how many it couldn't remove.
// Links to the agents' sign-ins directories stay: they point to those of
// the project's paddock, wherever the home is mounted.
func dropSignIns(home *os.Root, now time.Time) int {
	n := 0
	for _, name := range signInFiles {
		if err := wipeFile(home, name); err != nil {
			log.Printf("drop sign-ins: %s: %v", name, err)
			n++
		}
	}
	for _, name := range []string{".codex/auth.json", openCodeAuthName} {
		if fi, err := home.Lstat(name); err == nil && fi.Mode()&fs.ModeSymlink == 0 {
			if err := wipeFile(home, name); err != nil {
				log.Printf("drop sign-ins: %s: %v", name, err)
				n++
			}
		}
	}
	// What Collie kept aside of OpenCode's credentials (linkOpenCodeAuth).
	if ents, err := fs.ReadDir(home.FS(), filepath.Dir(openCodeAuthName)); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), filepath.Base(openCodeAuthName)+".collie-unmerged-") {
				if err := wipeFile(home, filepath.Dir(openCodeAuthName)+"/"+e.Name()); err != nil {
					log.Printf("drop sign-ins: %s: %v", e.Name(), err)
					n++
				}
			}
		}
	}
	// OpenCode's copy in a home whose container predates the mount (and
	// below the mount point in one that has it: Collie writes it either
	// way).
	if err := wipeFile(home, openCodeCopy); err != nil {
		log.Printf("drop sign-ins: %s: %v", openCodeCopy, err)
		n++
	}
	n += clearAntigravity(home, now)
	return n
}

// wipeFile removes a sign-in from a home (nothing there is no error). A
// regular file is emptied first: another name for it (a hard link an agent
// made, in its memory say) would otherwise keep the sign-in after this
// name is gone. The folders on its way are made searchable and writable
// first, where an agent took that away; never through a link to outside
// the home (the Root refuses that). What is emptied is the file looked at,
// not one a link put in its place meanwhile leads to.
func wipeFile(home *os.Root, name string) error {
	openPath(home, filepath.Dir(name))
	fi, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode().IsRegular() {
		if fi.Mode().Perm()&0o200 == 0 {
			_ = home.Chmod(name, fi.Mode().Perm()|0o200)
		}
		if f, err := home.OpenFile(name, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			if st, err := f.Stat(); err == nil && os.SameFile(fi, st) {
				_ = f.Truncate(0)
			}
			f.Close()
		}
	}
	err = home.RemoveAll(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// openPath makes each folder from the home down to dir searchable and
// writable by its owner, where that was taken away. It stops at a link:
// the Root keeps what one leads to within the home.
func openPath(home *os.Root, dir string) {
	if dir == "." || dir == "" {
		return
	}
	p := ""
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		p = path.Join(p, part)
		fi, err := home.Lstat(p)
		if err != nil || !fi.IsDir() {
			return
		}
		if fi.Mode().Perm()&0o700 != 0o700 {
			_ = home.Chmod(p, fi.Mode().Perm()|0o700)
		}
	}
}
