package sandbox

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/tattsun/collie/internal/fsutil"
)

// Inside a paddock other than the default one, the user's agents and
// shells (in its Home and in its projects) get only what was chosen for
// that paddock. What the user set for all of their projects doesn't come
// in, as it may reach another customer's things:
//
//   - My environment: only the agents' own sign-in and model settings from
//     it (agentKey), which reach the agents' services, as the Claude
//     account does. The rest of it is set for the paddock instead
//     (PaddockEnvPath).
//   - Of the personal profile, all but its instructions and skills, and
//     the few settings named in paddockClaudeKeys, paddockCodexKeys and
//     paddockGitKeys (paddockProfile); and the personal and group plugins
//     (PluginLevels).
//   - claude.ai's connectors and Codex's apps, which reach the user's
//     accounts through Anthropic's and OpenAI's servers: off in every
//     container there, by a policy the agents obey (paddockPolicy), as in
//     a walled Home.

// agentPrefixes are the variables that sign the agents in and say where
// their requests go (as project secrets may not set: projectenv.go).
var agentPrefixes = []string{"ANTHROPIC_", "CLAUDE_CODE_", "OPENAI_", "CODEX_", "GEMINI_", "GOOGLE_GEMINI_", "AGY_", "OPENCODE_", "OPENROUTER_"}

// agentKey reports whether key, in My environment, is one of the agents'
// sign-in or model settings, which reach inside a paddock too. Not those
// that bring in configuration (OpenCode's, say, with its MCP servers and
// plugins; Claude Code's managed settings, which would skip a paddock's
// policy), plugins, or helpers that run, point the agents at other files
// or folders, or wrap or replace their shell (agentPathy).
func agentKey(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if agentPathy(k) {
		return false
	}
	for _, p := range agentPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return slices.Contains(openCodeAgentKeys, k)
}

// openCodeAgentKeys are the variables besides that count as the agents'
// keys: those of well-known providers of OpenCode's that give models and
// nothing else. It is a fixed list, unlike the providers OpenCode knows
// (opencode_providers.go), whose variables include tokens that reach more
// (GitLab's, Databricks'): those are set for the paddock instead.
var openCodeAgentKeys = []string{"GOOGLE_GENERATIVE_AI_API_KEY", "DEEPSEEK_API_KEY", "XAI_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY"}

