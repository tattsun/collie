package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
)

// Claude accounts: a user can keep several named ways of reaching Claude
// (a claude.ai subscription, AWS Bedrock, an API key, anything else that is
// a set of environment variables) and choose which one each project and
// each paddock uses (accountsFile.pick).
//
// Layout under users/<uid>/claude/:
//
//	accounts.json   names, kinds, the default account, the choices for
//	                projects and paddocks
//	<id>.env        the account's KEY=VALUE lines (0600)
//	<id>.sso.json   a Bedrock account's AWS SSO settings and sign-in (sso.go)
//
// The chosen account's env file is passed to every agent / shell exec (see
// envFiles), so a change reaches the next process without recreating the
// container.

const (
	KindSubscription = "subscription"
	KindBedrock      = "bedrock"
	KindAPIKey       = "apikey"
	KindCustom       = "custom"
)

const (
	EnvOAuthToken = "CLAUDE_CODE_OAUTH_TOKEN"
	EnvUseBedrock = "CLAUDE_CODE_USE_BEDROCK"
)

// Account is the public face of an account; its values live in the env file.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type accountsFile struct {
	Accounts []Account         `json:"accounts"`
	Default  string            `json:"default,omitempty"`
	Projects map[string]string `json:"projects,omitempty"` // project id → account id
	// Paddocks (paddock id → account id) are the choices for the user's
	// Home in a paddock and its projects without a choice of their own.
	Paddocks map[string]string `json:"paddocks,omitempty"`
}

// pick is the account the user's agents use in a project in paddock
// paddock ("" the default one): the one chosen for the project, else the
// one chosen for its paddock, else the default. (Everything that needs to
// know asks here, by way of pickAccount: whose key a process gets, whose
// AWS role, whose usage it counts as.)
//
// A paddock keeps a customer's work apart, so an account chosen there that
// was deleted since (its id stays: DeleteAccount) doesn't give way to the
// default: lost, there is none until the user chooses again.
func (f accountsFile) pick(projectID, paddock string) (a Account, lost bool) {
	own, its := f.Projects[projectID], ""
	if paddock != "" {
		its = f.Paddocks[paddock]
	}
	for _, id := range []string{own, its} {
		if a, ok := findAccount(f, id); ok {
			return a, false
		}
	}
	if own != "" || its != "" {
		return Account{}, true
	}
	a, _ = findAccount(f, f.Default)
	return a, false
}

// AccountSpec says which variables a kind takes. Secret ones are never sent
// back to the browser, and an empty value on update keeps what is stored.
type AccountSpec struct {
	Fixed   map[string]string // always written (e.g. CLAUDE_CODE_USE_BEDROCK=1)
	Allowed []string
	Secret  map[string]bool
}

// aliasVars are what Claude Code's model aliases (opus, sonnet, haiku,
// fable) resolve to. Sessions pick a model by alias (--model opus), which
// goes through these; ANTHROPIC_MODEL only counts when they pick none.
var aliasVars = []string{"ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"}

// EnvBedrockPrefix is the cross-region inference profile prefix Claude Code
// tries first for its built-in models (global, us, eu, ...), instead of the
// one it derives from the AWS region.
const EnvBedrockPrefix = "ANTHROPIC_BEDROCK_REGION_PREFIX"

// bedrockPrefixes are the values Claude Code takes for EnvBedrockPrefix.
var bedrockPrefixes = []string{"global", "us", "eu", "apac", "jp", "au"}

var specs = map[string]AccountSpec{
	KindSubscription: {Allowed: []string{EnvOAuthToken}, Secret: map[string]bool{EnvOAuthToken: true}},
	KindAPIKey: {
		Allowed: append([]string{"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_MODEL"}, aliasVars...),
		Secret:  map[string]bool{"ANTHROPIC_API_KEY": true},
	},
	KindBedrock: {
		Fixed: map[string]string{EnvUseBedrock: "1"},
		Allowed: append([]string{"AWS_REGION", "AWS_BEARER_TOKEN_BEDROCK", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
			"ANTHROPIC_MODEL", EnvBedrockPrefix}, aliasVars...),
		Secret: map[string]bool{"AWS_BEARER_TOKEN_BEDROCK": true, "AWS_SECRET_ACCESS_KEY": true, "AWS_SESSION_TOKEN": true},
	},
	KindCustom: {},
}

