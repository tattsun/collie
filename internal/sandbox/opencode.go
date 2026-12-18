package sandbox

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// OpenCode keeps what its model providers take (API keys, sign-ins) in
// ~/.local/share/opencode/auth.json, and nothing else there is shared:
// like Codex's login (codex.go), that file links to the user's
// opencode-auth directory, mounted into all of their containers, so that a
// provider added in any of them (`opencode auth login`, or Account) works
// in all. OpenCode writes through the link.

// Where a container sees the user's OpenCode credentials directory, and
// what its auth.json links to.
const (
	openCodeAuthMount = Home + "/.opencode-auth"
	openCodeAuthLink  = openCodeAuthMount + "/auth.json"
	openCodeAuthName  = ".local/share/opencode/auth.json"
)

// The most of an OpenCode credentials file Collie reads.
const maxOpenCodeAuth = 1 << 20

// OpenCodeAuthDir holds the user's OpenCode credentials (auth.json),
// mounted into all of their containers in the default paddock.
func (m *Manager) OpenCodeAuthDir(userID string) string {
	return m.openCodeAuthDir(SignIns{User: userID})
}

// openCodeAuthDir holds the OpenCode credentials of the sign-ins
// (signins.go), mounted into the user's containers in that paddock.
func (m *Manager) openCodeAuthDir(s SignIns) string {
	return filepath.Join(m.signInDir(s), "opencode-auth")
}

// OpenCodeProvider is a model provider OpenCode has credentials for: its
// ID (anthropic, openai…, or the URL of an organization's own) and how
// (api: a key; oauth: signed in; wellknown: an organization's).
type OpenCodeProvider struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// OpenCodeAuth is what Collie tells the user of their OpenCode
// credentials: never the keys or tokens themselves.
type OpenCodeAuth struct {
	Providers []OpenCodeProvider `json:"providers"`
	// At is when the credentials were last written (ms; 0: never).
	At int64 `json:"at,omitempty"`
}

// OpenCodeAuthOf reads which providers the user's OpenCode has
// credentials for.
func (m *Manager) OpenCodeAuthOf(userID string) OpenCodeAuth {
	return m.OpenCodeAuthFor(SignIns{User: userID})
}

// OpenCodeAuthFor is OpenCodeAuthOf for the sign-ins of a paddock.
func (m *Manager) OpenCodeAuthFor(s SignIns) OpenCodeAuth {
	all, at := m.readOpenCodeAuth(s)
	a := OpenCodeAuth{Providers: []OpenCodeProvider{}, At: at}
	for id, raw := range all {
		var v struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &v)
		a.Providers = append(a.Providers, OpenCodeProvider{ID: clipText(id, 200), Type: clipText(v.Type, 20)})
	}
	sort.Slice(a.Providers, func(i, j int) bool { return a.Providers[i].ID < a.Providers[j].ID })
	return a
}

// OpenCodeAuthAt is when the user's OpenCode credentials were last
// written (ms; 0: they have none).
func (m *Manager) OpenCodeAuthAt(userID string) int64 {
	_, at := m.readOpenCodeAuth(SignIns{User: userID})
	return at
}

// readOpenCodeAuth reads the user's credentials file: the agents write
// it, so through os.Root, a regular file, bounded.
func (m *Manager) readOpenCodeAuth(s SignIns) (map[string]json.RawMessage, int64) {
	root, err := os.OpenRoot(m.openCodeAuthDir(s))
	if err != nil {
		return map[string]json.RawMessage{}, 0
	}
	defer root.Close()
	all, mod, err := readOpenCodeFile(root, "auth.json")
	if err != nil || mod.IsZero() {
		return map[string]json.RawMessage{}, 0
	}
	return all, mod.UnixMilli()
}

// errOpenCodeUnread: a credentials file is there, but Collie can't read
// it (too large, or not JSON: OpenCode may be writing it right then).
var errOpenCodeUnread = errors.New("OpenCode's credentials file can't be read")