// agentPathy: the agents' variables that agentKey leaves out, by their
// name (upper case).
func agentPathy(k string) bool {
	switch k {
	case "ENABLE_CLAUDEAI_MCP_SERVERS", "CLAUDE_CODE_SHELL_PREFIX", "CLAUDE_CODE_SHELL", "CLAUDE_CODE_CLIENT_KEY":
		return true
	}
	for _, w := range []string{"CONFIG", "SETTINGS", "PLUGIN", "MANAGED", "HELPER"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	for _, x := range []string{"_HOME", "_DIR", "_DIRS", "_PATH", "_FILE", "_SCRIPT", "_CERT", "_CERTS", "_CERTIFICATE", "_BUNDLE", "_SOCKET"} {
		if strings.HasSuffix(k, x) {
			return true
		}
	}
	return false
}

// AgentSettingRefused reports whether key is one of the agents' variables
// that point them elsewhere on disk or bring in configuration (agentPathy):
// nobody's variables for a paddock may set them, as they would get round
// what the paddock lets in, its policy included.
func AgentSettingRefused(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if !agentPathy(k) {
		return false
	}
	if k == "ENABLE_CLAUDEAI_MCP_SERVERS" {
		return true
	}
	for _, p := range agentPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// AgentKeys lists the keys of KEY=VALUE text that reach inside paddocks
// from My environment, sorted.
func AgentKeys(content string) []string {
	var out []string
	for k := range ParseEnv(content) {
		if agentKey(k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

var paddockIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// paddockLabel is a container's collie.paddock label for a project in
// paddock pd ("" for the default one; "unknown" for one Collie can't
// place), with the paddock layout it was made for.
func paddockLabel(pd string) string {
	switch {
	case pd == "":
		return ""
	case paddockIDRe.MatchString(pd):
		return pd + "/" + paddockLayout
	}
	return "unknown/" + paddockLayout
}

// paddockLayout changes when what Collie mounts into the containers of a
// paddock's projects changes in a way that can't wait until nothing is at
// work in them: their next start makes them anew (Ensure). 2: their own
// agent sign-ins (signins.go).
const paddockLayout = "2"

// paddockDir holds what the user has for the paddock ("" for an id that
// can't be one).
func (m *Manager) paddockDir(userID, paddock string) string {
	if !paddockIDRe.MatchString(paddock) {
		return ""
	}
	return filepath.Join(m.UserDir(userID), "paddocks", paddock)
}

// PaddockEnvPath holds the user's own variables for the paddock: what
// their agents and shells there get instead of My environment ("" for an
// id that can't be a paddock's).
func (m *Manager) PaddockEnvPath(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "env")
}

// RemovePaddock forgets what every user had for the paddock, and its
// secrets (it was deleted). The workspace of the Home there of each user
// in keepHome (PaddockHomeName) stays: Collie holds it for the admins,
// and couldn't move it away.
func (m *Manager) RemovePaddock(paddock string, keepHome ...string) {
	if !paddockIDRe.MatchString(paddock) {
		return
	}
	for _, at := range []string{"paddocks", "paddock-env"} {
		dirs, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", at, paddock))
		for _, d := range dirs {
			uid := filepath.Base(filepath.Dir(filepath.Dir(d)))
			if at == "paddocks" && slices.Contains(keepHome, uid) {
				ents, _ := os.ReadDir(d)
				for _, e := range ents {
					if e.Name() != PaddockHomeName {
						if err := fsutil.RemoveAll(filepath.Join(d, e.Name())); err != nil {
							log.Printf("delete paddock %s: %v", paddock, err)
						}
					}
				}
				continue
			}
			if err := fsutil.RemoveAll(d); err != nil {
				log.Printf("delete paddock %s: %v", paddock, err)
			}
		}
	}
	if err := fsutil.RemoveAll(filepath.Join(m.cfg.DataDir, "paddocks", paddock)); err != nil {
		log.Printf("delete paddock %s: %v", paddock, err)
	}
	for _, uid := range m.accountChoosers(paddock, nil) {
		m.forgetAccounts(uid, paddock, nil)
	}
}

// PaddockUsers lists the users who have anything for the paddock: their
// folder for it (variables, sign-ins, pins and choices, their Home's
// workspace), copies of its secrets, or a Claude account chosen for it or
// for one of these projects (its).
func (m *Manager) PaddockUsers(paddock string, projects ...string) []string {
	if !paddockIDRe.MatchString(paddock) {
		return nil
	}
	var out []string
	for _, at := range []string{"paddocks", "paddock-env"} {
		dirs, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", at, paddock))
		for _, d := range dirs {
			uid := filepath.Base(filepath.Dir(filepath.Dir(d)))
			if !slices.Contains(out, uid) {
				out = append(out, uid)
			}
		}
	}
	for _, uid := range m.accountChoosers(paddock, projects) {
		if !slices.Contains(out, uid) {
			out = append(out, uid)
		}
	}
	return out
}

// PaddockHomeName is the folder, in the user's folder for a paddock, of
// their Home's workspace there (session.paddockHomeDir).
const PaddockHomeName = "home"

// DropPaddockUser removes what the user had for the paddock, as they left
// the group whose paddock it is: their variables, sign-ins, pins and
// choices for it, their copies of its secrets, the Claude accounts they
// chose for it and for these projects (its, and their Home there), and the
// sign-ins in their container homes of those projects. The
// folder of their Home's workspace there (PaddockHomeName) stays: Collie
// moves it away first, and only then is the user's folder for the paddock
// removed. Nothing of it comes back should they join again. It says how
// many sign-in files it couldn't remove from those homes.
func (m *Manager) DropPaddockUser(userID, paddock string, projects []string) int {
	d := m.paddockDir(userID, paddock)
	if d == "" || !projectIDRe.MatchString(userID) { // (ids alike)
		return 0
	}
	ents, _ := os.ReadDir(d)
	for _, e := range ents {
		if e.Name() != PaddockHomeName {
			if err := fsutil.RemoveAll(filepath.Join(d, e.Name())); err != nil {
				log.Printf("%s left paddock %s: %v", userID, paddock, err)
			}
		}
	}
	_ = os.Remove(d) // (only once empty)
	m.forgetAccounts(userID, paddock, projects)
	l := m.secretsLock(paddock)
	l.Lock()
	if err := os.RemoveAll(filepath.Join(m.UserDir(userID), "paddock-env", paddock)); err != nil {
		log.Printf("%s left paddock %s: %v", userID, paddock, err)
	}
	l.Unlock()
	n := 0
	for _, pid := range projects {
		if projectIDRe.MatchString(pid) {
			n += m.dropHomeSignIns(pid, userID)
		}
	}
	return n
}

// ---- a paddock's secrets ----

// PaddockSecretsPath holds a paddock's secrets: variables its owner sets
// for every member's processes in it, its Homes' and its projects', as a
// project's secrets are for one project ("" for an id that can't be a
// paddock's). Collie shows nobody their values, its owner included. They
// may not set what PaddockSecretReserved names.
func (m *Manager) PaddockSecretsPath(paddock string) string {
	if !paddockIDRe.MatchString(paddock) {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "paddocks", paddock, "secrets.env")
}

// A paddock's secrets reach the Homes of all of its members too, their
// own workspace and conversations, so they may not set more than what
// project secrets may not (ReservedProjectKey): not the agents' own
// sign-in and model settings either (agentKey: each member's, which they
// would override), and not what has the tools of a member's container
// run code, read or write elsewhere, or trace what they send (git's and
// gh's settings, language runtimes' start-up and module paths, package
// managers' settings, the shell's options, pagers and editors, TLS
// libraries' configuration, …, and names ending in what names a path, a
// command or options). That can't be a complete list: what reaches every
// member's project containers is trusted to the paddock's owner, as a
// group project's secrets (and its code) are to the group's owners. A
// member's Home isn't the owner's to steer, so only names of credentials
// reach it (PaddockSecretInHome).
var (
	paddockSecretPrefixes = []string{
		"GIT_", "GH_", "XDG_", "NPM_CONFIG_", "YARN_", "PNPM_", "BUN_", "DENO_", "NODE_", "COREPACK_",
		"PYTHON", "PIP_", "UV_", "CONDA", "PERL", "RUBY", "BUNDLE_", "GEM_", "JAVA_", "_JAVA_", "JDK_JAVA_", "MAVEN_", "GRADLE_",
		"DOTNET_", "CORECLR_", "COMPLUS_", "CARGO_", "RUST", "LUA_", "PHP", "R_PROFILE", "R_ENVIRON", "R_LIBS", "JULIA_", "ERL_",
		"TCL", "TK_", "EMACS", "VIM", "HG", "GCONV_", "GLIBC_", "LESS", "BASH_", "ZDOTDIR", "TERMINFO",
		"DOCKER_", "CONTAINER", "PODMAN_", "KUBE", "OPENSSL_", "SSH_", "GNUPG", "GPG_", "ELECTRON_", "PLAYWRIGHT_", "PUPPETEER_",
		"GOOGLE_EXTERNAL_", "AWS_CONFIG_", "AWS_SHARED_", "AWS_WEB_IDENTITY_", "AWS_ENDPOINT_", "AWS_CA_",
	}
	paddockSecretKeys = map[string]bool{
		"SHELLOPTS": true, "BASHOPTS": true, "PS0": true, "PS1": true, "PS2": true, "PS3": true, "PS4": true, "IFS": true, "CDPATH": true,
		"PAGER": true, "MANPAGER": true, "MANOPT": true, "MANPATH": true, "EDITOR": true, "VISUAL": true, "BROWSER": true, "INPUTRC": true, "HISTFILE": true,
		"EXINIT": true, "MYVIMRC": true, "MYGVIMRC": true, "GVIMINIT": true,
		"TMPDIR": true, "TMP": true, "TEMP": true, "MAIL": true, "MAILPATH": true, "MAILCHECK": true,
		"GOFLAGS": true, "GOPROXY": true, "GONOPROXY": true, "GOPRIVATE": true, "GOSUMDB": true, "GONOSUMDB": true, "GONOSUMCHECK": true, "GOINSECURE": true,
		"GOTOOLCHAIN": true, "GOENV": true, "GOROOT": true, "GOPATH": true, "GOBIN": true, "GOCACHE": true, "GOMODCACHE": true, "GOWORK": true, "GOVCS": true, "GOEXPERIMENT": true, "GODEBUG": true,
		"CC": true, "CXX": true, "CPP": true, "LD": true, "AR": true, "MAKEFLAGS": true, "MAKE": true, "CFLAGS": true, "CXXFLAGS": true, "LDFLAGS": true, "CPPFLAGS": true,
		"PKG_CONFIG_PATH": true, "CLASSPATH": true, "COMPOSER_HOME": true,
		"CURL_HOME": true, "WGETRC": true, "SSLKEYLOGFILE": true, "HOSTALIASES": true, "RES_OPTIONS": true, "LOCALDOMAIN": true, "LOCPATH": true, "NLSPATH": true,
		"SUDO_ASKPASS": true, "CONDARC": true, "PHPRC": true, "HGRCPATH": true,
	}
	// paddockSecretSuffixes end names that say where a tool finds
	// something to load or run, or how it runs: paths, homes, commands,
	// options, configuration files.
	paddockSecretSuffixes = []string{
		"_PATH", "_HOME", "_DIR", "_FILE", "_BIN", "_EXECUTABLE", "_CMD", "_COMMAND", "_OPTS", "_OPTIONS", "_FLAGS", "_ARGS",
		"_CONFIG", "_CONF", "_INIT", "_PRELOAD", "_LIBS", "_LIBRARY", "_PROFILE", "_ENVIRON", "_HOOK", "_HOOKS",
	}
	// paddockSecretGitHub are the GitHub tokens they may set, for every
	// member (gh and agents take them over a member's connection).
	paddockSecretGitHub = []string{"GH_TOKEN", "GH_ENTERPRISE_TOKEN"}
	// paddockHomeSuffixes end the names of the secrets that reach a
	// paddock's Homes: credentials (a key, a token, a password, a DSN, an
	// id), which a tool sends where it was going anyway.
	paddockHomeSuffixes = []string{"_KEY", "_TOKEN", "_SECRET", "_PASSWORD", "_DSN", "_ID"}
)

// PaddockSecretReserved reports whether a paddock's secrets may not set
// key (in any case).
func PaddockSecretReserved(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if slices.Contains(paddockSecretGitHub, k) {
		return false
	}
	if ReservedProjectKey(k) || agentKey(k) || paddockSecretKeys[k] {
		return true
	}
	for _, p := range paddockSecretPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	for _, s := range paddockSecretSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

// PaddockSecretInHome reports whether a paddock's secret key reaches its
// members' Homes, not only its projects: a credential's name. A member's
// Home holds their own conversations and memory, which the paddock's
// owner doesn't see, so nothing there that the owner sets says what its
// tools load or run.
func PaddockSecretInHome(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if PaddockSecretReserved(k) {
		return false
	}
	for _, s := range paddockHomeSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return false
}

// paddockCopy is where the user's copy of what of the paddock's secrets
// their processes in the project get is kept, of what kind ("secrets" or
// "github"): one for each project, as the project decides what is left
// out (AWS_* for a Bedrock user, all but credentials in a Home).
func (m *Manager) paddockCopy(paddock, projectID, userID, kind string) string {
	return filepath.Join(m.UserDir(userID), "paddock-env", paddock, projectID+"."+kind+".env")
}

// paddockSecretVars is what of the paddock's secrets vals the user's
// processes in the project get: not what PaddockSecretReserved names, no
// AWS_* for a Bedrock user, and in a Home (walled), only credentials
// (PaddockSecretInHome).
func (m *Manager) paddockSecretVars(projectID, userID string, vals map[string]string) map[string]string {
	bedrock := m.usesBedrock(projectID, userID)
	home := m.isWalled(projectID)
	keep := make(map[string]string, len(vals))
	for k, v := range vals {
		if PaddockSecretReserved(k) || bedrock && strings.HasPrefix(strings.ToUpper(k), "AWS_") || home && !PaddockSecretInHome(k) {
			continue
		}
		keep[k] = v
	}
	return keep
}

// writeCopy has path hold vals (none: no file), and returns path ("" for
// none, and should it fail: then they get none of them rather than what
// they may not).
func writeCopy(path string, vals map[string]string) string {
	if len(vals) == 0 {
		_ = os.Remove(path)
		return ""
	}
	if maps.Equal(readEnv(path), vals) {
		return path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Printf("%s: %v", path, err)
		return ""
	}
	if err := writeEnvAtomic(path, vals); err != nil {
		log.Printf("%s: %v", path, err)
		return ""
	}
	return path
}

// secretsLock is held while the paddock's secrets, or a copy of them,
// change: a copy written from what an exec read before the owner removed
// a value can't land after the copies were refreshed.
func (m *Manager) secretsLock(paddock string) *sync.Mutex {
	return m.lock("paddock-secrets/" + paddock)
}

// paddockSecretsFile is the env file of the project's paddock's secrets
// for the user's processes, as projectEnvFile is for the project's own
// ("" for none, and outside paddocks): the paddock's, or a copy of it
// without what they don't get.
func (m *Manager) paddockSecretsFile(projectID, userID string) string {
	pd := m.paddock(projectID)
	if m.PaddockSecretsPath(pd) == "" {
		return ""
	}
	l := m.secretsLock(pd)
	l.Lock()
	defer l.Unlock()
	return m.secretsCopy(pd, projectID, userID)
}

// secretsCopy is paddockSecretsFile, with the paddock's secretsLock held.
func (m *Manager) secretsCopy(pd, projectID, userID string) string {
	path := m.PaddockSecretsPath(pd)
	copyPath := m.paddockCopy(pd, projectID, userID, "secrets")
	vals := readEnv(path)
	keep := m.paddockSecretVars(projectID, userID, vals)
	if len(keep) == len(vals) {
		_ = os.Remove(copyPath) // (none needed: no stale values left)
		if len(vals) == 0 {
			return ""
		}
		return path
	}
	return writeCopy(copyPath, keep)
}

// secretGitHubFile is an env file of the GitHub tokens the paddock's
// secrets give the user's processes in the project (and those KEY=VALUE),
// for where only they may come from the env files: it comes after the
// others, so that the member's Claude account or the project's secrets
// can't bring another one. "" (and none) when the secrets have none.
func (m *Manager) secretGitHubFile(projectID, userID string) ([]string, string) {
	pd := m.paddock(projectID)
	if m.PaddockSecretsPath(pd) == "" {
		return nil, ""
	}
	l := m.secretsLock(pd)
	l.Lock()
	defer l.Unlock()
	return m.gitHubCopy(pd, projectID, userID)
}

// gitHubCopy is secretGitHubFile, with the paddock's secretsLock held.
func (m *Manager) gitHubCopy(pd, projectID, userID string) ([]string, string) {
	vals := map[string]string{}
	if f := m.secretsCopy(pd, projectID, userID); f != "" {
		for k, v := range readEnv(f) {
			if slices.Contains(gitHubTokenVars, k) && strings.TrimSpace(v) != "" {
				vals[k] = v
			}
		}
	}
	f := writeCopy(m.paddockCopy(pd, projectID, userID, "github"), vals)
	if f == "" {
		return nil, ""
	}
	var kvs []string
	for _, k := range slices.Sorted(maps.Keys(vals)) {
		kvs = append(kvs, k+"="+vals[k])
	}
	return kvs, f
}

// refreshCopies has the users' copies of the paddock's secrets say what
// it has now, and removes those no longer needed: none keeps a value the
// paddock's owner took away. The paddock's secretsLock is held.
func (m *Manager) refreshCopies(paddock string) {
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "paddock-env", paddock, "*.env"))
	for _, f := range files {
		uid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(f))))
		pid, kind, _ := strings.Cut(filepath.Base(f), ".")
		switch {
		case m.paddock(pid) != paddock:
			_ = os.Remove(f) // it went to another paddock
		case kind == "secrets.env":
			m.secretsCopy(paddock, pid, uid)
		case kind == "github.env":
			m.gitHubCopy(paddock, pid, uid)
		default:
			_ = os.Remove(f)
		}
	}
}

