package sandbox

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Each of a user's containers has a CODEX_HOME of its own (~/.codex in its
// home for the project): an agent can write everything there, and Codex
// runs what it finds (.env, config, rules), so sharing it would carry one
// project's agent into the user's other projects and Home. Only the login
// is shared, so that signing in once (`codex login` in any of them) works
// in all: ~/.codex/auth.json links to the user's codex-auth directory,
// which holds nothing else (Codex keeps its lock and temporary files next
// to the file a link points to).

// Where a container sees the user's Codex login directory, and what its
// ~/.codex/auth.json links to.
const (
	codexAuthMount = Home + "/.codex-auth"
	codexAuthLink  = codexAuthMount + "/auth.json"
)

// The most of a Codex login file Collie reads.
const maxCodexAuth = 1 << 20

// CodexAuthDir holds the user's Codex login (auth.json), mounted into all
// of their containers.
func (m *Manager) CodexAuthDir(userID string) string {
	return filepath.Join(m.UserDir(userID), "codex-auth")
}

// legacyCodexDir is the CODEX_HOME that all of a user's containers shared
// before. MigrateCodex moves the login and threads out of it; it is not
// mounted anywhere any more.
func (m *Manager) legacyCodexDir(userID string) string {
	return filepath.Join(m.UserDir(userID), "codex")
}

// CodexLoggedIn reports whether the user has a Codex login.
func (m *Manager) CodexLoggedIn(userID string) bool {
	root, err := os.OpenRoot(m.CodexAuthDir(userID))
	if err != nil {
		return false
	}
	defer root.Close()
	b, err := readRegular(root, "auth.json", maxCodexAuth)
	return err == nil && len(strings.TrimSpace(string(b))) > 2
}

