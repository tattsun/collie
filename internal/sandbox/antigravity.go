package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Antigravity (agy) keeps its Google sign-in in files of the home it runs
// in, and replaces them whole (it writes a new file and renames it over
// the old one), so a link like Codex's (codex.go) wouldn't last. The
// user's sign-in is kept in their antigravity-auth directory instead,
// which no container mounts, and copied into a container's home before
// Antigravity starts there (PrepareAntigravity), when that home doesn't
// have it yet. A Gemini API key is kept there too, and reaches only
// Antigravity, in an environment file of its own.

// The files of a Google sign-in, in the home (the token, the sign-in
// method Antigravity's ACP server uses, and which account it is).
const (
	antigravityToken = ".gemini/antigravity-cli/antigravity-oauth-token"
	antigravityState = ".gemini/antigravity-cli/cache/acp-auth-state.json"
	antigravityScope = ".config/antigravity/credential-user-scope"
	// Which of the user's sign-ins Collie last put in a home, or when they
	// signed out (antigravitySignedOut).
	antigravityMarker = ".gemini/antigravity-cli/collie-signin"
)

// A home's marker says antigravitySignedOut + when (ms) after the user
// signed out while it had a sign-in. An Antigravity still running there
// then may write the token it renews back: one written within
// antigravityLeftover of signing out goes too, rather than becoming the
// user's again.
const (
	antigravitySignedOut = "signed-out-"
	antigravityLeftover  = time.Hour
)

// antigravityLock is held while the user's sign-in is written, removed,
// or put into a home.
func (m *Manager) antigravityLock(s SignIns) *sync.Mutex {
	return m.lock(s.lockKey("antigravity-auth"))
}

var antigravityFiles = []string{antigravityToken, antigravityState, antigravityScope}

// The most of a sign-in file, or a Gemini API key, Collie reads.
const maxAntigravityFile = 1 << 20

// The ACP sign-in methods Antigravity offers that Collie uses.
const (
	AntigravityMethodGoogle = "oauth-personal"
	AntigravityMethodKey    = "gemini-api-key"
)

// AntigravityAuthDir holds the user's Antigravity sign-in (in the default
// paddock).
func (m *Manager) AntigravityAuthDir(userID string) string {
	return m.antigravityAuthDir(SignIns{User: userID})
}

// antigravityAuthDir holds the Antigravity sign-in of the sign-ins
// (signins.go).
func (m *Manager) antigravityAuthDir(s SignIns) string {
	return filepath.Join(m.signInDir(s), "antigravity-auth")
}

// AntigravityLogin is what Collie tells the user of their Antigravity
// sign-in.
type AntigravityLogin struct {
	// Kind is "google" (signed in with Google) or "apiKey" (a Gemini API
	// key).
	Kind string `json:"kind"`
	// At is when they signed in (ms).
	At int64 `json:"at"`
}

func (l AntigravityLogin) version() string { return l.Kind + "-" + strconv.FormatInt(l.At, 10) }

// AntigravityLoginOf reads the user's Antigravity sign-in; ok is false if
// they have none.
func (m *Manager) AntigravityLoginOf(userID string) (l AntigravityLogin, ok bool) {
	return m.AntigravityLoginFor(SignIns{User: userID})
}

// AntigravityLoginFor is AntigravityLoginOf for the sign-ins of a paddock.
func (m *Manager) AntigravityLoginFor(s SignIns) (l AntigravityLogin, ok bool) {
	b, err := os.ReadFile(filepath.Join(m.antigravityAuthDir(s), "login.json"))
	if err != nil || json.Unmarshal(b, &l) != nil || l.At == 0 {
		return AntigravityLogin{}, false
	}
	switch l.Kind {
	case "google":
		return l, fileNonEmpty(filepath.Join(m.antigravityAuthDir(s), "home", antigravityToken))
	case "apiKey":
		return l, m.antigravityKey(s) != ""
	}
	return AntigravityLogin{}, false
}

// antigravityEnvFile gives Antigravity the user's Gemini API key.
func (m *Manager) antigravityEnvFile(s SignIns) string {
	return filepath.Join(m.antigravityAuthDir(s), "env")
}

func (m *Manager) antigravityKey(s SignIns) string {
	return strings.TrimSpace(readEnv(m.antigravityEnvFile(s))["GEMINI_API_KEY"])
}