// dropPaddockCopies removes every user's copies of a paddock's secrets
// for the project: it moved to another paddock, or is gone.
func (m *Manager) dropPaddockCopies(projectID string) {
	if !projectIDRe.MatchString(projectID) {
		return
	}
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "paddock-env", "*", projectID+".*.env"))
	for _, f := range files {
		_ = os.Remove(f)
	}
}

// PaddockSecretKeys names a paddock's secrets: those its members'
// processes get, and those nobody gets (reserved keys an older file
// still has).
func (m *Manager) PaddockSecretKeys(paddock string) (keys, ignored []string) {
	for k := range readEnv(m.PaddockSecretsPath(paddock)) {
		if PaddockSecretReserved(k) {
			ignored = append(ignored, k)
		} else {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	slices.Sort(ignored)
	return keys, ignored
}

// paddockSecretsRevs is where it is kept which value of each of the
// paddock's secrets is the current one, by a number drawn when it was set:
// it says nothing of the value.
func (m *Manager) paddockSecretsRevs(paddock string) string {
	return filepath.Join(m.cfg.DataDir, "paddocks", paddock, "secrets-revs.json")
}

// PaddockSecretRevs tells the values of a paddock's secrets apart without
// saying what they are: another one for a name each time it is given a value
// ("0" for one set before Collie kept them). For those who may change them:
// what one replaces is what they saw there.
func (m *Manager) PaddockSecretRevs(paddock string) map[string]string {
	path := m.PaddockSecretsPath(paddock)
	if path == "" {
		return map[string]string{}
	}
	l := m.secretsLock(paddock)
	l.Lock()
	defer l.Unlock()
	return m.secretRevs(paddock, readEnv(path))
}

// secretRevs is PaddockSecretRevs of the secrets vals, with the paddock's
// secretsLock held.
func (m *Manager) secretRevs(paddock string, vals map[string]string) map[string]string {
	kept := map[string]string{}
	if b, err := os.ReadFile(m.paddockSecretsRevs(paddock)); err == nil {
		_ = json.Unmarshal(b, &kept)
	}
	out := make(map[string]string, len(vals))
	for k := range vals {
		out[k] = cmp.Or(kept[k], "0")
	}
	return out
}

// SetPaddockSecrets changes a paddock's secrets: set gives new values (and
// new names), drop names those to remove; the others keep their values,
// which Collie never hands back. It returns the names it has now.
func (m *Manager) SetPaddockSecrets(paddock string, set map[string]string, drop []string) ([]string, error) {
	path := m.PaddockSecretsPath(paddock)
	if path == "" {
		return nil, errors.New("no such paddock")
	}
	l := m.secretsLock(paddock)
	l.Lock()
	defer l.Unlock()
	vals := readEnv(path)
	revs := m.secretRevs(paddock, vals)
	for _, k := range drop {
		delete(vals, k)
		delete(revs, k)
	}
	maps.Copy(vals, set)
	for k := range set {
		revs[k] = rand.Text()
	}
	defer m.refreshCopies(paddock)
	if len(vals) == 0 {
		_ = os.Remove(m.paddockSecretsRevs(paddock))
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// (First: should the values then fail to be written, whoever looks
	// again is told that they changed, not that they didn't.)
	b, _ := json.Marshal(revs)
	if err := fsutil.WriteFile(m.paddockSecretsRevs(paddock), b, 0o600); err != nil {
		return nil, err
	}
	if err := writeEnvAtomic(path, vals); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(vals)), nil
}

var signInMu sync.Mutex

// signInEnvFile is a copy of the user's My environment with only the
// agents' keys (agentKey), for their processes in paddocks ("" for none).
// Should the copy fail, they get none of it rather than all of it.
func (m *Manager) signInEnvFile(userID string) string {
	vals := readEnv(m.UserEnvPath(userID))
	maps.DeleteFunc(vals, func(k, _ string) bool { return !agentKey(k) })
	out := filepath.Join(m.UserDir(userID), "paddock-env", "agents.env")
	signInMu.Lock()
	defer signInMu.Unlock()
	if len(vals) == 0 {
		_ = os.Remove(out)
		return ""
	}
	if maps.Equal(readEnv(out), vals) {
		return out
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		log.Printf("the agents' keys of %s for paddocks: %v", userID, err)
		return ""
	}
	if err := writeEnvAtomic(out, vals); err != nil {
		log.Printf("the agents' keys of %s for paddocks: %v", userID, err)
		return ""
	}
	return out
}

// fenced reports whether the user's processes in the project get only
// what was chosen for a paddock, not what they set for all of their
// projects (see the top of this file): in a paddock other than the default
// one, and in a walled Home, the default paddock's too when the build
// walls it off (session: DefaultHomeWall).
func (m *Manager) fenced(projectID string) bool {
	return m.paddock(projectID) != "" || m.isWalled(projectID)
}

// ownEnvFiles are the user's own env files for their processes in the
// project: My environment, or behind a paddock's fence (fenced), the
// agents' keys from it, then what they set for that paddock (nothing for
// the default paddock's walled Home). A project the manager can't place
// in a paddock gets the agents' keys alone.
func (m *Manager) ownEnvFiles(projectID, userID string) []string {
	if !m.fenced(projectID) {
		return []string{m.UserEnvPath(userID)}
	}
	return []string{m.signInEnvFile(userID), m.PaddockEnvPath(userID, m.paddock(projectID))}
}

// PaddockRules is what a paddock's owner chose for every member's
// processes in it.
type PaddockRules struct {
	// GitHubFitOnly: GitHub connections only while they reach nothing
	// but the paddock's repositories. A GitHub token from the env files
	// isn't used then either, but for the paddock's secrets': Collie can't
	// tell where it reaches (gitHubShut).
	GitHubFitOnly bool
	// AllowOwn: each member brings in the MCP servers and plugins of their
	// own that they turned on there (bring.go).
	AllowOwn bool
	// Connectors: each member who turned them on there gets claude.ai's
	// connectors and Codex's apps.
	Connectors bool
	// GroupPlugins: of the group's plugins, those its projects get
	// (name@marketplace).
	GroupPlugins []string
}

// SetPaddockRules tells the manager what each paddock's owner chose.
func (m *Manager) SetPaddockRules(f func(paddock string) PaddockRules) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules = f
}

func (m *Manager) paddockRules(paddock string) PaddockRules {
	m.mu.Lock()
	f := m.rules
	m.mu.Unlock()
	if f == nil || paddock == "" {
		return PaddockRules{}
	}
	return f(paddock)
}

// gitHubShut reports whether the user's processes in the project get a
// GitHub token from the env files only from its paddock's secrets (all
// others blanked): in a walled Home, and where the paddock takes only
// GitHub connections that fit.
func (m *Manager) gitHubShut(projectID string) bool {
	if m.isWalled(projectID) {
		return true
	}
	pd := m.paddock(projectID)
	return pd != "" && m.paddockRules(pd).GitHubFitOnly
}

// ---- the policy in every container of a paddock ----

// paddockPolicy is walledPolicy for the containers of a paddock's
// projects, whose network is the project's own: their agents keep their
// web tools, but not claude.ai's connectors and Codex's apps. (Every
// process there gets connectorsOff over the env files too. Both go for a
// member who turned connectors on there, as its owner allows: bring.go.)
var paddockPolicy = []struct{ dir, mount, name, content string }{
	{"paddock-claude-code", "/etc/claude-code", "managed-settings.json",
		`{"env":{"ENABLE_CLAUDEAI_MCP_SERVERS":"false"}}` + "\n"},
	{"paddock-codex", "/etc/codex", "requirements.toml",
		"[feature_requirements]\napps = false\n"},
}

// ---- the profile in a paddock ----

// PaddockEffectiveDir is the merged profile mounted into the user's
// containers in the paddock ("" for an id that can't be a paddock's).
func (m *Manager) PaddockEffectiveDir(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "effective")
}