// readOpenCodeFile reads a credentials file. There is none (a zero time)
// if nothing is there, or something that isn't a regular file (a link,
// say: not OpenCode's, and never followed).
func readOpenCodeFile(root *os.Root, name string) (map[string]json.RawMessage, time.Time, error) {
	none := map[string]json.RawMessage{}
	if fi, err := root.Lstat(name); errors.Is(err, fs.ErrNotExist) || (err == nil && !fi.Mode().IsRegular()) {
		return none, time.Time{}, nil
	}
	f, fi, err := openRegular(root, name)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("%w: %v", errOpenCodeUnread, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxOpenCodeAuth+1))
	if err != nil || len(b) > maxOpenCodeAuth {
		return nil, time.Time{}, errOpenCodeUnread
	}
	all := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(b)) > 0 && json.Unmarshal(b, &all) != nil {
		return nil, time.Time{}, errOpenCodeUnread
	}
	if all == nil {
		all = none // (null)
	}
	return all, fi.ModTime(), nil
}

// readOpenCodeSettled is readOpenCodeFile for the user's own file, which
// OpenCode may be writing right then: it tries again before it gives up.
func readOpenCodeSettled(root *os.Root, name string) (map[string]json.RawMessage, time.Time, error) {
	for i := 0; ; i++ {
		all, mod, err := readOpenCodeFile(root, name)
		if err == nil || i == 4 {
			return all, mod, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// openCodeProviderRe: the provider IDs Account takes (OpenCode's own are
// models.dev's: anthropic, openai, google, openrouter…).
var openCodeProviderRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidOpenCodeProvider reports whether id may name a provider to save a
// key for.
func ValidOpenCodeProvider(id string) bool { return openCodeProviderRe.MatchString(id) }

// SaveOpenCodeKey gives the user's OpenCode an API key for the provider,
// as `opencode auth login` writes it, in all of their projects.
func (m *Manager) SaveOpenCodeKey(userID, provider, key string) error {
	return m.SaveOpenCodeKeyFor(SignIns{User: userID}, provider, key)
}

// SaveOpenCodeKeyFor is SaveOpenCodeKey for the sign-ins of a paddock: in
// all of the user's projects there.
func (m *Manager) SaveOpenCodeKeyFor(s SignIns, provider, key string) error {
	if !ValidOpenCodeProvider(provider) {
		return errors.New("not a provider ID")
	}
	b, _ := json.Marshal(map[string]string{"type": "api", "key": key})
	return m.editOpenCodeAuth(s, func(st *openCodeState, now int64) {
		st.set(provider+"/", nil, now)
		st.set(provider, b, now)
	})
}

// RemoveOpenCodeProvider removes the user's OpenCode credentials for the
// provider, in all of their projects.
func (m *Manager) RemoveOpenCodeProvider(userID, provider string) error {
	return m.RemoveOpenCodeProviderFor(SignIns{User: userID}, provider)
}

// RemoveOpenCodeProviderFor is RemoveOpenCodeProvider for the sign-ins of a
// paddock.
func (m *Manager) RemoveOpenCodeProviderFor(s SignIns, provider string) error {
	return m.editOpenCodeAuth(s, func(st *openCodeState, now int64) {
		id := strings.TrimRight(provider, "/")
		for _, x := range []string{provider, id, id + "/"} {
			st.set(x, nil, now)
		}
	})
}

// editOpenCodeAuth changes the user's credentials from Account.
func (m *Manager) editOpenCodeAuth(s SignIns, edit func(st *openCodeState, now int64)) error {
	l := m.openCodeLock(s)
	l.Lock()
	defer l.Unlock()
	return m.changeOpenCodeAuth(s, func(st *openCodeState) { edit(st, time.Now().UnixMilli()) })
}

// openCodeLock is held while the credentials are read to be written
// (Account or a paddock's page, and merging a container's in).
func (m *Manager) openCodeLock(s SignIns) *sync.Mutex { return m.lock(s.lockKey("opencode-auth")) }

// openCodeEntry is when a provider's entry in the user's credentials was
// written (or removed), as far as Collie can tell. They are kept outside
// the directory the containers mount (opencode-entries.json), so that a
// file merged in later takes only what is newer than the user's entry
// (adoptOpenCodeAuth), and doesn't bring back a provider they removed.
type openCodeEntry struct {
	At  int64  `json:"at"`            // ms
	Sum string `json:"sum,omitempty"` // of the entry ("": none)
}

func openCodeSum(raw json.RawMessage) string {
	if raw == nil {
		return ""
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		buf.Reset()
		buf.Write(raw)
	}
	h := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(h[:8])
}

// openCodeState is the user's credentials while they are changed.
type openCodeState struct {
	all     map[string]json.RawMessage
	entries map[string]openCodeEntry
	// What changed: the file, and what is known of when its entries were
	// written.
	changed, entriesChanged bool
}

// newOpenCodeState reads when each entry of all (the user's file, written
// at mod) was written from what was kept: when Collie wrote it, if it is
// still the one; else when the file was (OpenCode changed it since).
func newOpenCodeState(all map[string]json.RawMessage, mod time.Time, kept map[string]openCodeEntry) *openCodeState {
	st := &openCodeState{all: all, entries: map[string]openCodeEntry{}}
	var fileAt int64
	if !mod.IsZero() {
		fileAt = mod.UnixMilli()
	}
	at := func(id string) int64 {
		if e, ok := kept[id]; ok && e.Sum == openCodeSum(all[id]) {
			return e.At
		}
		return fileAt
	}
	for id := range kept {
		st.entries[id] = openCodeEntry{At: at(id), Sum: openCodeSum(all[id])}
	}
	for id := range all {
		st.entries[id] = openCodeEntry{At: at(id), Sum: openCodeSum(all[id])}
	}
	st.entriesChanged = len(st.entries) != len(kept)
	for id, e := range st.entries {
		st.entriesChanged = st.entriesChanged || kept[id] != e
	}
	return st
}

// at is when the entry for id was written or removed (ms; 0: never).
func (st *openCodeState) at(id string) int64 { return st.entries[id].At }

// set makes raw (nil: none) the entry for id, written at (ms).
func (st *openCodeState) set(id string, raw json.RawMessage, at int64) {
	sum := openCodeSum(raw)
	if e, ok := st.entries[id]; ok && e.Sum == sum && (sum != "" || e.At >= at) {
		return
	}
	if raw == nil {
		if _, ok := st.all[id]; ok {
			delete(st.all, id)
			st.changed = true
		}
	} else {
		st.all[id] = raw
		st.changed = true
	}
	st.entries[id] = openCodeEntry{At: at, Sum: sum}
	st.entriesChanged = true
}

// merge takes in the entries of a file written at (ms) that are newer
// than the user's.
func (st *openCodeState) merge(theirs map[string]json.RawMessage, at int64) {
	for id, v := range theirs {
		if at > st.at(id) {
			st.set(id, v, at)
		}
	}
}

// changeOpenCodeAuth reads the user's credentials, lets change change
// them, and writes what changed. The caller holds openCodeLock.
func (m *Manager) changeOpenCodeAuth(s SignIns, change func(st *openCodeState)) error {
	dir := m.openCodeAuthDir(s)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	// One there that Collie can't read isn't written over: it may hold
	// what OpenCode was writing.
	all, mod, err := readOpenCodeSettled(root, "auth.json")
	if err != nil {
		return err
	}
	st := newOpenCodeState(all, mod, m.readOpenCodeEntries(s))
	change(st)
	if st.changed {
		b, err := json.MarshalIndent(st.all, "", "  ")
		if err != nil {
			return err
		}
		if err := writeBytesInto(root, "auth.json", b); err != nil {
			return err
		}
	}
	if st.changed || st.entriesChanged {
		return m.writeOpenCodeEntries(s, st.entries)
	}
	return nil
}

func (m *Manager) readOpenCodeEntries(s SignIns) map[string]openCodeEntry {
	out := map[string]openCodeEntry{}
	root, err := os.OpenRoot(m.signInDir(s))
	if err != nil {
		return out
	}
	defer root.Close()
	if b, err := readRegular(root, "opencode-entries.json", maxOpenCodeAuth); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	if out == nil {
		out = map[string]openCodeEntry{}
	}
	return out
}

func (m *Manager) writeOpenCodeEntries(s SignIns, entries map[string]openCodeEntry) error {
	root, err := os.OpenRoot(m.signInDir(s))
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return writeBytesInto(root, "opencode-entries.json", b)
}

// openCodeKeyVars, in an environment file all of a user's containers get,
// give OpenCode a provider without credentials of its own: the variable
// and the provider (OpenCode reads models.dev's list of them).
var openCodeKeyVars = [][2]string{
	{"ANTHROPIC_API_KEY", "anthropic"},
	{"OPENAI_API_KEY", "openai"},
	{"GEMINI_API_KEY", "google"},
	{"GOOGLE_GENERATIVE_AI_API_KEY", "google"},
	{"OPENROUTER_API_KEY", "openrouter"},
	{"OPENCODE_API_KEY", "opencode"},
	{"DEEPSEEK_API_KEY", "deepseek"},
	{"XAI_API_KEY", "xai"},
	{"GROQ_API_KEY", "groq"},
	{"MISTRAL_API_KEY", "mistral"},
}

// OpenCodeEnvProviders are the providers that the environment files all
// of the user's containers get (global or personal) give a key to.
func (m *Manager) OpenCodeEnvProviders(userID string) []string {
	return m.OpenCodeEnvProvidersFor(SignIns{User: userID})
}

// OpenCodeEnvProvidersFor is OpenCodeEnvProviders for the user's agents in a
// paddock: the variables they set for it count too (those of My
// environment that give keys are agents' keys, which reach in).
func (m *Manager) OpenCodeEnvProvidersFor(s SignIns) []string {
	var out []string
	envs := []string{m.SharedEnvPath(), m.UserEnvPath(s.User)}
	if s.Paddock != "" {
		envs = append(envs, m.PaddockEnvPath(s.User, s.Paddock))
	}
	for _, f := range envs {
		if f == "" {
			continue
		}
		vals := readEnv(f)
		for _, kv := range openCodeKeyVars {
			if strings.TrimSpace(strings.Trim(strings.TrimSpace(vals[kv[0]]), `"'`)) != "" && !slices.Contains(out, kv[1]) {
				out = append(out, kv[1])
			}
		}
	}
	sort.Strings(out)
	return out
}

// OpenCodeAuthFingerprint tells the user's OpenCode credentials apart
// from later ones by what OpenCode reads once, as it starts: which
// providers, how, and their API keys (not the tokens of sign-ins, which
// it reads as it goes, and renews).
func (m *Manager) OpenCodeAuthFingerprint(userID string) string {
	return m.OpenCodeAuthFingerprintFor(SignIns{User: userID})
}

// OpenCodeAuthFingerprintFor is OpenCodeAuthFingerprint for the sign-ins of
// a paddock.
func (m *Manager) OpenCodeAuthFingerprintFor(s SignIns) string {
	all, _ := m.readOpenCodeAuth(s)
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		var v struct {
			Type string `json:"type"`
			Key  string `json:"key"`
		}
		_ = json.Unmarshal(all[id], &v)
		fmt.Fprintf(h, "%q %q %q\n", id, v.Type, v.Key)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// OpenCodeSecrets are the keys and tokens in the user's OpenCode
// credentials, for masking what their agents write.
func (m *Manager) OpenCodeSecrets(userID string) [][2]string {
	return m.OpenCodeSecretsFor(SignIns{User: userID})
}

// OpenCodeSecretsFor is OpenCodeSecrets for the sign-ins of a paddock.
func (m *Manager) OpenCodeSecretsFor(s SignIns) [][2]string {
	all, _ := m.readOpenCodeAuth(s)
	var out [][2]string
	for _, raw := range all {
		var v map[string]any
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		for _, k := range []string{"key", "access", "refresh", "token"} {
			if s, ok := v[k].(string); ok && len(s) >= 8 {
				out = append(out, [2]string{"OPENCODE_SECRET", s})
			}
		}
	}
	return out
}

// openCodeCopy is where a container made before it mounted the user's
// credentials directory (and not made again yet: it was at work) sees
// it, in the home itself. It holds a copy of the user's file, and what
// OpenCode writes into it there joins theirs.
const openCodeCopy = ".opencode-auth/auth.json"

// linkOpenCodeAuth makes ~/.local/share/opencode/auth.json in a container
// home (root) the link to the OpenCode credentials of the sign-ins, taking
// in what OpenCode wrote there itself (before Collie linked it, or after
// the link went).
func (m *Manager) linkOpenCodeAuth(home *os.Root, s SignIns) error {
	if err := home.MkdirAll(filepath.Dir(openCodeAuthName), 0o700); err != nil {
		return err
	}
	l := m.openCodeLock(s)
	l.Lock()
	defer l.Unlock()
	fi, err := home.Lstat(openCodeAuthName)
	linked := false
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		t, err := home.Readlink(openCodeAuthName)
		linked = err == nil && t == openCodeAuthLink
	case fi.Mode().IsRegular():
		if err := m.adoptOpenCodeAuth(home, openCodeAuthName, s); err != nil {
			// Kept aside, rather than lost.
			aside := fmt.Sprintf("%s.collie-unmerged-%d", openCodeAuthName, time.Now().UnixMilli())
			log.Printf("opencode credentials of %s: %v (kept as ~/%s)", s.User, err, aside)
			if err := home.Rename(openCodeAuthName, aside); err != nil {
				return err
			}
		}
	}
	// The copy only now: written before what OpenCode wrote at auth.json
	// joined the user's, it would hold their older entries, as newer ones.
	// None in a paddock: its containers are all made since they mount the
	// credentials directory (paddockLayout), and a copy left in a home
	// that moved would hold another paddock's.
	if s.Paddock == "" {
		m.syncOpenCodeCopy(home, s)
	}
	if linked {
		return nil
	}
	if err := home.RemoveAll(openCodeAuthName); err != nil {
		return err
	}
	return home.Symlink(openCodeAuthLink, openCodeAuthName)
}

// syncOpenCodeCopy takes in what OpenCode wrote into the home's copy of
// the user's credentials (openCodeCopy), and brings the copy up to date.
// What the copy holds is pinned to when it was written (openCodeEntry).
// The caller holds openCodeLock.
func (m *Manager) syncOpenCodeCopy(home *os.Root, s SignIns) {
	var theirs map[string]json.RawMessage
	var at int64
	if fi, err := home.Lstat(openCodeCopy); err == nil && fi.Mode().IsRegular() {
		t, mod, err := readOpenCodeFile(home, openCodeCopy)
		if err != nil {
			log.Printf("opencode credentials of %s: ~/%s: %v", s.User, openCodeCopy, err)
			return // (left as it is)
		}
		theirs, at = t, mod.UnixMilli()
	}
	var all map[string]json.RawMessage
	if err := m.changeOpenCodeAuth(s, func(st *openCodeState) {
		st.merge(theirs, at)
		all = st.all
	}); err != nil {
		log.Printf("opencode credentials of %s: %v", s.User, err)
		return
	}
	if len(all) == 0 && theirs == nil {
		return
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	if cur, err := readRegular(home, openCodeCopy, maxOpenCodeAuth); err == nil && bytes.Equal(cur, b) {
		return
	}
	if err := writeBytesInto(home, openCodeCopy, b); err != nil {
		log.Printf("opencode credentials of %s: %v", s.User, err)
	}
}

// adoptOpenCodeAuth merges the credentials file name in a container home
// into those of the sign-ins: an entry they don't have, or have an older
// one of, comes in (openCodeEntry). The caller holds openCodeLock.
func (m *Manager) adoptOpenCodeAuth(home *os.Root, name string, s SignIns) error {
	theirs, mod, err := readOpenCodeFile(home, name)
	if err != nil {
		return err
	}
	return m.changeOpenCodeAuth(s, func(st *openCodeState) { st.merge(theirs, mod.UnixMilli()) })
}

// PrepareOpenCode readies the user's container home for the project for
// the next OpenCode start: the link to their credentials for the
// project's paddock.
func (m *Manager) PrepareOpenCode(projectID, userID string) error {
	home := m.HomeDir(projectID, userID)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer root.Close()
	return m.withSignIns(root, projectID, userID, func(s SignIns) error { return m.linkOpenCodeAuth(root, s) })
}