// writeAntigravityLogin starts the user's antigravity-auth directory over
// with a sign-in of the kind; fill writes what it holds. The caller holds
// antigravityLock.
func (m *Manager) writeAntigravityLogin(s SignIns, kind string, fill func(*os.Root) error) error {
	dir := m.antigravityAuthDir(s)
	if err := os.MkdirAll(m.signInDir(s), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(m.signInDir(s), "antigravity-auth.new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // (gone once it is the new one)
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	err = fill(root)
	if err == nil {
		b, _ := json.Marshal(AntigravityLogin{Kind: kind, At: time.Now().UnixMilli()})
		err = writeBytesInto(root, "login.json", b)
	}
	root.Close()
	if err != nil {
		return err
	}
	// The old one goes aside first (a directory can't be renamed over
	// one), and comes back if the new one can't take its place.
	old := tmp + ".old"
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.Rename(old, dir)
		return err
	}
	return os.RemoveAll(old)
}

// SaveAntigravityKey makes a Gemini API key the user's Antigravity
// sign-in, for all of their projects.
func (m *Manager) SaveAntigravityKey(userID, key string) error {
	return m.SaveAntigravityKeyFor(SignIns{User: userID}, key)
}

// SaveAntigravityKeyFor is SaveAntigravityKey for the sign-ins of a
// paddock: for all of the user's projects there.
func (m *Manager) SaveAntigravityKeyFor(s SignIns, key string) error {
	if key == "" || strings.ContainsAny(key, "\r\n\"'\\ \t") {
		return errors.New("not an API key")
	}
	l := m.antigravityLock(s)
	l.Lock()
	defer l.Unlock()
	return m.writeAntigravityLogin(s, "apiKey", func(root *os.Root) error {
		return writeBytesInto(root, "env", []byte("GEMINI_API_KEY="+key+"\n"))
	})
}

// AdoptAntigravitySignIn makes the Google sign-in that Antigravity wrote
// into the user's home for the project (`agy acp --login`, no earlier
// than since) theirs, for all of their projects in its paddock. In a
// Home where Antigravity doesn't run (antigravityShut), what it wrote
// there goes, taken or not: its agents could run Antigravity with it
// themselves, and search from Google's servers.
func (m *Manager) AdoptAntigravitySignIn(projectID, userID string, since time.Time) error {
	home, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if err != nil {
		return err
	}
	defer home.Close()
	defer m.endAntigravityLogin(projectID, userID)
	if m.antigravityShut(projectID) {
		defer removeAntigravity(home)
	}
	return m.withSignIns(home, projectID, userID, func(s SignIns) error {
		l := m.antigravityLock(s)
		l.Lock()
		defer l.Unlock()
		f, fi, err := openRegular(home, antigravityToken)
		if err != nil {
			return errors.New("Antigravity wrote no sign-in")
		}
		f.Close()
		if fi.Size() == 0 || fi.ModTime().Before(since.Add(-2*time.Second)) {
			return errors.New("Antigravity wrote no new sign-in")
		}
		return m.adoptAntigravity(home, s)
	})
}

// adoptAntigravity copies the Google sign-in in a container home into the
// antigravity-auth directory of the sign-ins.
func (m *Manager) adoptAntigravity(home *os.Root, s SignIns) error {
	files := map[string][]byte{}
	for _, name := range antigravityFiles {
		b, err := readRegular(home, name, maxAntigravityFile)
		if err == nil && len(b) > 0 {
			files[name] = b
		}
	}
	if len(files[antigravityToken]) == 0 {
		return errors.New("Antigravity wrote no sign-in")
	}
	if strings.Contains(string(files[antigravityState]), AntigravityMethodKey) {
		// Left from a key: placing it writes the method for Google.
		delete(files, antigravityState)
	}
	return m.writeAntigravityLogin(s, "google", func(root *os.Root) error {
		for name, b := range files {
			if err := writeBytesInto(root, path.Join("home", name), b); err != nil {
				return err
			}
		}
		return nil
	})
}

// AntigravityLogout removes the user's Antigravity sign-in, and the ones
// in all of their containers' homes (a terminal's, and the sealed
// sessions' own homes there, too): signed out of all of their projects at
// once.
func (m *Manager) AntigravityLogout(userID string) error {
	return m.AntigravityLogoutFor(SignIns{User: userID})
}

// AntigravityLogoutFor removes the Antigravity sign-in of the sign-ins, and
// the ones in the user's container homes for the projects of that paddock
// (another paddock's hold its own).
func (m *Manager) AntigravityLogoutFor(s SignIns) error {
	l := m.antigravityLock(s)
	l.Lock()
	defer l.Unlock()
	if err := os.RemoveAll(m.antigravityAuthDir(s)); err != nil {
		return err
	}
	now := time.Now()
	homes, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "homes", "*", s.User))
	for _, h := range homes {
		if m.paddock(filepath.Base(filepath.Dir(h))) != s.Paddock {
			continue
		}
		root, err := os.OpenRoot(h)
		if err != nil {
			continue
		}
		clearAntigravity(root, now)
		clearSealedAntigravity(root, now)
		root.Close()
	}
	return nil
}