// effectiveFor is the merged profile the user's containers for the
// project mount: the paddock's for a project in one, and for the default
// paddock's walled Home one of its own, with as little of the personal
// profile (fenced).
func (m *Manager) effectiveFor(projectID, userID string) string {
	pd := m.paddock(projectID)
	if pd == "" && m.isWalled(projectID) {
		return filepath.Join(m.UserDir(userID), "walled-home", "effective")
	}
	if pd == "" {
		return m.EffectiveDir(userID)
	}
	if d := m.PaddockEffectiveDir(userID, pd); d != "" {
		return d
	}
	// No paddock Collie knows: a profile with nothing personal.
	return filepath.Join(m.UserDir(userID), "paddocks", "unknown", "effective")
}

// Of the personal profile, a paddock gets the instructions and skills, and
// of the settings only those named below, which say how the agents and git
// behave: any other may carry a credential, or run a command that prints
// one (and the agents add new ones with each version).

// paddockClaudeKeys are the keys of the personal Claude Code settings that
// reach inside a paddock.
var paddockClaudeKeys = []string{"model", "permissions", "outputStyle", "alwaysThinkingEnabled",
	"includeCoAuthoredBy", "cleanupPeriodDays", "language", "spinnerTipsEnabled"}

// paddockCodexKeys are the top-level keys of the personal Codex config
// that reach inside a paddock, with plain values.
var paddockCodexKeys = []string{"model", "model_reasoning_effort", "model_reasoning_summary", "model_verbosity",
	"approval_policy", "sandbox_mode", "hide_agent_reasoning", "show_raw_agent_reasoning", "file_opener"}

