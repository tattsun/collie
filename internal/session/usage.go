package session

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Plan usage per user and account. Agents run with their session owner's
// accounts, so what a session reports belongs to its owner, and is only
// shown to them. It is kept in the user's data directory so it survives
// restarts (and goes away with the user).
//
// A user can have several Claude accounts (two subscriptions, say, one per
// project or paddock), so Claude's is kept by account: under the key
// "claude:<id>" of the account the session's agent started with. A Claude
// agent that runs without one of the user's accounts (on the host, signed
// in as the server's user) reports to "claude".
//
// Codex is signed in for each paddock on its own (sandbox/signins.go),
// maybe with another ChatGPT account, so its usage is kept by paddock:
// under "codex:<paddock id>", and that of the default paddock's sign-in
// (and of Codex on the host) under "codex". The other agents report none.

// UsageKey names whose plan usage it is: a Claude account's
// ("claude:<id>"), or that of Codex's sign-in for a paddock ("codex:<id>")
// when account is set, else the agent's own. The keys of a user's pages'
// "usage" (in "state", and the "key" of a "usage" message) are these.
func UsageKey(agentName, account string) string {
	if account == "" {
		return agentName
	}
	return agentName + ":" + account
}

var usageKeyRe = regexp.MustCompile(`^([a-z][a-z0-9_-]{0,31})(?::([A-Za-z0-9_-]{1,64}))?$`)

