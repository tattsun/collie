package sandbox

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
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
func (m *Manager) dropHomeSignIns(projectID, userID string) {
	l := m.homeLock(projectID, userID)
	l.Lock()
	defer l.Unlock()
	root, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if err != nil {
		return
	}
	defer root.Close()
	dropAll(root, time.Now())
	m.noteSignIns(projectID, userID, noPaddock)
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
// sessions' own homes.
func dropAll(home *os.Root, now time.Time) {
	dropSignIns(home, now)
	if ents, err := fs.ReadDir(home.FS(), sealedDir); err == nil {
		for _, e := range ents {
			if !e.IsDir() || !sealedIDRe.MatchString(e.Name()) {
				continue
			}
			if own, err := home.OpenRoot(sealedDir + "/" + e.Name() + "/home"); err == nil {
				dropSignIns(own, now)
				own.Close()
			}
		}
	}
}

// dropSignIns removes the sign-ins in a home: the agents', and the GitHub
// logins gh and git keep there (which Collie never checked, and which
// they would take where no connection is used). Links to the agents'
// sign-ins directories stay: they point to those of the project's
// paddock, wherever the home is mounted.
func dropSignIns(home *os.Root, now time.Time) {
	for _, name := range []string{".config/gh/hosts.yml", ".git-credentials"} {
		if err := home.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("drop sign-ins: %s: %v", name, err)
		}
	}
	for _, name := range []string{".codex/auth.json", openCodeAuthName} {
		if fi, err := home.Lstat(name); err == nil && fi.Mode()&fs.ModeSymlink == 0 {
			if err := home.RemoveAll(name); err != nil {
				log.Printf("drop sign-ins: %s: %v", name, err)
			}
		}
	}
	// OpenCode's copy in a home whose container predates the mount (and
	// below the mount point in one that has it: Collie writes it either
	// way).
	if err := home.RemoveAll(openCodeCopy); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("drop sign-ins: %s: %v", openCodeCopy, err)
	}
	clearAntigravity(home, now)
}