// paddockGitKeys are the settings of the personal gitconfig that reach
// inside a paddock (section.key in lower case; none with a subsection).
var paddockGitKeys = []string{"user.name", "user.email", "init.defaultbranch",
	"pull.rebase", "pull.ff", "push.default", "push.autosetupremote", "fetch.prune",
	"merge.conflictstyle", "merge.ff", "rebase.autostash", "rebase.autosquash", "rerere.enabled",
	"color.ui", "core.autocrlf", "core.quotepath", "diff.algorithm", "diff.colormoved", "commit.verbose", "log.date"}

// paddockProfile is the personal profile's part that reaches inside a
// paddock (see the top of this file).
// Of the MCP servers, only those the user brings in (bring.go): with
// none, the personal ones never get there.
func paddockProfile(rel, content string, mcp map[string]ownMCP) string {
	switch rel {
	case "claude/mcp.json":
		return mcpJSON(mcp)
	case "claude/settings.json":
		v, err := parseJSONObject(content)
		if err != nil {
			return ""
		}
		out := map[string]any{}
		for _, k := range paddockClaudeKeys {
			if x, ok := v[k]; ok {
				out[k] = x
			}
		}
		if len(out) == 0 {
			return ""
		}
		b, _ := json.Marshal(out)
		return string(b)
	case "codex/config.toml":
		return concatText(paddockCodexConfig(content), codexMCPConfig(mcp))
	case "gitconfig":
		return paddockGitconfig(content)
	}
	return content
}

