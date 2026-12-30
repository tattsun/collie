package sandbox

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A user may connect several GitHub accounts (package github) and choose
// which one each project uses. The chosen connection's token reaches the
// user's processes in a project as files in a folder of its own for that
// project and user, which their container for the project has mounted
// (read-only) at gitHubMount, and nothing else does:
//
//	config.yml, hosts.yml   gh's configuration, with the token
//	token                   the bare token, for git's credential helper
//	gitconfig               the commit name and email of the connection, if
//	                        it has its own (author.go)
//
// Files rather than a GH_TOKEN variable, because the token lasts eight
// hours and an agent may run for days: Collie rewrites them when it renews
// the token or the choice changes, and gh and git read them at every call.
// None of the token's when the project uses no connection.

// gitHubMount is where a container has its project's folder.
const gitHubMount = "/opt/collie/github"

// GitHubTokens is where the token for a user's project comes from
// (package github).
type GitHubTokens interface {
	// ForProject is the login and current token of the connection the
	// user's agents use in the project ("" for none).
	ForProject(uid, projectID string) (login, token string)
	// Tokens lists all of the user's tokens.
	Tokens(uid string) []string
}

// PaddockHomeTokens is a source of GitHub tokens that knows paddocks: the
// Home of a paddock gets the connection the user chose for that paddock
// (a Home chooses none of its own). From a source without it, a paddock's
// Home gets none.
type PaddockHomeTokens interface {
	ForPaddockHome(uid, paddock string) (login, token string)
}

// SetGitHub tells the manager where GitHub tokens come from.
func (m *Manager) SetGitHub(src GitHubTokens) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gh = src
}

// SetWalled tells the manager which projects' containers are walled off:
// the Homes of paddocks other than the default one (session/paddocks.go),
// and the default one's when the build walls it off too. The env files'
// GitHub tokens are blanked in every process there, and so are Claude
// Code's claude.ai connectors (which would reach out through Anthropic's
// servers): a Home there must not carry what it reads to whatever the
// user's GitHub accounts reach. A paddock's Home gets the GitHub
// connection the user chose for that paddock (none unless they did); the
// default paddock's gets none. Every Claude Code and Codex there also
// obeys a policy that turns their own web tools and connectors off
// (walled.go).
func (m *Manager) SetWalled(f func(projectID string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.walled = f
}

func (m *Manager) isWalled(projectID string) bool {
	m.mu.Lock()
	f := m.walled
	m.mu.Unlock()
	return f != nil && f(projectID)
}

// SetPaddockOf tells the manager which paddock each project is in ("" the
// default one; for a Home, the paddock it is a Home in).
func (m *Manager) SetPaddockOf(f func(projectID string) string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.paddockOf = f
}

func (m *Manager) paddock(projectID string) string {
	m.mu.Lock()
	f := m.paddockOf
	m.mu.Unlock()
	if f == nil {
		return ""
	}
	return f(projectID)
}

// gitHubFor is the login and token of the connection the user's
// processes in the project get: the one chosen there, unless the project
// is walled off (a Home in a paddock), which gets the one chosen for its
// paddock, from a source that knows paddocks; none for a walled Home of
// the default paddock.
func (m *Manager) gitHubFor(src GitHubTokens, projectID, userID string) (login, token string) {
	if !m.isWalled(projectID) {
		return src.ForProject(userID, projectID)
	}
	pd := m.paddock(projectID)
	if ph, ok := src.(PaddockHomeTokens); ok && pd != "" {
		return ph.ForPaddockHome(userID, pd)
	}
	return "", ""
}

// withoutGitHubTokens drops the GitHub tokens of env (KEY=VALUE lines).
func withoutGitHubTokens(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitHubTokenVars, k)
	})
}

// gitHubTokenVars are the variables gh and agents take GitHub tokens from
// (GitHub's MCP server and Claude Code's GitHub plugin the personal
// access token, R's tools GITHUB_PAT).
var gitHubTokenVars = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GITHUB_PERSONAL_ACCESS_TOKEN", "GITHUB_PAT"}

// walledEnv is what every process in a walled-off container gets, over
// the env files (but connectorsOff for a member who turned connectors on
// in a paddock's Home).
var walledEnv = []string{"GH_TOKEN=", "GITHUB_TOKEN=", "GH_ENTERPRISE_TOKEN=", "GITHUB_ENTERPRISE_TOKEN=", connectorsOff}