// CodexLogout removes the user's Codex login, for all of their projects at
// once. (`codex logout` in a container only removes that container's link
// to it, which Collie makes again.)
func (m *Manager) CodexLogout(userID string) error {
	_ = os.Remove(m.codexRefusedPath(userID))
	root, err := os.OpenRoot(m.CodexAuthDir(userID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Remove("auth.json"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// CodexLogin is what Collie tells the user of their Codex login.
type CodexLogin struct {
	// Kind is "chatgpt" (signed in with ChatGPT), "apiKey" (an OpenAI API
	// key) or "" (a login Collie doesn't know the form of).
	Kind string `json:"kind"`
	// Email and Plan (plus, pro, team, business, enterprise…) are what
	// the ChatGPT sign-in says of the account.
	Email string `json:"email,omitempty"`
	Plan  string `json:"plan,omitempty"`
	// At is when the login was last written: signed in, or renewed by
	// Codex (ms).
	At int64 `json:"at"`
	// Refused: OpenAI refused it to an agent since (MarkCodexRefused).
	Refused bool `json:"refused,omitempty"`
}

// CodexLoginOf reads what Collie can tell of the user's Codex login; ok is
// false if they have none. The login is the agents' to write, so what it
// says (the account's email, its plan) is only shown, never relied on.
func (m *Manager) CodexLoginOf(userID string) (l CodexLogin, ok bool) {
	b, at, ok := m.readCodexAuth(userID)
	if !ok {
		return CodexLogin{}, false
	}
	l = parseCodexAuth(b)
	l.At = at.UnixMilli()
	if r, err := os.ReadFile(m.codexRefusedPath(userID)); err == nil {
		ms, _ := strconv.ParseInt(strings.TrimSpace(string(r)), 10, 64)
		l.Refused = ms == l.At
	}
	return l, true
}

func (m *Manager) readCodexAuth(userID string) ([]byte, time.Time, bool) {
	root, err := os.OpenRoot(m.CodexAuthDir(userID))
	if err != nil {
		return nil, time.Time{}, false
	}
	defer root.Close()
	f, fi, err := openRegular(root, "auth.json")
	if err != nil {
		return nil, time.Time{}, false
	}
	defer f.Close()
	if fi.Size() > maxCodexAuth {
		return nil, time.Time{}, false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxCodexAuth))
	if err != nil || !json.Valid(b) || len(strings.TrimSpace(string(b))) <= 2 {
		return nil, time.Time{}, false
	}
	return b, fi.ModTime(), true
}

// parseCodexAuth tells what kind of login a Codex auth.json holds, and for
// a ChatGPT sign-in the account's email and plan, from its ID token's
// claims (unverified: they are only shown).
func parseCodexAuth(b []byte) CodexLogin {
	var f struct {
		Mode   string  `json:"auth_mode"`
		Key    *string `json:"OPENAI_API_KEY"`
		Tokens *struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(b, &f) != nil {
		return CodexLogin{}
	}
	hasKey := f.Key != nil && strings.TrimSpace(*f.Key) != ""
	switch {
	case strings.EqualFold(f.Mode, "apikey") || hasKey && f.Tokens == nil:
		return CodexLogin{Kind: "apiKey"}
	case f.Tokens != nil:
		l := CodexLogin{Kind: "chatgpt"}
		var c struct {
			Email   string `json:"email"`
			Profile struct {
				Email string `json:"email"`
			} `json:"https://api.openai.com/profile"`
			Auth struct {
				Plan string `json:"chatgpt_plan_type"`
			} `json:"https://api.openai.com/auth"`
		}
		if parts := strings.Split(f.Tokens.IDToken, "."); len(parts) == 3 {
			if p, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "=")); err == nil && json.Unmarshal(p, &c) == nil {
				l.Email = clipText(orText(c.Email, c.Profile.Email), 200)
				l.Plan = clipText(c.Auth.Plan, 40)
			}
		}
		return l
	}
	return CodexLogin{}
}

func orText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func clipText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// SaveCodexAPIKey makes an OpenAI API key the user's Codex login, as
// `codex login --with-api-key` writes it.
func (m *Manager) SaveCodexAPIKey(userID, key string) error {
	dir := m.CodexAuthDir(userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := json.MarshalIndent(map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": key}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeBytesInto(root, "auth.json", b); err != nil {
		return err
	}
	_ = os.Remove(m.codexRefusedPath(userID))
	return nil
}

// codexRefusedPath keeps when the user's Codex login was written, as of
// the last time OpenAI refused it to one of their agents. Not in the
// codex-auth directory: the containers mount that.
func (m *Manager) codexRefusedPath(userID string) string {
	return filepath.Join(m.UserDir(userID), "codex-refused")
}

// MarkCodexRefused notes that OpenAI refused the user's Codex login
// written at (CodexLogin.At) to an agent, until it changes (signed in
// again, or renewed by Codex). It reports whether that login is theirs
// (a newer one isn't refused).
func (m *Manager) MarkCodexRefused(userID string, at int64) bool {
	_, mod, ok := m.readCodexAuth(userID)
	if !ok || mod.UnixMilli() != at {
		return false
	}
	if err := os.WriteFile(m.codexRefusedPath(userID), []byte(strconv.FormatInt(at, 10)), 0o600); err != nil {
		log.Printf("codex login of %s: %v", userID, err)
	}
	return true
}

// codexKeyVars, in an environment file the containers get, may give Codex
// an API key of its own.
var codexKeyVars = []string{"OPENAI_API_KEY", "CODEX_API_KEY"}

// CodexElsewise reports whether the user's Codex agents may reach a model
// without a Codex login: an OpenAI key in the environment files every
// container of theirs gets (global or personal; a project's can't hold
// one), or a model provider other than OpenAI in their Codex config. It
// errs on the side of yes.
func (m *Manager) CodexElsewise(userID string) bool {
	for _, f := range []string{m.SharedEnvPath(), m.UserEnvPath(userID)} {
		vals := readEnv(f)
		for _, k := range codexKeyVars {
			if strings.TrimSpace(strings.Trim(strings.TrimSpace(vals[k]), `"'`)) != "" {
				return true
			}
		}
	}
	for _, dir := range []string{m.EffectiveDir(userID), m.SharedPath(), m.PersonalDir(userID)} {
		b, err := os.ReadFile(filepath.Join(dir, "codex", "config.toml"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(k) != "model_provider" {
				continue
			}
			if v := strings.Trim(strings.TrimSpace(v), `"'`); v != "" && v != "openai" {
				return true
			}
		}
	}
	return false
}

// linkCodexAuth makes ~/.codex/auth.json in a container home (root) the
// link to the user's Codex login, whatever the agent left there.
func (m *Manager) linkCodexAuth(home *os.Root, userID string) error {
	const name = ".codex/auth.json"
	if err := home.MkdirAll(".codex", 0o700); err != nil {
		return err
	}
	fi, err := home.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		if t, err := home.Readlink(name); err == nil && t == codexAuthLink {
			return nil
		}
	case fi.Mode().IsRegular():
		// `codex logout` removes the link itself, so a later `codex login`
		// in this container writes a file of its own: the newest login is
		// the user's.
		m.adoptCodexLogin(home, name, fi.ModTime(), userID)
	}
	if err == nil {
		if err := home.RemoveAll(name); err != nil {
			return err
		}
	}
	return home.Symlink(codexAuthLink, name)
}

// adoptCodexLogin makes the login file name in a container home the user's
// login if it is newer than theirs.
func (m *Manager) adoptCodexLogin(home *os.Root, name string, mtime time.Time, userID string) {
	b, err := readRegular(home, name, maxCodexAuth)
	if err != nil || !json.Valid(b) || len(strings.TrimSpace(string(b))) <= 2 {
		return
	}
	dir := m.CodexAuthDir(userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	if cur, err := root.Lstat("auth.json"); err == nil && cur.Mode().IsRegular() && !cur.ModTime().Before(mtime) {
		return
	}
	if err := writeBytesInto(root, "auth.json", b); err != nil {
		log.Printf("codex login of %s: %v", userID, err)
	}
}

// A marker in a legacy CODEX_HOME that MigrateCodex has been through it.
const codexMigrated = ".collie-migrated"

// MigrateCodex moves what matters out of the CODEX_HOME that all of a
// user's containers used to share: the login to their codex-auth
// directory, and each thread to the CODEX_HOME of the project it ran in
// (by its working directory), so its session still resumes there. The rest
// (prompt history, memories, settings) stays behind, mounted nowhere. The
// old directory was the agents' to write, so it is read through os.Root,
// regular files only.
func (m *Manager) MigrateCodex(projects []model.Project) {
	users, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "users"))
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		uid := u.Name()
		dir := m.legacyCodexDir(uid)
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, codexMigrated)); err == nil {
			continue
		}
		m.repairOwnership(dir)
		root, err := os.OpenRoot(dir)
		if err != nil {
			log.Printf("migrate %s: %v", dir, err)
			continue
		}
		m.migrateCodexLogin(root, uid)
		m.migrateCodexThreads(root, uid, projects)
		if f, err := root.OpenFile(codexMigrated, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
			f.Close()
		}
		root.Close()
	}
}