// KindSpec returns the variable set of a kind.
func KindSpec(kind string) (AccountSpec, bool) {
	s, ok := specs[kind]
	return s, ok
}

// AccountView is an account as the browser sees it: values except secrets
// (only whether they are set), or the raw text for the custom kind.
type AccountView struct {
	Account
	Values  map[string]string `json:"values,omitempty"`
	Secrets map[string]bool   `json:"secrets,omitempty"`
	Raw     string            `json:"raw,omitempty"`
	SSO     *SSOView          `json:"sso,omitempty"` // a Bedrock account that signs in with AWS SSO
	// SignedInAt is when a subscription's token was saved (ms): by it the
	// page tells a new sign-in from the one before.
	SignedInAt int64 `json:"signedInAt,omitempty"`
}

// AccountsView is everything the Claude accounts screen needs.
type AccountsView struct {
	Accounts []AccountView `json:"accounts"`
	Default  string        `json:"default"`
	// Projects and Paddocks: the choices, by project and by paddock id. An
	// id that is none of Accounts' is of one deleted since (AccountLost).
	Projects map[string]string `json:"projects"`
	Paddocks map[string]string `json:"paddocks"`
}

var accountsMu sync.Mutex

func (m *Manager) claudeDir(uid string) string { return filepath.Join(m.UserDir(uid), "claude") }

func (m *Manager) accountsPath(uid string) string {
	return filepath.Join(m.claudeDir(uid), "accounts.json")
}

// AccountEnvPath is the env file of an account.
func (m *Manager) AccountEnvPath(uid, id string) string {
	return filepath.Join(m.claudeDir(uid), id+".env")
}

func (m *Manager) loadAccounts(uid string) (accountsFile, error) {
	var f accountsFile
	b, err := os.ReadFile(m.accountsPath(uid))
	if errors.Is(err, os.ErrNotExist) {
		return f, m.migrateLegacyToken(uid, &f)
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, err
	}
	return f, nil
}

func (m *Manager) saveAccounts(uid string, f accountsFile) error {
	if err := os.MkdirAll(m.claudeDir(uid), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(m.accountsPath(uid), b, 0o600)
}

// migrateLegacyToken turns a CLAUDE_CODE_OAUTH_TOKEN saved in "My
// environment" (how tokens used to be stored) into a first account.
func (m *Manager) migrateLegacyToken(uid string, f *accountsFile) error {
	b, err := os.ReadFile(m.UserEnvPath(uid))
	if err != nil {
		return nil // nothing to migrate; leave the file absent
	}
	var keep []string
	token := ""
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), EnvOAuthToken+"="); ok {
			token = strings.TrimSpace(v)
			continue
		}
		keep = append(keep, l)
	}
	if token == "" {
		return nil
	}
	a := Account{ID: newAccountID(), Name: "Claude subscription", Kind: KindSubscription}
	if err := writeEnv(m.AccountEnvPath(uid, a.ID), map[string]string{EnvOAuthToken: token}, nil); err != nil {
		return err
	}
	f.Accounts = []Account{a}
	f.Default = a.ID
	if err := m.saveAccounts(uid, *f); err != nil {
		return err
	}
	return fsutil.WriteFile(m.UserEnvPath(uid), []byte(strings.TrimLeft(strings.Join(keep, "\n"), "\n")), 0o600)
}

func newAccountID() string { return model.NewID() }

// EnvKeys are the names an environment text sets, sorted (never the
// values: what the audit log keeps).
func EnvKeys(s string) []string {
	keys := []string{}
	for k := range ParseEnv(s) {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ParseEnv reads KEY=VALUE lines (comments and blanks skipped).
func ParseEnv(s string) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, v, ok := strings.Cut(l, "="); ok {
			out[strings.TrimSpace(k)] = v
		}
	}
	return out
}

func readEnv(path string) map[string]string {
	b, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}
	}
	return ParseEnv(string(b))
}

// writeEnv writes vals (sorted, so the file is stable) after the lines of
// preface, if any.
func writeEnv(path string, vals map[string]string, preface []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, l := range preface {
		sb.WriteString(l + "\n")
	}
	for _, k := range keys {
		sb.WriteString(k + "=" + vals[k] + "\n")
	}
	return fsutil.WriteFile(path, []byte(sb.String()), 0o600)
}