// frontmatterKeys are the keys of a skill's, subagent's or slash
// command's frontmatter that reach behind a paddock's fence: those that
// say what it is and how the agent may use it. Any other may run
// something or reach somewhere whenever it is used (hooks, mcpServers, and
// what the agents add with each version).
var frontmatterKeys = []string{"name", "description", "when_to_use", "argument-hint", "allowed-tools", "tools",
	"disallowedTools", "model", "effort", "color", "license", "version", "metadata",
	"disable-model-invocation", "user-invocable", "context", "agent", "permissionMode", "skills", "maxTurns",
	"background", "isolation"}

// paddockText is a file of a personal skill, subagent or command (rel,
// its path in the skill's folder, or its name) as it reaches behind a
// paddock's fence, and whether it does: a Markdown one through
// fenceMarkdown; not what would bring in MCP servers or hooks were the
// folder taken for a plugin (.claude-plugin, .mcp.json, hooks.json), nor
// a Codex skill's openai.yaml (its dependencies may name MCP servers);
// any other as it is (an agent reads or runs it only when it chooses to).
func paddockText(rel string, b []byte) ([]byte, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if slices.Contains(parts, ".claude-plugin") {
		return nil, false
	}
	switch base := strings.ToLower(parts[len(parts)-1]); {
	case base == ".mcp.json" || base == "hooks.json" || base == "openai.yaml" || base == "openai.yml":
		return nil, false
	case filepath.Ext(base) == ".md":
		return []byte(fenceMarkdown(string(b))), true
	}
	return b, true
}