// parseUsageKey splits a UsageKey into its agent and account.
func parseUsageKey(key string) (agentName, account string, ok bool) {
	m := usageKeyRe.FindStringSubmatch(key)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// PlanUsage is the plan usage of one of a user's accounts as their pages
// get it: Agent's, and for Claude, Account's when its sessions ran with
// one of the user's Claude accounts. Name is that account's name, when the
// user has more than one Claude account to tell apart. For Codex, Paddock
// is the one whose sign-in it is of ("" the default one); the pages know
// its name, and where else Codex is signed in.
type PlanUsage struct {
	model.Usage
	Agent   string `json:"agent"`
	Account string `json:"account,omitempty"`
	Name    string `json:"name,omitempty"`
	Paddock string `json:"paddock,omitempty"`
}

// usageKeyFor is where the plan usage that uid's agent (agentName) of
// project p reports goes: for Claude, the account it starts with (the one
// chosen for p, else for its paddock, else the user's default), as the env
// files give it to the agent (see sandbox.Manager.HostEnv and Exec); for
// Codex in a container, the sign-in mounted there, its paddock's.
func (m *Manager) usageKeyFor(p model.Project, uid, agentName string) string {
	if m.sb == nil {
		return agentName
	}
	switch agentName {
	case "claude":
		if a, ok := m.sb.ProjectAccount(p.ID, uid); ok {
			return UsageKey(agentName, a.ID)
		}
	case "codex":
		if p.Isolated() {
			return UsageKey(agentName, m.sb.SignInsOf(p.ID, uid).Paddock)
		}
	}
	return agentName
}

// splitCodexUsage takes apart, as Collie starts, what Codex's sign-ins for
// paddocks reported before each had usage of its own: all of it went to
// "codex", where one account's windows lie among another's. The sessions
// that did say so; each gets the key it reports to from now on. Their
// owners' "codex" can't be told apart any more and goes: Codex says its
// usage again when it next starts.
func (m *Manager) splitCodexUsage() {
	mixed := map[string]bool{}
	for _, s := range m.st.Sessions() {
		if s.Agent != "codex" || s.UsageKey != "codex" {
			continue
		}
		p, ok := m.st.Project(s.ProjectID)
		if !ok {
			continue
		}
		if key := m.usageKeyFor(p, s.Owner, s.Agent); key != s.UsageKey {
			m.st.UpdateSession(s.ID, func(x *model.Session) { x.UsageKey = key })
			mixed[s.Owner] = true
		}
	}
	for uid := range mixed {
		m.dropUsage(uid, "codex")
	}
}

// usagePath is "" without a data directory for users (then it is only
// kept in memory). Before usage was kept by account, it was in
// usage.json (oldUsagePath).
func (m *Manager) usagePath(uid string) string {
	if m.sb == nil {
		return ""
	}
	return filepath.Join(m.sb.UserDir(uid), "plan-usage.json")
}

func (m *Manager) oldUsagePath(uid string) string {
	return filepath.Join(m.sb.UserDir(uid), "usage.json")
}

// usageLocked returns the user's usage by UsageKey, loading it on first
// use. m.umu must be held.
func (m *Manager) usageLocked(uid string) map[string]model.Usage {
	u, ok := m.usage[uid]
	if ok {
		return u
	}
	u = map[string]model.Usage{}
	if p := m.usagePath(uid); p != "" {
		b, err := os.ReadFile(p)
		old := errors.Is(err, os.ErrNotExist)
		if old {
			b, err = os.ReadFile(m.oldUsagePath(uid))
		}
		if err == nil {
			_ = json.Unmarshal(b, &u)
		}
		if old {
			// Kept by agent, Claude's mixed all of the user's Claude
			// accounts: it is learned again from their sessions' next
			// reports. Codex's is still right.
			delete(u, "claude")
		}
	}
	m.usage[uid] = u
	return u
}

// UsageFor is the user's plan usage, by UsageKey. That of a Claude
// account they no longer have, or of a paddock they no longer see, is left
// out.
func (m *Manager) UsageFor(uid string) map[string]PlanUsage {
	m.umu.Lock()
	all := maps.Clone(m.usageLocked(uid))
	m.umu.Unlock()
	names := m.claudeAccountNames(uid)
	out := map[string]PlanUsage{}
	for k, u := range all {
		if v, ok := m.planUsage(uid, k, u, names); ok {
			out[k] = v
		}
	}
	return out
}

// claudeNames are the names of a user's Claude accounts by id, and
// whether they are needed to tell their plans apart: more than one of
// them may have one (a subscription, or a custom account that may hold
// its token; not an API key or Bedrock).
type claudeNames struct {
	byID map[string]string
	tell bool
}

func (m *Manager) claudeAccountNames(uid string) claudeNames {
	var out claudeNames
	if m.sb == nil {
		return out
	}
	v, err := m.sb.Accounts(uid)
	if err != nil {
		return out
	}
	out.byID = map[string]string{}
	plans := 0
	for _, a := range v.Accounts {
		out.byID[a.ID] = a.Name
		if a.Kind == sandbox.KindSubscription || a.Kind == sandbox.KindCustom {
			plans++
		}
	}
	out.tell = plans > 1
	return out
}

// planUsage is u (kept under key) as the user's pages get it, with the
// account's name when it tells it apart; not ok for an account they don't
// have (any more), or a paddock they don't see.
func (m *Manager) planUsage(uid, key string, u model.Usage, names claudeNames) (PlanUsage, bool) {
	agentName, account, ok := parseUsageKey(key)
	if !ok {
		return PlanUsage{}, false
	}
	if agentName == "codex" {
		return PlanUsage{Usage: u, Agent: agentName, Paddock: account}, m.paddockSeen(uid, account)
	}
	v := PlanUsage{Usage: u, Agent: agentName, Account: account}
	if account != "" {
		name, have := names.byID[account]
		if !have {
			return PlanUsage{}, false
		}
		if names.tell {
			v.Name = name
		}
	}
	return v, true
}

// reportUsage keeps what uid's agent reported of the plan usage of the
// account it runs with (key: see UsageKey).
func (m *Manager) reportUsage(uid, key string, upd model.Usage) {
	if upd.UpdatedAt == 0 {
		upd.UpdatedAt = model.NowMs()
	}
	// Each window stamped with when it was reported, for CombineUsage.
	upd.Windows = slices.Clone(upd.Windows)
	for i := range upd.Windows {
		if upd.Windows[i].At == 0 {
			upd.Windows[i].At = upd.UpdatedAt
		}
	}
	m.keepUsage(uid, key, func(old model.Usage) model.Usage { return model.MergeUsage(old, upd) })
}

// UsageElsewhere takes uid's usage of an agent account as another server
// knows it: its sessions of projects elsewhere (Remote) run with the same
// accounts, so what it saw last of each window counts here too. key is
// the other server's UsageKey for it: a key of its pages' "usage" in
// "state", or the "key" of a "usage" message. A Claude account's key
// names it by its id, which is the same there (the user's accounts are
// copies of theirs here); Codex's for a paddock names the paddock, by its
// id too. (A server from before Codex's was kept by paddock sends it all
// as "codex": here, the default paddock's.) The other server's "claude", a
// Claude agent that ran without one of the user's accounts, signed in as
// that server's user, is no account of theirs here, and is left out; as is
// what a server from before usage was kept by account sends for "claude",
// which mixes accounts.
func (m *Manager) UsageElsewhere(uid, key string, u model.Usage) {
	if u.UpdatedAt == 0 || key == "claude" {
		return
	}
	if _, _, ok := parseUsageKey(key); !ok {
		return
	}
	m.keepUsage(uid, key, func(old model.Usage) model.Usage { return model.CombineUsage(old, u) })
}

// keepUsage sets the user's usage of an account (key: see UsageKey) to
// what f makes of it, keeps it and tells their pages, if it changed.
func (m *Manager) keepUsage(uid, key string, f func(old model.Usage) model.Usage) {
	if uid == "" || key == "" {
		return
	}
	m.umu.Lock()
	all := m.usageLocked(uid)
	old := all[key]
	cur := f(old)
	if reflect.DeepEqual(old, cur) {
		m.umu.Unlock()
		return
	}
	all[key] = cur
	m.saveUsage(uid, all)
	m.umu.Unlock()
	v, ok := m.planUsage(uid, key, cur, m.claudeAccountNames(uid))
	if !ok {
		return
	}
	m.hub.BroadcastWhere(map[string]any{"t": "usage", "key": key, "agent": v.Agent, "usage": v}, func(id string) bool { return id == uid })
}

// saveUsage writes the user's usage to their file. m.umu must be held.
func (m *Manager) saveUsage(uid string, all map[string]model.Usage) {
	p := m.usagePath(uid)
	if p == "" {
		return
	}
	b, err := json.Marshal(all)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
			err = os.WriteFile(p, b, 0o600)
		}
	}
	if err != nil {
		log.Printf("save usage of %s: %v", uid, err)
		return
	}
	_ = os.Remove(m.oldUsagePath(uid))
}

// dropUsage forgets the user's usage under key (see UsageKey).
func (m *Manager) dropUsage(uid, key string) {
	m.umu.Lock()
	all := m.usageLocked(uid)
	_, had := all[key]
	if had {
		delete(all, key)
		m.saveUsage(uid, all)
	}
	m.umu.Unlock()
	if had {
		m.PushUsage(uid)
	}
}

// PushUsage tells the user's pages all of their plan usage again, after
// a change of their Claude accounts: which accounts it is shown for, and
// by what names, may have changed with it.
func (m *Manager) PushUsage(uid string) {
	if !slices.Contains(m.hub.Users(), uid) {
		return
	}
	m.hub.BroadcastWhere(map[string]any{"t": "usages", "usage": m.UsageFor(uid)}, func(id string) bool { return id == uid })
}

func (m *Manager) forgetUsage(uid string) {
	m.umu.Lock()
	delete(m.usage, uid)
	m.umu.Unlock()
}