// Accounts lists the user's Claude accounts.
func (m *Manager) Accounts(uid string) (AccountsView, error) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return AccountsView{}, err
	}
	v := AccountsView{Accounts: []AccountView{}, Default: f.Default, Projects: f.Projects, Paddocks: f.Paddocks}
	if v.Projects == nil {
		v.Projects = map[string]string{}
	}
	if v.Paddocks == nil {
		v.Paddocks = map[string]string{}
	}
	for _, a := range f.Accounts {
		av := AccountView{Account: a}
		if a.Kind == KindCustom {
			b, _ := os.ReadFile(m.AccountEnvPath(uid, a.ID))
			av.Raw = string(b)
		} else {
			sp := specs[a.Kind]
			av.Values, av.Secrets = map[string]string{}, map[string]bool{}
			for k, val := range readEnv(m.AccountEnvPath(uid, a.ID)) {
				if sp.Secret[k] {
					av.Secrets[k] = val != ""
				} else if _, fixed := sp.Fixed[k]; !fixed {
					av.Values[k] = val
				}
			}
			if a.Kind == KindSubscription && av.Secrets[EnvOAuthToken] {
				if fi, err := os.Stat(m.AccountEnvPath(uid, a.ID)); err == nil {
					av.SignedInAt = fi.ModTime().UnixMilli()
				}
			}
			if a.Kind == KindBedrock {
				if st, err := readSSO(m.AccountSSOPath(uid, a.ID)); err == nil {
					av.SSO = ssoView(st)
				}
			}
		}
		v.Accounts = append(v.Accounts, av)
	}
	return v, nil
}

// AccountInput creates (ID empty) or updates an account. For the built-in
// kinds Values maps variable names to values: an empty value clears a plain
// variable and keeps a secret one. Clear lists variables to drop outright.
// Custom accounts take Raw instead. A Bedrock account signs in with AWS
// SSO when SSO is set (and with the keys in Values when not).
type AccountInput struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Kind   string            `json:"kind"`
	Values map[string]string `json:"values"`
	Clear  []string          `json:"clear"`
	Raw    string            `json:"raw"`
	SSO    *awssso.Config    `json:"sso"`
}

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SaveAccount stores an account and returns its id. The first account
// becomes the default.
func (m *Manager) SaveAccount(uid string, in AccountInput) (string, error) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 60 {
		return "", errors.New("give the account a name (up to 60 characters)")
	}
	f, err := m.loadAccounts(uid)
	if err != nil {
		return "", err
	}
	idx := -1
	for i, a := range f.Accounts {
		if a.ID == in.ID && in.ID != "" {
			idx = i
		} else if strings.EqualFold(a.Name, name) {
			return "", errors.New("an account with that name already exists")
		}
	}
	if in.ID != "" && idx < 0 {
		return "", errors.New("account not found")
	}
	kind := in.Kind
	if idx >= 0 {
		kind = f.Accounts[idx].Kind // the kind of an existing account does not change
	}
	sp, ok := specs[kind]
	if !ok {
		return "", fmt.Errorf("unknown account kind %q", kind)
	}
	// The stored id, never the request's: it names the account's file.
	id := newAccountID()
	if idx >= 0 {
		id = f.Accounts[idx].ID
	}
	path := m.AccountEnvPath(uid, id)
	var sso *awssso.Config
	if kind == KindBedrock && in.SSO != nil {
		c, err := in.SSO.Normalize()
		if err != nil {
			return "", err
		}
		sso = &c
	}
	if kind == KindCustom {
		if err := ValidateEnvText(in.Raw); err != nil {
			return "", err
		}
		if err := os.MkdirAll(m.claudeDir(uid), 0o700); err != nil {
			return "", err
		}
		if err := fsutil.WriteFile(path, []byte(in.Raw), 0o600); err != nil {
			return "", err
		}
	} else {
		vals := readEnv(path)
		allowed := map[string]bool{}
		for _, k := range sp.Allowed {
			allowed[k] = true
		}
		for _, k := range in.Clear {
			if allowed[k] {
				delete(vals, k)
			}
		}
		for k, v := range in.Values {
			if !allowed[k] {
				return "", fmt.Errorf("%s is not a setting of this account type", k)
			}
			v = strings.TrimSpace(v)
			if strings.ContainsAny(v, "\r\n") {
				return "", fmt.Errorf("%s must be a single line", k)
			}
			if k == EnvBedrockPrefix && v != "" && !slices.Contains(bedrockPrefixes, v) {
				return "", fmt.Errorf("the inference profile is one of %s", strings.Join(bedrockPrefixes, ", "))
			}
			switch {
			case v != "":
				vals[k] = v
			case !sp.Secret[k]:
				delete(vals, k)
			}
		}
		for k, v := range sp.Fixed {
			vals[k] = v
		}
		if sso != nil {
			for _, k := range bedrockKeyVars {
				delete(vals, k)
			}
			for _, k := range ssoBlank {
				vals[k] = ""
			}
		}
		if idx < 0 && kind == KindSubscription && vals[EnvOAuthToken] == "" {
			return "", errors.New("the token is required")
		}
		if err := writeEnv(path, vals, nil); err != nil {
			return "", err
		}
		if sso != nil {
			if err := m.saveSSOConfig(uid, id, *sso); err != nil {
				return "", err
			}
		} else if kind == KindBedrock {
			_ = os.Remove(m.AccountSSOPath(uid, id))
		}
	}
	a := Account{ID: id, Name: name, Kind: kind}
	if idx >= 0 {
		f.Accounts[idx] = a
	} else {
		f.Accounts = append(f.Accounts, a)
		if f.Default == "" {
			f.Default = id
		}
	}
	return id, m.saveAccounts(uid, f)
}

