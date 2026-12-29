package session

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/sandbox"
)

// Each user's own variables for a paddock: what their agents and shells
// in its Home and its projects get instead of My environment, of which
// only the agents' own keys reach inside (sandbox/paddock.go).

// PaddockEnvView is the user's variables for a paddock, and the keys of My
// environment that reach inside it all the same.
type PaddockEnvView struct {
	Env string `json:"env"`
	// Keys are what Env sets, by name.
	Keys []string `json:"keys"`
	// FromMine are the agents' sign-in and model settings from My
	// environment, which reach every paddock.
	FromMine []string `json:"fromMine"`
	// AccountLeft are the keys of the Claude account the user's agents use
	// there that don't reach inside: all but its agents' and AWS's (a
	// custom account may hold any).
	AccountLeft []string `json:"accountLeft"`
}

// PaddockEnv is the user's own variables for a paddock they see.
func (m *Manager) PaddockEnv(a Actor, id string) (PaddockEnvView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockEnvView{}, err
	}
	if m.sb == nil {
		return PaddockEnvView{}, errors.New("isolation is not available")
	}
	v := PaddockEnvView{Keys: []string{}, FromMine: []string{}}
	if path := m.sb.PaddockEnvPath(a.ID, pd.ID); path != "" {
		b, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return v, err
		}
		v.Env, v.Keys = string(b), noNil(sandbox.EnvKeys(string(b)))
	}
	mine, _ := m.UserEnv(a.ID)
	if keys := sandbox.AgentKeys(mine); keys != nil {
		v.FromMine = keys
	}
	v.AccountLeft = m.sb.AccountKeysLeft(a.ID, pd.ID)
	if v.AccountLeft == nil {
		v.AccountLeft = []string{}
	}
	return v, nil
}

// SetPaddockEnv saves the user's own variables for a paddock they see.
// The server has checked a fresh passkey: they reach inside it. Like My
// environment, they reach the agents and terminals started from now on.
// was, if not nil, is what the user changed them from: with something else
// there by now they stay (ErrPaddockChanged).
func (m *Manager) SetPaddockEnv(a Actor, id, content string, was *string) error {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return err
	}
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	path := m.sb.PaddockEnvPath(a.ID, pd.ID)
	if path == "" {
		return ErrNotFound
	}
	var refused []string
	for _, k := range sandbox.EnvKeys(content) {
		if sandbox.AgentSettingRefused(k) {
			refused = append(refused, k)
		}
	}
	if len(refused) > 0 {
		slices.Sort(refused)
		return fmt.Errorf("variables for a paddock can't set %s: they would point the agents at other files or bring in configuration, past what the paddock lets in", strings.Join(refused, ", "))
	}
	m.paddockEnvMu.Lock()
	defer m.paddockEnvMu.Unlock()
	if was != nil {
		b, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if meanwhile(was, &content, string(b)) {
			return ErrPaddockChanged
		}
	}
	if err := writeEnvFile(path, content); err != nil {
		return err
	}
	m.record(a, audit.Entry{Action: audit.PaddockEnv, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name,
		Detail: map[string]any{"keys": sandbox.EnvKeys(content)}})
	return nil
}