// fenceMarkdown keeps of the frontmatter (splitFront) only the entries of
// frontmatterKeys, written anew between lines of "---" after a comment
// line (so that it is never empty, and ends at the same place for any
// reader), and breaks every way Claude Code runs a command when a command
// or skill is used (breakBang), in the frontmatter too. An entry starts
// at a line with no indent; one whose key isn't plainly one of
// frontmatterKeys goes with the lines that follow it (indented with
// spaces, blank, or items of a list), up to the next such line. Whatever
// the text means as YAML, no other key comes out of it: at worst it
// doesn't read as YAML any more.
func fenceMarkdown(s string) string {
	front, body := splitFront(s)
	var kept []string
	keep := false
	for _, l := range front {
		l = strings.TrimSuffix(l, "\r")
		switch {
		case strings.TrimFunc(l, wideSpace) == "" || l[0] == ' ' || l[0] == '-':
			// (more of the entry above)
		case l[0] == '#':
			continue
		default:
			k, _, ok := strings.Cut(l, ":")
			keep = ok && slices.Contains(frontmatterKeys, k)
		}
		if keep {
			kept = append(kept, l)
		}
	}
	return breakBang("---\n# Only some fields come into a paddock.\n" + concatText(strings.Join(kept, "\n"), "") + "---\n" + body)
}