// antigravityShut reports whether Antigravity doesn't run in the project:
// a walled Home without the internet (policyWith's "walled"), whose
// sign-in for the paddock is only made there.
func (m *Manager) antigravityShut(projectID string) bool {
	return m.isWalled(projectID) && !m.isOpen(projectID)
}

// removeAntigravity removes a Google sign-in, and Collie's marker, from a
// container home where Antigravity doesn't run (antigravityShut).
func removeAntigravity(home *os.Root) {
	for _, name := range append(antigravityFiles, antigravityMarker) {
		if err := home.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("antigravity sign-in in a Home it doesn't run in: %s: %v", name, err)
		}
	}
}

// antigravitySigningIn is how long a sign-in in a Home where Antigravity
// doesn't run is left there at most, while it is being made
// (ReadyAntigravityLogin), for AdoptAntigravitySignIn: longer than signing
// in may take (server: agyLoginTTL).
const antigravitySigningIn = 20 * time.Minute

// agyLogins are the homes (project/user) where Antigravity is being
// signed in now, since when.
var (
	agyLoginsMu sync.Mutex
	agyLogins   = map[string]time.Time{}
)

// ReadyAntigravityLogin readies the user's container home for the project
// for `agy acp --login` there: from now until AdoptAntigravitySignIn or
// EndAntigravityLogin (or antigravitySigningIn), what it writes stays,
// also where Antigravity doesn't run. Its folders become real ones, not
// links: through a link to outside the home, the token would be where
// Collie can neither take it in nor remove it, but an agent there could
// use it.
func (m *Manager) ReadyAntigravityLogin(projectID, userID string) error {
	l := m.homeLock(projectID, userID)
	l.Lock()
	defer l.Unlock()
	home, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if err != nil {
		return err
	}
	defer home.Close()
	for _, d := range []string{".gemini", filepath.Dir(antigravityToken), filepath.Dir(antigravityState), filepath.Dir(antigravityScope)} {
		if fi, err := home.Lstat(d); err == nil && !fi.IsDir() {
			if err := home.Remove(d); err != nil {
				return err
			}
		}
		// (Which account it is, the scope, isn't secret: through a link
		// on .config, it may go where it goes.)
		if err := home.MkdirAll(d, 0o700); err != nil && d != filepath.Dir(antigravityScope) {
			return err
		}
	}
	for _, f := range append(antigravityFiles, antigravityMarker) {
		if fi, err := home.Lstat(f); err == nil && !fi.Mode().IsRegular() {
			if err := home.RemoveAll(f); err != nil {
				return err
			}
		}
	}
	if m.antigravityShut(projectID) {
		removeAntigravity(home) // (one left from before: not this one's)
	}
	agyLoginsMu.Lock()
	agyLogins[projectID+"/"+userID] = time.Now()
	agyLoginsMu.Unlock()
	return nil
}

// EndAntigravityLogin ends signing Antigravity in in the user's container
// home for the project, gone through or not: in a Home where Antigravity
// doesn't run, what it wrote there goes.
func (m *Manager) EndAntigravityLogin(projectID, userID string) {
	m.endAntigravityLogin(projectID, userID)
	if !m.antigravityShut(projectID) {
		return
	}
	l := m.homeLock(projectID, userID)
	l.Lock()
	defer l.Unlock()
	if home, err := os.OpenRoot(m.HomeDir(projectID, userID)); err == nil {
		removeAntigravity(home)
		home.Close()
	}
}

func (m *Manager) endAntigravityLogin(projectID, userID string) {
	agyLoginsMu.Lock()
	delete(agyLogins, projectID+"/"+userID)
	agyLoginsMu.Unlock()
}

