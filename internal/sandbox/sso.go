package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tattsun/collie/internal/awssso"
)

// Bedrock accounts that sign in to AWS from the browser (with IAM Identity
// Center, or with console credentials as `aws login` does) keep their
// sign-in settings and the sign-in itself in <id>.sso.json (0600), next to
// the account's env file. That file is never mounted into a container or
// passed to one: the tokens in it could get credentials for everything the
// person can do in AWS. The env file has no AWS keys then; agents ask
// Collie for the role's short-lived credentials instead (package awssso,
// and the tools socket in package session).

// AccountSSOPath is the sign-in file of an account.
func (m *Manager) AccountSSOPath(uid, id string) string {
	return filepath.Join(m.claudeDir(uid), id+".sso.json")
}

// SSOView is an account's sign-in settings and sign-in as the browser
// sees them: never a token.
type SSOView struct {
	awssso.Config
	Status     string `json:"status"` // awssso.Status*
	SignedInAt int64  `json:"signedInAt,omitempty"`
	EndedAt    int64  `json:"endedAt,omitempty"`
	EndsAt     int64  `json:"endsAt,omitempty"`   // when the sign-in is expected to end, if known
	Identity   string `json:"identity,omitempty"` // who signed in (console sign-ins)
	// RoleError is why AWS last refused the role (its code and message);
	// RoleSession, the role session name Collie asked for then.
	RoleError   string `json:"roleError,omitempty"`
	RoleSession string `json:"roleSession,omitempty"`
}

func ssoView(st awssso.State) *SSOView {
	v := &SSOView{Config: st.Config, Status: st.Status()}
	if !st.SignedInAt.IsZero() {
		v.SignedInAt = st.SignedInAt.UnixMilli()
	}
	if !st.EndedAt.IsZero() {
		v.EndedAt = st.EndedAt.UnixMilli()
	}
	if st.Status() == awssso.StatusSignedIn {
		if end := st.EndsAt(); !end.IsZero() {
			v.EndsAt = end.UnixMilli()
		}
		v.Identity = st.Identity()
		v.RoleError, v.RoleSession = st.RoleError, st.RoleSession
	}
	return v
}

// The variables the env file of an account that signs in to AWS must not
// have: the agent gets its credentials from Collie.
var bedrockKeyVars = []string{"AWS_BEARER_TOKEN_BEDROCK", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"}

// ssoBlank are set empty in such an account's env file, which comes after
// the global and personal ones: a Bedrock API key wins over the role's
// credentials in Claude Code, and none may come from elsewhere. (Other
// AWS keys don't: Claude Code uses the exported credentials as they are,
// and the user's own may be for their app.)
var ssoBlank = []string{"AWS_BEARER_TOKEN_BEDROCK"}

func readSSO(path string) (awssso.State, error) {
	var st awssso.State
	b, err := os.ReadFile(path)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("read the account's AWS sign-in settings: %w", err)
	}
	return st, nil
}

func writeSSO(path string, st awssso.State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// saveSSOConfig stores an account's sign-in settings (accountsMu held).
// Another way to sign in, start URL or region needs a new sign-in (what
// Collie learned about the old one's length goes too); another account or
// role doesn't.
func (m *Manager) saveSSOConfig(uid, id string, cfg awssso.Config) error {
	path := m.AccountSSOPath(uid, id)
	st, err := readSSO(path)
	if err != nil {
		st = awssso.State{}
	}
	if st.SignInKey() != cfg.SignInKey() {
		st = awssso.State{}
	}
	st.Config = cfg
	return writeSSO(path, st)
}

// SignIns lists every account that has sign-in settings, as user and
// account ids (awssso.Store).
func (m *Manager) SignIns() [][2]string {
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "claude", "*.sso.json"))
	out := make([][2]string, 0, len(files))
	for _, f := range files {
		uid := filepath.Base(filepath.Dir(filepath.Dir(f)))
		out = append(out, [2]string{uid, strings.TrimSuffix(filepath.Base(f), ".sso.json")})
	}
	return out
}

// LoadSSO returns an account's sign-in settings and sign-in (awssso.Store).
func (m *Manager) LoadSSO(uid, id string) (awssso.State, error) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return awssso.State{}, err
	}
	if a, ok := findAccount(f, id); !ok || a.Kind != KindBedrock {
		return awssso.State{}, fmt.Errorf("account not found: %w", os.ErrNotExist)
	}
	st, err := readSSO(m.AccountSSOPath(uid, id))
	if err != nil {
		return st, err
	}
	env := readEnv(m.AccountEnvPath(uid, id))
	st.BedrockRegion = strings.Trim(strings.TrimSpace(env["AWS_REGION"]), `"'`)
	if st.BedrockRegion == "" {
		st.BedrockRegion = strings.Trim(strings.TrimSpace(env["AWS_DEFAULT_REGION"]), `"'`)
	}
	return st, nil
}