// SaveSubscriptionToken stores a `claude setup-token` token: into the
// account id if given; else, with add, into a new account named name (a
// second plan beside the first); else into the user's first subscription
// account (creating one named name when there is none).
func (m *Manager) SaveSubscriptionToken(uid, id, name, token string, add bool) (string, error) {
	token = strings.Join(strings.Fields(token), "") // tokens copied from a narrow terminal may carry line breaks
	if token == "" {
		return "", errors.New("the token is empty")
	}
	if id == "" && add {
		var err error
		if name, err = m.NewAccountName(uid, name, "Claude subscription"); err != nil {
			return "", err
		}
	}
	if id == "" && !add {
		v, err := m.Accounts(uid)
		if err != nil {
			return "", err
		}
		for _, a := range v.Accounts {
			if a.Kind == KindSubscription {
				id = a.ID
				name = a.Name
				break
			}
		}
	}
	if name == "" {
		name = "Claude subscription"
	}
	return m.SaveAccount(uid, AccountInput{ID: id, Name: name, Kind: KindSubscription, Values: map[string]string{EnvOAuthToken: token}})
}

// RenameAccount gives uid's account id, which must be of the given kind, a
// new name and changes nothing else: its token and settings stay as they
// are. It returns the name the account had.
func (m *Manager) RenameAccount(uid, id, kind, name string) (string, error) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return "", errors.New("give the account a name (up to 60 characters)")
	}
	f, err := m.loadAccounts(uid)
	if err != nil {
		return "", err
	}
	idx := -1
	for i, a := range f.Accounts {
		if a.ID == id && id != "" {
			idx = i
		} else if strings.EqualFold(a.Name, name) {
			return "", errors.New("an account with that name already exists")
		}
	}
	if idx < 0 || f.Accounts[idx].Kind != kind {
		return "", errors.New("account not found")
	}
	from := f.Accounts[idx].Name
	f.Accounts[idx].Name = name
	return from, m.saveAccounts(uid, f)
}

// NewAccountName is the name a new account of uid's gets: name, unless
// another account has it already (an error); with no name, base, or
// "base 2", "base 3"… when that is taken. Lets a sign-in fail before it
// starts rather than after.
func (m *Manager) NewAccountName(uid, name, base string) (string, error) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return "", err
	}
	taken := func(n string) bool {
		return slices.ContainsFunc(f.Accounts, func(a Account) bool { return strings.EqualFold(a.Name, n) })
	}
	if name = strings.TrimSpace(name); name != "" {
		if len(name) > 60 {
			return "", errors.New("give the account a name (up to 60 characters)")
		}
		if taken(name) {
			return "", errors.New("an account with that name already exists")
		}
		return name, nil
	}
	name = base
	for i := 2; taken(name); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name, nil
}