// antigravitySigningInNow says whether Antigravity is being signed in in
// the user's container home for the project.
func antigravitySigningInNow(projectID, userID string) bool {
	agyLoginsMu.Lock()
	defer agyLoginsMu.Unlock()
	at, ok := agyLogins[projectID+"/"+userID]
	return ok && time.Since(at) < antigravitySigningIn
}

// clearAntigravity removes a Google sign-in from a container home, and
// marks it signed out at out, if it had one or Collie's marker. It says
// how many of its files it couldn't remove.
func clearAntigravity(home *os.Root, out time.Time) int {
	had, n := false, 0
	for _, name := range append(antigravityFiles, antigravityMarker) {
		openPath(home, filepath.Dir(name))
		if _, err := home.Lstat(name); err == nil {
			had = true
		}
		if err := wipeFile(home, name); err != nil {
			log.Printf("antigravity sign-out: %s: %v", name, err)
			if name != antigravityMarker {
				n++
			}
		}
	}
	if had {
		if err := writeBytesInto(home, antigravityMarker, []byte(antigravitySignedOut+strconv.FormatInt(out.UnixMilli(), 10))); err != nil {
			log.Printf("antigravity sign-out: %v", err)
		}
	}
	return n
}

// signedOutAt reads a home's marker for when the user signed out.
func signedOutAt(marker string) (time.Time, bool) {
	ms, ok := strings.CutPrefix(marker, antigravitySignedOut)
	if !ok {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	return time.UnixMilli(n), true
}

// AntigravityElsewise reports whether the environment files all of the
// user's containers get (global or personal) give Gemini an API key.
func (m *Manager) AntigravityElsewise(userID string) bool {
	return m.AntigravityElsewiseFor(SignIns{User: userID})
}

// AntigravityElsewiseFor is AntigravityElsewise for the user's agents in a
// paddock: the variables they set for it count too (GEMINI_API_KEY of My
// environment is an agent's key, which reaches in).
func (m *Manager) AntigravityElsewiseFor(s SignIns) bool {
	envs := []string{m.SharedEnvPath(), m.UserEnvPath(s.User)}
	if s.Paddock != "" {
		envs = append(envs, m.PaddockEnvPath(s.User, s.Paddock))
	}
	for _, f := range envs {
		if f == "" {
			continue
		}
		if strings.TrimSpace(strings.Trim(strings.TrimSpace(readEnv(f)["GEMINI_API_KEY"]), `"'`)) != "" {
			return true
		}
	}
	return false
}

// AntigravityStart is how an Antigravity agent is to start for a user.
type AntigravityStart struct {
	// EnvFiles go to its podman exec after the user's own (the Gemini API
	// key Collie keeps).
	EnvFiles []string
	// AuthMethod is the ACP sign-in method to ask for ("": the one its
	// home says).
	AuthMethod string
	// At is the sign-in's (AntigravityLogin.At; 0: none).
	At int64
	// Adopted: the sign-in is one made in a terminal there, which just
	// became the user's.
	Adopted bool
}

// SignInsAreCopies says that the users' sign-ins on this server are copies,
// kept the same as another server's: a Google sign-in made in a terminal
// here then stays with the home it was made in, rather than becoming the
// user's (where the next copy would remove it).
func (m *Manager) SignInsAreCopies() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.signInCopies = true
}

func (m *Manager) adoptsSignIns() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.signInCopies
}

// PrepareAntigravity readies the user's container home for the project
// for the next Antigravity start: their sign-in, unless it has that one
// already (Antigravity renews the token there), or none if they signed
// out. A Google sign-in made in a terminal there, while they had none,
// becomes theirs for all of their projects.
func (m *Manager) PrepareAntigravity(projectID, userID string) (AntigravityStart, error) {
	dir := m.HomeDir(projectID, userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return AntigravityStart{}, err
	}
	home, err := os.OpenRoot(dir)
	if err != nil {
		return AntigravityStart{}, err
	}
	defer home.Close()
	// Before a sign-in found there may become the user's (signins.go).
	var st AntigravityStart
	if err := m.withSignIns(home, projectID, userID, func(s SignIns) error {
		var err error
		st, err = m.prepareAntigravity(home, s)
		return err
	}); err != nil {
		return AntigravityStart{}, err
	}
	return st, nil
}