// connectorsOff keeps claude.ai's connectors out of Claude Code.
const connectorsOff = "ENABLE_CLAUDEAI_MCP_SERVERS=false"

// GitHubTokens is where GitHub tokens come from (nil until set).
func (m *Manager) GitHubTokens() GitHubTokens { return m.gitHubSource() }

func (m *Manager) gitHubSource() GitHubTokens {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.gh
}

// gitHubRoot holds the user's folders, one per project.
func (m *Manager) gitHubRoot(userID string) string {
	return filepath.Join(m.UserDir(userID), "github")
}

// GitHubDir is the folder of the user's token for the project on this
// machine (what host-run processes use, and containers mount).
func (m *Manager) GitHubDir(projectID, userID string) string {
	return filepath.Join(m.gitHubRoot(userID), projectID)
}

var (
	ghLoginRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
	ghTokenRe = regexp.MustCompile(`^[A-Za-z0-9_]{20,255}$`)
	// What a project's id looks like (model.NewID), to name a folder.
	projectIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// syncGitHub writes the token of the connection the user chose for the
// project into its folder, or takes it away when there is none, and
// returns it; and the connection's commit name and email (author.go).
func (m *Manager) syncGitHub(projectID, userID string) string {
	if !projectIDRe.MatchString(projectID) {
		return ""
	}
	l := m.lock("github/" + projectID + "/" + userID)
	l.Lock()
	defer l.Unlock()
	// Read with the lock held, so that the last of two syncs writes what
	// was chosen last.
	login, token := "", ""
	if src := m.gitHubSource(); src != nil {
		login, token = m.gitHubFor(src, projectID, userID)
	}
	m.writeAuthor(projectID, userID)
	if err := writeGitHub(m.GitHubDir(projectID, userID), login, token); err != nil {
		log.Printf("github token for %s in %s: %v", userID, projectID, err)
		_ = writeGitHub(m.GitHubDir(projectID, userID), "", "")
		return ""
	}
	return token
}

// GitHubTokenFor is the GitHub token the user's processes in the project
// use now ("" none), for what Collie itself reads on GitHub for them: the
// same one, by the same rules (exec, gitHubEnv), so that Collie reads
// nothing there that they couldn't. The paddock's secrets' come first,
// then the user's own env files' (unless GitHub is shut there), then the
// connection chosen for the project, then the global environment's (not
// in a paddock). What a host-run process finds besides (the server's own
// environment, a gh login of the server's user) isn't Collie's to use.
func (m *Manager) GitHubTokenFor(projectID, userID string) string {
	if !projectIDRe.MatchString(projectID) {
		return ""
	}
	inPaddock, shut := m.paddock(projectID) != "", m.gitHubShut(projectID)
	if inPaddock || shut {
		keep, _ := m.secretGitHubFile(projectID, userID)
		if t := gitHubTokenIn(keep); t != "" {
			return t
		}
	}
	if !shut {
		if t := gitHubTokenIn(m.envFileVars(projectID, userID, false)); t != "" {
			return t
		}
	}
	if src := m.gitHubSource(); src != nil {
		if _, t := m.gitHubFor(src, projectID, userID); t != "" {
			return t
		}
	}
	if inPaddock || shut {
		return ""
	}
	return gitHubTokenIn(m.envFileVars(projectID, userID, true))
}

// gitHubTokenIn is the token gh takes from env (KEY=VALUE lines).
func gitHubTokenIn(env []string) string {
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		for _, kv := range env {
			if x, v, _ := strings.Cut(kv, "="); x == k && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// Where a GitHub token among the env files comes from (GitHubVar).
const (
	GitHubVarServer      = "server"       // the global environment
	GitHubVarMine        = "mine"         // My environment
	GitHubVarAccount     = "account"      // the user's Claude account
	GitHubVarProject     = "project"      // the project's secrets
	GitHubVarPaddock     = "paddock"      // the paddock's secrets
	GitHubVarMyVariables = "my-variables" // the user's variables for the paddock
)

// GitHubVar says from which of the env files the user's processes get a
// GitHub token (GH_TOKEN, else GITHUB_TOKEN), by the same rules as
// GitHubTokenFor and without the token itself, to show it in Settings: own
// is where one that wins over a connection comes from, else server that the
// global environment has one, which is for those without a connection ("":
// there is none). projectID "" is for the projects in the paddock ("" the
// default one) that have nothing of their own.
//
// It only reads: the copies that processes get (envFiles) aren't made for
// somebody who looks at a page.
func (m *Manager) GitHubVar(projectID, paddock, userID string) (own, server string) {
	shut := paddock != "" && m.paddockRules(paddock).GitHubFitOnly
	if projectID != "" {
		paddock, shut = m.paddock(projectID), m.gitHubShut(projectID)
	}
	type file = struct{ from, path string }
	if paddock != "" {
		if from := gitHubVarIn(file{GitHubVarPaddock, m.PaddockSecretsPath(paddock)}); from != "" || shut {
			return from, ""
		}
	}
	if shut {
		return "", ""
	}
	// (Of My environment and the Claude account nothing on GitHub reaches
	// into a paddock: agentKey, accountKey.)
	var files []file
	if paddock != "" {
		files = append(files, file{GitHubVarMyVariables, m.PaddockEnvPath(userID, paddock)})
	} else {
		files = append(files, file{GitHubVarMine, m.UserEnvPath(userID)})
	}
	if projectID != "" {
		files = append(files, file{GitHubVarProject, m.ProjectEnvPath(projectID)})
	}
	if paddock == "" {
		files = append(files, file{GitHubVarAccount, m.accountPath(projectID, userID)})
	}
	if own = gitHubVarIn(files...); own != "" || paddock != "" {
		return own, ""
	}
	return "", gitHubVarIn(append([]file{{GitHubVarServer, m.SharedEnvPath()}}, files...)...)
}

// gitHubVarIn is which of the env files, later ones winning, gives gh its
// token ("" none).
func gitHubVarIn(files ...struct{ from, path string }) string {
	from := map[string]string{}
	for _, f := range files {
		if f.path == "" {
			continue
		}
		for k, v := range readEnv(f.path) {
			if strings.TrimSpace(v) != "" {
				from[k] = f.from
			} else {
				delete(from, k)
			}
		}
	}
	return cmp.Or(from["GH_TOKEN"], from["GITHUB_TOKEN"])
}

// SyncGitHub has each of the user's projects get the token chosen there
// again (package github calls it when anything changed), and removes the
// token from where it was before projects could choose: the profile every
// container of the user's mounts.
func (m *Manager) SyncGitHub(userID string) {
	_ = os.RemoveAll(filepath.Join(m.EffectiveDir(userID), "github"))
	entries, _ := os.ReadDir(m.gitHubRoot(userID))
	for _, e := range entries {
		if e.IsDir() {
			m.syncGitHub(e.Name(), userID)
		}
	}
}

// SyncGitHubProject has every user's folder for the project get the token
// chosen there again (Collie calls it when the project moved to another
// paddock, whose connections it now uses).
func (m *Manager) SyncGitHubProject(projectID string) {
	if !projectIDRe.MatchString(projectID) {
		return
	}
	users, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "users"))
	for _, u := range users {
		if !u.IsDir() {
			continue
		}
		if _, err := os.Stat(m.GitHubDir(projectID, u.Name())); err == nil {
			m.syncGitHub(projectID, u.Name())
		}
	}
}

// removeGitHub deletes the project's folders of every user.
func (m *Manager) removeGitHub(projectID string) {
	if !projectIDRe.MatchString(projectID) {
		return
	}
	users, _ := os.ReadDir(filepath.Join(m.cfg.DataDir, "users"))
	for _, u := range users {
		if u.IsDir() {
			l := m.lock("github/" + projectID + "/" + u.Name())
			l.Lock()
			_ = os.RemoveAll(m.GitHubDir(projectID, u.Name()))
			l.Unlock()
		}
	}
}

// writeGitHub replaces the files in dir with login's token, or removes
// them (token ""). Unchanged files are left alone.
func writeGitHub(dir, login, token string) error {
	if token == "" {
		for _, f := range []string{"token", "hosts.yml", "config.yml"} {
			if err := os.Remove(filepath.Join(dir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	if !ghLoginRe.MatchString(login) || !ghTokenRe.MatchString(token) {
		return fmt.Errorf("unexpected GitHub login or token")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// version "1" tells gh the files are already in its current format, so
	// it doesn't try to rewrite them (it can't: they are read-only there).
	files := []struct{ name, content string }{
		{"config.yml", "version: \"1\"\ngit_protocol: https\n"},
		{"hosts.yml", fmt.Sprintf("github.com:\n    users:\n        %s:\n            oauth_token: %s\n    git_protocol: https\n    oauth_token: %s\n    user: %s\n", login, token, token, login)},
		{"token", token + "\n"},
	}
	for _, f := range files {
		if err := replaceFile(filepath.Join(dir, f.name), f.content); err != nil {
			return err
		}
	}
	return nil
}

// replaceFile writes a file of a project's GitHub folder, unless it has
// the content already. It is replaced whole (the folder is what a
// container has mounted), so nobody reads half a file.
func replaceFile(path, content string) error {
	if b, err := os.ReadFile(path); err == nil && string(b) == content {
		return nil
	}
	if err := os.WriteFile(path+".tmp", []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// gitHubToken is the token published for the user's project ("" if none).
func (m *Manager) gitHubToken(projectID, userID string) string {
	b, err := os.ReadFile(filepath.Join(m.GitHubDir(projectID, userID), "token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// gitHubEnv is what points a process of the user's in the project at the
// GitHub connection chosen there: gh's configuration directory, and a
// credential helper for https://github.com that reads the current token
// (after git's own helpers; count is how many GIT_CONFIG_* entries the
// environment has already). dir is where the files are for that process.
//
// own is what the user's own env files give the process (My environment,
// their Claude account, the project's secrets): a GH_TOKEN or GITHUB_TOKEN
// there wins over the connection, as it always has. One that only all
// has (the global environment, or the server's own) doesn't, and is
// blanked, since gh would take it over its configuration.
//
// In a paddock, a GitHub token that only all has is blanked even without
// a connection: agents there get the one chosen for the paddock, or none.
func (m *Manager) gitHubEnv(projectID, userID string, own, all []string, dir, count string) []string {
	if m.gitHubShut(projectID) {
		return m.shutGitHubEnv(projectID, userID, own, all, dir, count)
	}
	var out []string
	inPaddock := m.paddock(projectID) != ""
	if inPaddock {
		for _, k := range gitHubTokenVars {
			if hasVar(all, k) && !hasVar(own, k) {
				out = append(out, k+"=")
			}
		}
	}
	if m.gitHubToken(projectID, userID) == "" || hasGitHubToken(own) {
		return out
	}
	out = append(out, "GH_CONFIG_DIR="+dir)
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if hasVar(all, k) && !inPaddock {
			out = append(out, k+"=")
		}
	}
	if helper := fileHelper(dir); helper != "" {
		out = append(out, gitCredential(all, count, helper)...)
	}
	return out
}

// fileHelper is a git credential helper for https://github.com that reads
// the token in dir ("" for a dir it can't quote).
func fileHelper(dir string) string {
	if strings.ContainsAny(dir, `'"\$`+"`") {
		return ""
	}
	return `!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=$(cat '` + dir + `/token')"; }; f`
}

// shutGitHubEnv is gitHubEnv where GitHub is shut (gitHubShut): own and
// all have no GitHub token there but the paddock's secrets'. gh reads its
// configuration from the connection's folder only (empty when none may be
// used there), and git takes credentials for https://github.com from none
// of its own helpers (a gh login or a ~/.git-credentials in the
// container's home, which Collie never checked), only from the paddock's
// secrets' token or the connection.
func (m *Manager) shutGitHubEnv(projectID, userID string, own, all []string, dir, count string) []string {
	out := []string{"GH_CONFIG_DIR=" + dir}
	helpers := []string{""} // (an empty one drops those before it)
	switch {
	case hasGitHubToken(own):
		helpers = append(helpers, gitHubHelper)
	case m.gitHubToken(projectID, userID) != "":
		if h := fileHelper(dir); h != "" {
			helpers = append(helpers, h)
		}
	}
	return append(out, gitHelpers(all, count, helpers...)...)
}

// hasGitHubToken reports whether env sets a GH_TOKEN or GITHUB_TOKEN.
func hasGitHubToken(env []string) bool { return hasVar(env, "GH_TOKEN") || hasVar(env, "GITHUB_TOKEN") }

// hasVar reports whether env sets key to something other than blanks.
func hasVar(env []string, key string) bool {
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == key && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// envFileVars lists the KEY=VALUE lines the env files give the user's
// processes in the project (later files winning), sorted; without the
// global environment's unless global.
func (m *Manager) envFileVars(projectID, userID string, global bool) []string {
	vals := map[string]string{}
	for _, f := range m.envFiles(projectID, userID) {
		if global || f != m.SharedEnvPath() {
			maps.Copy(vals, readEnv(f))
		}
	}
	out := make([]string, 0, len(vals))
	for _, k := range slices.Sorted(maps.Keys(vals)) {
		out = append(out, k+"="+vals[k])
	}
	return out
}
