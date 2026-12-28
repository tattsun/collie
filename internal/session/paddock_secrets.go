package session

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// A paddock's secrets are variables its owner (a group's owners) sets for
// every member's Home and sessions in it: a project's secrets, for the
// whole paddock. Collie hands their values back to nobody, its owner
// included (its members' processes there get them); its members see
// their names. They may not set what project secrets may not,
// nor more (sandbox.PaddockSecretReserved), and only credentials' names
// reach the members' Homes there (sandbox.PaddockSecretInHome). Like
// project secrets, they reach the agents and terminals started from then
// on.

// Limits on a paddock's secrets.
const (
	maxPaddockSecrets     = 100
	maxPaddockSecretBytes = 16 << 10
)

// PaddockSecretsReq changes a paddock's secrets: Set gives values (new
// names, or new values for some), Remove names those to take away. The
// others keep the values they have.
type PaddockSecretsReq struct {
	Set    map[string]string `json:"set"`
	Remove []string          `json:"remove"`
	// Was tells, for some of these, the values the page had seen there
	// apart from any others (PaddockSecretsView.Revs; "" for none): with
	// another one there by now nothing is changed (ErrPaddockChanged).
	Was map[string]string `json:"was"`
	// Fresh: the request's session made a recent passkey check; setting a
	// value needs it (ErrFreshWiden), taking one away doesn't.
	Fresh bool `json:"-"`
}

// PaddockSecretsView names a paddock's secrets: Keys are those its
// members' processes get, Ignored those an older file still has but
// nobody gets; NotInHome those of Keys that reach its projects only, not
// its members' Homes (sandbox.PaddockSecretInHome: not a credential's
// name).
type PaddockSecretsView struct {
	Keys      []string `json:"keys"`
	Ignored   []string `json:"ignored"`
	NotInHome []string `json:"notInHome"`
	// Revs: for those who may change them, which value each has now, in a
	// word that says nothing of it (sandbox.PaddockSecretRevs).
	Revs map[string]string `json:"revs,omitempty"`
}

var errNoSandbox = errors.New("isolation is not available")

// PaddockSecrets names the secrets of a paddock the user sees.
func (m *Manager) PaddockSecrets(a Actor, id string) (PaddockSecretsView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockSecretsView{}, err
	}
	if m.sb == nil {
		return PaddockSecretsView{}, errNoSandbox
	}
	keys, ignored := m.sb.PaddockSecretKeys(pd.ID)
	notInHome := slices.DeleteFunc(slices.Clone(keys), sandbox.PaddockSecretInHome)
	v := PaddockSecretsView{Keys: noNil(keys), Ignored: noNil(ignored), NotInHome: noNil(notInHome)}
	if m.PaddockManageable(a.ID, pd) {
		v.Revs = m.sb.PaddockSecretRevs(pd.ID)
	}
	return v, nil
}

func noNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// SetPaddockSecrets changes the secrets of a paddock the user manages.
func (m *Manager) SetPaddockSecrets(a Actor, id string, req PaddockSecretsReq) (model.Paddock, error) {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return pd, err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return pd, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	if m.sb == nil {
		return pd, errNoSandbox
	}
	var reserved []string
	for k, v := range req.Set {
		if !envKeyRe.MatchString(k) {
			return pd, fmt.Errorf("%q isn't a variable's name (letters, digits and _, not starting with a digit)", k)
		}
		if sandbox.PaddockSecretReserved(k) {
			reserved = append(reserved, k)
		}
		switch {
		case strings.TrimSpace(v) == "":
			return pd, fmt.Errorf("%s needs a value", k)
		case strings.ContainsAny(v, "\x00\r\n"):
			return pd, fmt.Errorf("%s: a value is one line", k)
		case len(v) > maxPaddockSecretBytes:
			return pd, fmt.Errorf("%s: a value has at most %d bytes", k, maxPaddockSecretBytes)
		}
	}
	if len(reserved) > 0 {
		slices.Sort(reserved)
		return pd, fmt.Errorf("a paddock's secrets can't set %s: for every member, they would change which account an agent uses, where its traffic goes, or what their tools run. Each member sets those for themselves, in their variables for the paddock", strings.Join(reserved, ", "))
	}
	if len(req.Was) > 0 {
		now := m.sb.PaddockSecretRevs(pd.ID)
		for k, was := range req.Was {
			_, there := now[k]
			// (Removed there as it is to be here: nothing is lost.)
			if _, set := req.Set[k]; now[k] != was && (set || there) {
				return pd, ErrPaddockChanged
			}
		}
	}
	have, ignored := m.sb.PaddockSecretKeys(pd.ID)
	var set, changed, removed []string
	for k := range req.Set {
		if slices.Contains(have, k) {
			changed = append(changed, k)
		} else {
			set = append(set, k)
		}
	}
	for _, k := range req.Remove {
		if _, again := req.Set[k]; !again && (slices.Contains(have, k) || slices.Contains(ignored, k)) && !slices.Contains(removed, k) {
			removed = append(removed, k)
		}
	}
	if len(set)+len(changed)+len(removed) == 0 {
		return pd, nil
	}
	if len(set)+len(changed) > 0 && !req.Fresh {
		return pd, ErrFreshWiden
	}
	if len(have)+len(set)-len(removed) > maxPaddockSecrets {
		return pd, fmt.Errorf("a paddock has at most %d secrets", maxPaddockSecrets)
	}
	next := pd
	next.Secrets = slices.DeleteFunc(append(slices.Clone(have), set...), func(k string) bool { return slices.Contains(removed, k) })
	slices.Sort(next.Secrets)
	if err := m.policy(a, PaddockChange{Op: "change", Paddock: next, Changed: []string{"secrets"}, Was: pd}); err != nil {
		return pd, err
	}
	if _, err := m.sb.SetPaddockSecrets(pd.ID, req.Set, removed); err != nil {
		return pd, err
	}
	keys, _ := m.sb.PaddockSecretKeys(pd.ID)
	np, ok := m.st.UpdatePaddock(pd.ID, func(x *model.Paddock) { x.Secrets, x.UpdatedAt = keys, model.NowMs() })
	if !ok {
		m.sb.RemovePaddock(pd.ID) // deleted meanwhile
		return pd, ErrNotFound
	}
	m.pushPaddock(np)
	slices.Sort(set)
	slices.Sort(changed)
	slices.Sort(removed)
	d := map[string]any{}
	for k, v := range map[string][]string{"added": set, "changed": changed, "removed": removed} {
		if len(v) > 0 {
			d[k] = v
		}
	}
	m.record(a, m.paddockEntry(np, audit.Entry{Action: audit.PaddockSecrets, Detail: d}))
	return np, nil
}