// SaveSSO stores an account's sign-in (awssso.Store). The settings stay as
// they are in the file now; a sign-in for settings that need another one
// since (awssso.Config.SignInKey) is dropped.
func (m *Manager) SaveSSO(uid, id string, st awssso.State) error {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return err
	}
	if a, ok := findAccount(f, id); !ok || a.Kind != KindBedrock {
		return errors.New("the account was deleted")
	}
	path := m.AccountSSOPath(uid, id)
	cur, err := readSSO(path)
	if err != nil {
		return errors.New("the account no longer signs in to AWS from the browser")
	}
	if cur.SignInKey() != st.SignInKey() {
		return errors.New("the account's AWS sign-in settings changed: sign in again")
	}
	st.Config = cur.Config
	return writeSSO(path, st)
}

func findAccount(f accountsFile, id string) (Account, bool) {
	for _, a := range f.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

// ProjectAccount is the account the user's agents use in a project (its
// own choice, else the default).
func (m *Manager) ProjectAccount(projectID, uid string) (Account, bool) {
	accountsMu.Lock()
	f, err := m.loadAccounts(uid)
	accountsMu.Unlock()
	if err != nil {
		return Account{}, false
	}
	if a, ok := findAccount(f, f.Projects[projectID]); ok {
		return a, true
	}
	return findAccount(f, f.Default)
}

// SSOAccount is the account the user's agents use in a project, if it
// signs in to AWS from the browser (either way).
func (m *Manager) SSOAccount(projectID, uid string) (Account, awssso.State, bool) {
	a, ok := m.ProjectAccount(projectID, uid)
	if !ok || a.Kind != KindBedrock {
		return Account{}, awssso.State{}, false
	}
	st, err := readSSO(m.AccountSSOPath(uid, a.ID))
	if err != nil {
		return Account{}, awssso.State{}, false
	}
	return a, st, true
}

// AccountName is the name of one of the user's accounts.
func (m *Manager) AccountName(uid, id string) string {
	accountsMu.Lock()
	f, _ := m.loadAccounts(uid)
	accountsMu.Unlock()
	a, _ := findAccount(f, id)
	return a.Name
}

// bedrockHosts are the Amazon Bedrock endpoints the user's agents reach in
// a project, as allowlist entries: when their environment (the account's,
// with whatever the other env files set) runs Claude Code on Bedrock.
// Claude Code calls bedrock-runtime for the models and bedrock for
// inference profiles.
func (m *Manager) bedrockHosts(projectID, uid string) []string {
	env := m.agentEnv(projectID, uid, nil)
	if !onBedrock(env) {
		return nil
	}
	region := env["AWS_REGION"]
	if region == "" {
		region = env["AWS_DEFAULT_REGION"]
	}
	if region == "" {
		region = "us-east-1" // Claude Code's default
	}
	var out []string
	for _, r := range []string{region, env["ANTHROPIC_SMALL_FAST_MODEL_AWS_REGION"]} {
		if awssso.ValidRegion(r) {
			d := r + "." + awssso.DNSSuffix(r) + ":443"
			out = append(out, "bedrock-runtime."+d, "bedrock."+d)
		}
	}
	return out
}

// agentEnv is the environment the env files give the user's agents in a
// project, over base (KEY=VALUE, as os.Environ gives it), each value
// without the quotes it may be written in.
func (m *Manager) agentEnv(projectID, uid string, base []string) map[string]string {
	env := map[string]string{}
	for _, kv := range base {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	for _, f := range m.envFiles(projectID, uid) {
		for k, v := range readEnv(f) {
			env[k] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return env
}

// onBedrock reports whether env runs Claude Code on Amazon Bedrock.
func onBedrock(env map[string]string) bool {
	v := strings.ToLower(env[EnvUseBedrock])
	return v == "1" || v == "true"
}

// TakesBedrockModelIDs reports whether the user's agents in a project may
// call a Claude model by its Amazon Bedrock ID
// (global.anthropic.claude-sonnet-5-5): their environment, over base (the
// server's own for an agent that runs on it), runs Claude Code on Bedrock,
// or sends it to an endpoint of its own (ANTHROPIC_BASE_URL), which may
// name models that way. Anthropic's own API doesn't know these IDs.
func (m *Manager) TakesBedrockModelIDs(projectID, uid string, base []string) bool {
	env := m.agentEnv(projectID, uid, base)
	return onBedrock(env) || strings.TrimSpace(env["ANTHROPIC_BASE_URL"]) != ""
}