// DeleteAccount removes an account. The default moves to another account if
// it was the one deleted, and projects of the default paddock that used it
// go back to the default. Inside a paddock its id stays where it was
// chosen: agents there don't go on with another account by themselves
// (accountsFile.pick), but for a project whose paddock has one chosen,
// which is the same customer's.
func (m *Manager) DeleteAccount(uid, id string) error {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return err
	}
	var keep []Account
	for _, a := range f.Accounts {
		if a.ID != id {
			keep = append(keep, a)
		}
	}
	if len(keep) == len(f.Accounts) {
		return errors.New("account not found")
	}
	f.Accounts = keep
	if f.Default == id {
		f.Default = ""
		if len(keep) > 0 {
			f.Default = keep[0].ID
		}
	}
	for p, a := range f.Projects {
		if a != id {
			continue
		}
		// (A project Collie can't place isn't in a paddock it knows.)
		if pd := m.paddock(p); !paddockIDRe.MatchString(pd) || hasAccount(f, f.Paddocks[pd]) {
			delete(f.Projects, p)
		}
	}
	_ = os.Remove(m.AccountEnvPath(uid, id))
	_ = os.Remove(m.AccountSSOPath(uid, id))
	_ = os.Remove(m.accountCopyPath(uid, filepath.Base(m.AccountEnvPath(uid, id))))
	return m.saveAccounts(uid, f)
}

func hasAccount(f accountsFile, id string) bool {
	for _, a := range f.Accounts {
		if a.ID == id {
			return true
		}
	}
	return false
}

// SetDefaultAccount picks the account used where none is chosen.
func (m *Manager) SetDefaultAccount(uid, id string) error {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return err
	}
	if !hasAccount(f, id) {
		return errors.New("account not found")
	}
	f.Default = id
	return m.saveAccounts(uid, f)
}

// SetProjectAccount picks the account the user's agents in a project use
// ("" goes back to its paddock's, or the default).
func (m *Manager) SetProjectAccount(uid, projectID, id string) error {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return err
	}
	if id != "" && !hasAccount(f, id) {
		return errors.New("account not found")
	}
	if f.Projects == nil {
		f.Projects = map[string]string{}
	}
	if id == "" {
		delete(f.Projects, projectID)
	} else {
		f.Projects[projectID] = id
	}
	return m.saveAccounts(uid, f)
}

// SetPaddockAccount picks the account the user's agents use in their Home
// in a paddock and in its projects without a choice of their own ("" goes
// back to the default). It takes the place of a choice made for that Home
// itself, and an account of projects there that was deleted since.
func (m *Manager) SetPaddockAccount(uid, paddock, id string) error {
	if !paddockIDRe.MatchString(paddock) {
		return errors.New("no such paddock")
	}
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err != nil {
		return err
	}
	if id != "" && !hasAccount(f, id) {
		return errors.New("account not found")
	}
	if id == "" {
		delete(f.Paddocks, paddock)
	} else {
		if f.Paddocks == nil {
			f.Paddocks = map[string]string{}
		}
		f.Paddocks[paddock] = id
	}
	for p, a := range f.Projects {
		if m.paddock(p) == paddock && (m.isWalled(p) || id != "" && !hasAccount(f, a)) {
			delete(f.Projects, p)
		}
	}
	return m.saveAccounts(uid, f)
}

// forgetAccounts forgets the accounts the user chose for a paddock and for
// these projects (its): the paddock is gone, or they left its group.
func (m *Manager) forgetAccounts(uid, paddock string, projects []string) {
	accountsMu.Lock()
	defer accountsMu.Unlock()
	f, err := m.loadAccounts(uid)
	if err == nil {
		n := len(f.Paddocks) + len(f.Projects)
		delete(f.Paddocks, paddock)
		for _, p := range projects {
			delete(f.Projects, p)
		}
		if len(f.Paddocks)+len(f.Projects) == n {
			return
		}
		err = m.saveAccounts(uid, f)
	}
	if err != nil {
		log.Printf("the Claude accounts of %s for paddock %s: %v", uid, paddock, err)
	}
}

// accountChoosers lists the users who chose an account for the paddock, or
// for one of these projects (its).
func (m *Manager) accountChoosers(paddock string, projects []string) []string {
	var out []string
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "claude", "accounts.json"))
	for _, p := range files {
		uid := filepath.Base(filepath.Dir(filepath.Dir(p)))
		accountsMu.Lock()
		f, err := m.loadAccounts(uid)
		accountsMu.Unlock()
		if err != nil {
			continue
		}
		_, in := f.Paddocks[paddock]
		if in || slices.ContainsFunc(projects, func(id string) bool { return f.Projects[id] != "" }) {
			out = append(out, uid)
		}
	}
	return out
}