func (m *Manager) migrateCodexLogin(old *os.Root, userID string) {
	b, err := readRegular(old, "auth.json", maxCodexAuth)
	if err != nil {
		return
	}
	dir := m.CodexAuthDir(userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("migrate codex login of %s: %v", userID, err)
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	if _, err := root.Lstat("auth.json"); errors.Is(err, fs.ErrNotExist) {
		if err := writeBytesInto(root, "auth.json", b); err != nil {
			log.Printf("migrate codex login of %s: %v", userID, err)
			return
		}
	}
	_ = old.Remove("auth.json")
}

// The most of a thread's first line (its session_meta, with Codex's base
// instructions in it) read to learn where it ran.
const maxRolloutMeta = 4 << 20

func (m *Manager) migrateCodexThreads(old *os.Root, userID string, projects []model.Project) {
	homes := map[string]*os.Root{}
	defer func() {
		for _, r := range homes {
			r.Close()
		}
	}()
	for _, top := range []string{"sessions", "archived_sessions"} {
		_ = fs.WalkDir(old.FS(), top, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(p, ".jsonl") {
				return nil
			}
			proj, ok := m.projectAt(projects, rolloutCwd(old, p))
			if !ok {
				return nil
			}
			home := homes[proj.ID]
			if home == nil {
				dir := m.HomeDir(proj.ID, userID)
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return nil
				}
				if home, err = os.OpenRoot(dir); err != nil {
					return nil
				}
				homes[proj.ID] = home
			}
			dst := path.Join(".codex", p)
			if _, err := home.Lstat(dst); err == nil {
				return nil
			}
			f, _, err := openRegular(old, p)
			if err != nil {
				return nil
			}
			err = writeInto(home, dst, f)
			f.Close()
			if err != nil {
				log.Printf("migrate codex thread %s: %v", p, err)
				return nil
			}
			_ = old.Remove(p)
			return nil
		})
	}
}

// rolloutCwd is the working directory a Codex thread file says it ran in
// ("" if it can't tell).
func rolloutCwd(root *os.Root, name string) string {
	f, _, err := openRegular(root, name)
	if err != nil {
		return ""
	}
	defer f.Close()
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			Cwd string `json:"cwd"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(io.LimitReader(f, maxRolloutMeta)).Decode(&meta); err != nil || meta.Type != "session_meta" {
		return ""
	}
	return meta.Payload.Cwd
}

// projectAt is the project whose folder or worktrees hold dir.
func (m *Manager) projectAt(projects []model.Project, dir string) (model.Project, bool) {
	if dir == "" || !filepath.IsAbs(dir) {
		return model.Project{}, false
	}
	dir = filepath.Clean(dir)
	for _, p := range projects {
		if p.Path != "" && within(dir, p.Path) || within(dir, m.WorktreeRoot(p.ID)) {
			return p, true
		}
	}
	return model.Project{}, false
}