// prepareAntigravity is PrepareAntigravity in a container home settled
// for the sign-ins s (withSignIns).
func (m *Manager) prepareAntigravity(home *os.Root, s SignIns) (AntigravityStart, error) {
	userID := s.User
	l := m.antigravityLock(s)
	l.Lock()
	defer l.Unlock()
	login, ok := m.AntigravityLoginFor(s)
	marker, _ := readRegular(home, antigravityMarker, 200)
	placed := strings.TrimSpace(string(marker))
	outAt, out := signedOutAt(placed)
	adopted := false
	if !ok && (placed == "" || out) {
		if fi, err := home.Lstat(antigravityToken); err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
			switch {
			case out && !fi.ModTime().After(outAt.Add(antigravityLeftover)):
				clearAntigravity(home, outAt) // renewed by one running then
			case m.adoptsSignIns():
				if err := m.adoptAntigravity(home, s); err != nil {
					log.Printf("antigravity sign-in of %s: %v", userID, err)
				}
				login, ok = m.AntigravityLoginFor(s)
				adopted = ok
			}
		}
	}
	switch {
	case ok && placed != login.version():
		if err := m.placeAntigravity(home, s, login); err != nil {
			return AntigravityStart{}, fmt.Errorf("copy the Antigravity sign-in: %w", err)
		}
	case !ok && placed != "" && !out:
		clearAntigravity(home, time.Now())
	}
	var st AntigravityStart
	switch {
	case ok && login.Kind == "apiKey":
		st = AntigravityStart{EnvFiles: []string{m.antigravityEnvFile(s)}, AuthMethod: AntigravityMethodKey}
	case !ok && m.AntigravityElsewiseFor(s):
		st.AuthMethod = AntigravityMethodKey
	}
	if ok {
		st.At = login.At
	}
	st.Adopted = adopted
	return st, nil
}

// prepareAntigravityIn readies a sealed session's own home (home) for
// Antigravity, as PrepareAntigravity does a container home: the user's
// sign-in, unless it has that one already (Antigravity renews the token
// there), or none once they signed out. A sign-in found there never
// becomes the user's: no one signs in there, and its agent may have put
// it there.
func (m *Manager) prepareAntigravityIn(home *os.Root, s SignIns) error {
	l := m.antigravityLock(s)
	l.Lock()
	defer l.Unlock()
	login, ok := m.AntigravityLoginFor(s)
	if !ok {
		clearAntigravity(home, time.Now())
		return nil
	}
	marker, _ := readRegular(home, antigravityMarker, 200)
	if strings.TrimSpace(string(marker)) == login.version() {
		return nil
	}
	return m.placeAntigravity(home, s, login)
}

// clearSealedAntigravity removes the sign-ins in the sealed sessions'
// own homes in a container home (sealedDir), as clearAntigravity does.
func clearSealedAntigravity(home *os.Root, out time.Time) {
	ents, err := fs.ReadDir(home.FS(), sealedDir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() || !sealedIDRe.MatchString(e.Name()) {
			continue
		}
		own, err := home.OpenRoot(sealedDir + "/" + e.Name() + "/home")
		if err != nil {
			continue
		}
		clearAntigravity(own, out)
		own.Close()
	}
}

// placeAntigravity puts the sign-in into a container home.
func (m *Manager) placeAntigravity(home *os.Root, s SignIns, login AntigravityLogin) error {
	src, err := os.OpenRoot(m.antigravityAuthDir(s))
	if err != nil {
		return err
	}
	defer src.Close()
	method := AntigravityMethodKey
	for _, name := range antigravityFiles {
		var b []byte
		if login.Kind == "google" {
			b, _ = readRegular(src, path.Join("home", name), maxAntigravityFile)
		}
		if name == antigravityState {
			if login.Kind == "google" {
				method = AntigravityMethodGoogle
			}
			if len(b) == 0 {
				b, _ = json.Marshal(map[string]string{"methodId": method})
			}
		}
		if len(b) == 0 {
			if err := home.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		if err := writeBytesInto(home, name, b); err != nil {
			return err
		}
	}
	return writeBytesInto(home, antigravityMarker, []byte(login.version()))
}

// AntigravitySecrets is the Gemini API key Collie keeps for the user, for
// masking what their agents write.
func (m *Manager) AntigravitySecrets(userID string) [][2]string {
	return m.AntigravitySecretsFor(SignIns{User: userID})
}

// AntigravitySecretsFor is AntigravitySecrets for the sign-ins of a
// paddock.
func (m *Manager) AntigravitySecretsFor(s SignIns) [][2]string {
	if k := m.antigravityKey(s); k != "" {
		return [][2]string{{"GEMINI_API_KEY", k}}
	}
	return nil
}
