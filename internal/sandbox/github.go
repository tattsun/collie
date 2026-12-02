package sandbox

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A user's GitHub connection (package github) reaches their agents as
// files in their merged profile, which every container of theirs has
// mounted (read-only) at ProfileDir:
//
//	github/config.yml, hosts.yml   gh's configuration, with the token
//	github/token                   the bare token, for git's credential helper
//
// Files rather than a GH_TOKEN variable, because the token lasts eight
// hours and an agent may run for days: Collie rewrites them when it renews
// the token, and gh and git read them at every call.

// gitHubMount is where the files are in a container.
const gitHubMount = ProfileDir + "/github"

// GitHubDir is where they are on this machine (what host-run processes use).
func (m *Manager) GitHubDir(userID string) string {
	return filepath.Join(m.EffectiveDir(userID), "github")
}

var (
	ghLoginRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
	ghTokenRe = regexp.MustCompile(`^[A-Za-z0-9_]{20,255}$`)
)

// PublishGitHub hands the user's current GitHub token to their agents, or
// takes it away (token "").
func (m *Manager) PublishGitHub(userID, login, token string) error {
	dir := m.GitHubDir(userID)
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
		// Replaced whole (the directory is what containers have mounted),
		// so nobody reads half a file.
		p := filepath.Join(dir, f.name)
		if err := os.WriteFile(p+".tmp", []byte(f.content), 0o600); err != nil {
			return err
		}
		if err := os.Rename(p+".tmp", p); err != nil {
			return err
		}
	}
	return nil
}

// gitHubToken is the user's published token ("" if none).
func (m *Manager) gitHubToken(userID string) string {
	b, err := os.ReadFile(filepath.Join(m.GitHubDir(userID), "token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// gitHubEnv is what points a process of the user's at their GitHub
// connection: gh's configuration directory, and a credential helper for
// https://github.com that reads the current token (after git's own
// helpers; count is how many GIT_CONFIG_* entries the environment has
// already). dir is where the files are for that process.
//
// own is what the user's own env files give the process (My environment,
// their Claude account, the project's secrets): a GH_TOKEN or GITHUB_TOKEN
// there wins over the connection, as it always has. One that only all
// has (the global environment, or the server's own) doesn't, and is
// blanked, since gh would take it over its configuration.
func (m *Manager) gitHubEnv(userID string, own, all []string, dir, count string) []string {
	if m.gitHubToken(userID) == "" || hasGitHubToken(own) {
		return nil
	}
	out := []string{"GH_CONFIG_DIR=" + dir}
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if hasVar(all, k) {
			out = append(out, k+"=")
		}
	}
	if !strings.ContainsAny(dir, `'"\$`+"`") {
		helper := `!f() { test "$1" = get || return 0; echo username=x-access-token; echo "password=$(cat '` + dir + `/token')"; }; f`
		out = append(out, gitCredential(all, count, helper)...)
	}
	return out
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