// splitFront splits Markdown into the lines of its frontmatter and what
// follows it, finding frontmatter wherever a reader might: past blank
// lines, byte order marks and any other white space, an opening line that
// starts with "---" (whatever follows on it), up to the first "---" after
// it, also within a line (where Claude Code's reader ends it). Without
// that end, there is none.
func splitFront(s string) ([]string, string) {
	rest := strings.TrimLeftFunc(s, wideSpace)
	nl := strings.IndexByte(rest, '\n')
	if !strings.HasPrefix(rest, "---") || nl < 0 {
		return nil, s
	}
	after := rest[nl+1:]
	end := strings.Index(after, "---")
	if end < 0 {
		return nil, s
	}
	body := strings.TrimLeft(after[end+3:], " \t\r")
	return strings.Split(after[:end], "\n"), strings.TrimPrefix(body, "\n")
}

// wideSpace is white space to any reader: Go's, JavaScript's (which has
// the byte order mark too), and the Mongolian vowel separator that older
// ones count.
func wideSpace(r rune) bool { return unicode.IsSpace(r) || r == '\ufeff' || r == '\u180e' }

// breakBang breaks Claude Code's "!`command`" and its "```!" blocks (run
// when a command or skill is used) in Markdown text, leaving them
// readable.
func breakBang(s string) string {
	return strings.NewReplacer("!`", "! `", "```!", "``` !").Replace(s)
}

// codexLine is a top-level TOML key with a plain value: a string without
// escapes, a boolean or a number.
var codexLine = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*=\s*("[^"\\]*"|'[^']*'|true|false|-?[0-9][0-9_]*(?:\.[0-9_]+)?)\s*(?:#.*)?$`)

// paddockCodexConfig keeps of a Codex config only the top-level keys of
// paddockCodexKeys (each once), and no table: whatever the text means,
// nothing else comes out of it.
func paddockCodexConfig(s string) string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			break // the tables, none of which reach in
		}
		mm := codexLine.FindStringSubmatch(line)
		if mm == nil || !slices.Contains(paddockCodexKeys, mm[1]) || seen[mm[1]] {
			continue
		}
		seen[mm[1]] = true
		out = append(out, mm[1]+" = "+mm[2])
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

var (
	gitHeader = regexp.MustCompile(`^\[\s*([A-Za-z0-9-]+)\s*\]\s*(?:[#;].*)?$`)
	gitKey    = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*)\s*(?:=\s*("[^"\\]*"|[^"\\;#]*?))?\s*(?:[#;].*)?$`)
)

// paddockGitconfig keeps of git configuration text only the settings of
// paddockGitKeys, written anew. A line it can't read for certain (a
// header with a subsection or with more after it, a value continued on
// the next line, quotes or escapes) is left out, with what follows it
// under an unread header.
func paddockGitconfig(s string) string {
	var order []string
	vals := map[string][]string{}
	sec, cont := "", false
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		next := strings.HasSuffix(t, `\`)
		if cont || next {
			cont = next
			continue
		}
		if t == "" || t[0] == '#' || t[0] == ';' {
			continue
		}
		if t[0] == '[' {
			sec = ""
			if mm := gitHeader.FindStringSubmatch(t); mm != nil {
				sec = strings.ToLower(mm[1])
			}
			continue
		}
		mm := gitKey.FindStringSubmatch(t)
		if sec == "" || mm == nil {
			continue
		}
		key := strings.ToLower(mm[1])
		if !slices.Contains(paddockGitKeys, sec+"."+key) {
			continue
		}
		v := "true"
		if strings.Contains(t, "=") {
			v = strings.Trim(mm[2], `"`)
		}
		if _, ok := vals[sec]; !ok {
			order = append(order, sec)
		}
		vals[sec] = append(vals[sec], "\t"+key+" = \""+v+"\"")
	}
	var b strings.Builder
	for _, sec := range order {
		b.WriteString("[" + sec + "]\n" + strings.Join(vals[sec], "\n") + "\n")
	}
	return b.String()
}