// pickAccount is accountsFile.pick for the user's agents in the project.
func (m *Manager) pickAccount(projectID, uid string) (a Account, lost bool) {
	pd := m.paddock(projectID)
	accountsMu.Lock()
	f, err := m.loadAccounts(uid)
	accountsMu.Unlock()
	if err != nil {
		return Account{}, false
	}
	return f.pick(projectID, pd)
}

// AccountLost reports whether the account the user chose for the project,
// or for its paddock, was deleted since: their Claude agents have none
// there until they choose again.
func (m *Manager) AccountLost(projectID, uid string) bool {
	_, lost := m.pickAccount(projectID, uid)
	return lost
}

// accountPath is the env file of the account the user's agents use in the
// project ("" when there is none), whole: their processes get accountFile.
func (m *Manager) accountPath(projectID, uid string) string {
	a, _ := m.pickAccount(projectID, uid)
	if a.ID == "" {
		return ""
	}
	return m.AccountEnvPath(uid, a.ID)
}

// accountFile is the env file of the account the user's processes in the
// project get: the account's own (accountPath), but behind a paddock's
// fence (fenced) only its agents' sign-in and model settings (agentKey),
// and for an account that uses Bedrock its AWS settings (accountKey), in a
// copy. A custom account may hold any variable, which would otherwise
// reach into every paddock, as My environment doesn't. Should the copy
// fail, they get none of it rather than all of it.
func (m *Manager) accountFile(projectID, uid string) string {
	path := m.accountPath(projectID, uid)
	if path == "" || !m.fenced(projectID) {
		return path
	}
	vals := readEnv(path)
	bedrock := envOn(vals[EnvUseBedrock])
	keep := maps.Clone(vals)
	maps.DeleteFunc(keep, func(k, _ string) bool { return !accountKey(k, bedrock) })
	if len(keep) == len(vals) {
		_ = os.Remove(m.accountCopyPath(uid, filepath.Base(path))) // (an older one)
		return path
	}
	return writeCopy(m.accountCopyPath(uid, filepath.Base(path)), keep)
}

// accountCopyPath is where accountFile keeps its copy of the account's env
// file (named name).
func (m *Manager) accountCopyPath(uid, name string) string {
	return filepath.Join(m.UserDir(uid), "paddock-env", "account-"+strings.TrimSuffix(name, ".env")+".env")
}

// accountKey reports whether key, in a Claude account's env file, reaches
// the user's processes behind a paddock's fence: the agents' sign-in and
// model settings (agentKey), and for an account that uses Bedrock its AWS
// settings, but none that points at a file or configuration to load.
func accountKey(key string, bedrock bool) bool {
	if agentKey(key) {
		return true
	}
	k := strings.ToUpper(strings.TrimSpace(key))
	return bedrock && slices.Contains(bedrockKeys, k)
}

// bedrockKeys are the AWS variables an account on Amazon Bedrock brings
// behind a paddock's fence: its region and credentials, not what points
// the SDK at other files, endpoints or credential servers.
var bedrockKeys = []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_BEARER_TOKEN_BEDROCK", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"}

// AccountKeysLeft lists the keys of the Claude account the user's agents
// use in a paddock (where a project has no other chosen) that don't reach
// behind its fence (accountKey), sorted: for the paddock's page to say so.
func (m *Manager) AccountKeysLeft(uid, paddock string) []string {
	accountsMu.Lock()
	f, err := m.loadAccounts(uid)
	accountsMu.Unlock()
	if err != nil {
		return nil
	}
	a, _ := f.pick("", paddock)
	if a.ID == "" {
		return nil
	}
	vals := readEnv(m.AccountEnvPath(uid, a.ID))
	bedrock := envOn(vals[EnvUseBedrock])
	var out []string
	for k := range vals {
		if !accountKey(k, bedrock) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// envOn reports whether an env value turns something on (not "", 0 or
// false).
func envOn(v string) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(v), `"'`)) {
	case "", "0", "false":
		return false
	}
	return true
}

// ValidateEnvText checks KEY=VALUE lines.
func ValidateEnvText(content string) error {
	for i, line := range strings.Split(content, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, _, ok := strings.Cut(l, "=")
		if !ok || !envKeyRe.MatchString(strings.TrimSpace(k)) {
			return fmt.Errorf("line %d: expected KEY=VALUE", i+1)
		}
	}
	return nil
}
