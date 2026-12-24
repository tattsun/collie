package session

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// What moving a project into a paddock changes for the mover's own
// agents in it (PaddockMove.Mine), and what of the move is taken only as
// its preview showed it: the owners of its repositories.

// moveMine is what changes for uid's own agents in a project moving from
// paddock from ("" the default one) into pd.
func (m *Manager) moveMine(uid, from string, pd model.Paddock) *MoveMine {
	mine := &MoveMine{EnvFrom: from}
	// Their variables that reach its agents now: My environment's, in the
	// default paddock; theirs for the paddock, and My environment's
	// agents' keys, in another. There: theirs for pd, and the same keys.
	own, _ := m.UserEnv(uid)
	reach := func(paddock string) map[string]string {
		if paddock == "" {
			return sandbox.ParseEnv(own)
		}
		out := m.paddockEnvVals(uid, paddock)
		for _, k := range sandbox.AgentKeys(own) {
			out[k] = ""
		}
		return out
	}
	now, there := reach(from), reach(pd.ID)
	for k := range now {
		if _, ok := there[k]; !ok {
			mine.EnvLeft = append(mine.EnvLeft, k)
		}
	}
	slices.Sort(mine.EnvLeft)
	if v, err := m.bringView(uid, pd); err == nil {
		for _, it := range v.Items {
			if !it.On {
				mine.Left = append(mine.Left, MoveItem{Kind: it.Kind, Name: it.Name})
			}
		}
		mine.Connectors = v.Connectors
	}
	return mine
}

// paddockEnvVals are the user's own variables for a paddock.
func (m *Manager) paddockEnvVals(uid, paddock string) map[string]string {
	path := m.sb.PaddockEnvPath(uid, paddock)
	if path == "" {
		return map[string]string{}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return map[string]string{}
	}
	return sandbox.ParseEnv(string(b))
}

// groupPluginsLeft are the plugins p's group turned on for its projects
// that don't come into pd: not chosen for it.
func (m *Manager) groupPluginsLeft(p model.Project, pd model.Paddock) []string {
	if p.OwnerGroup == "" {
		return nil
	}
	set, err := sandbox.ReadPluginSet(m.sb.GroupPluginsPath(p.OwnerGroup))
	if err != nil {
		return nil
	}
	var out []string
	for id, on := range set.EnabledPlugins {
		if on && !slices.Contains(pd.GroupPlugins, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// CopyPaddockEnv copies the user's variables named keys into theirs for
// paddock to: from My environment (from "") or from theirs for paddock
// from. Only those it has, and those the paddock's don't set already
// (which stay as they are). It returns the names copied. The server has
// checked a fresh passkey: they reach inside the paddock.
func (m *Manager) CopyPaddockEnv(a Actor, to, from string, keys []string) ([]string, error) {
	pd, err := m.visiblePaddock(a.ID, to)
	if err != nil {
		return nil, err
	}
	if m.sb == nil {
		return nil, errors.New("isolation is not available")
	}
	var src map[string]string
	if from == "" {
		own, err := m.UserEnv(a.ID)
		if err != nil {
			return nil, err
		}
		src = sandbox.ParseEnv(own)
	} else {
		fp, err := m.visiblePaddock(a.ID, from)
		if err != nil {
			return nil, err
		}
		src = m.paddockEnvVals(a.ID, fp.ID)
	}
	path := m.sb.PaddockEnvPath(a.ID, pd.ID)
	if path == "" {
		return nil, ErrNotFound
	}
	m.paddockEnvMu.Lock()
	defer m.paddockEnvMu.Unlock()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	content := string(b)
	have := sandbox.ParseEnv(content)
	var added []string
	for _, k := range slices.Compact(slices.Sorted(slices.Values(keys))) {
		v, ok := src[k]
		if _, set := have[k]; !ok || set || !envKeyRe.MatchString(k) {
			continue
		}
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		content += k + "=" + v + "\n"
		added = append(added, k)
	}
	if len(added) == 0 {
		return []string{}, nil
	}
	if err := writeEnvFile(path, content); err != nil {
		return nil, err
	}
	detail := map[string]any{"keys": sandbox.EnvKeys(content), "copied": added}
	if from != "" {
		detail["from"], detail["fromName"] = from, m.paddockName(from)
	}
	m.record(a, audit.Entry{Action: audit.PaddockEnv, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name, Detail: detail})
	return added, nil
}

// ---- the owners of a paddock's repositories, as seen ----

// hasOwner: list has owner o (GitHub's names don't tell case apart).
func hasOwner(list []string, o string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, o) })
}

// seenOf is of now only the owners seen has, and the others.
func seenOf(now, seen []string) (in, out []string) {
	for _, o := range now {
		if hasOwner(seen, o) {
			in = append(in, o)
		} else {
			out = append(out, o)
		}
	}
	return in, out
}

// noteSeenOwners notes the owners of the moved project's remotes, of
// those its mover saw in the preview (seen) only, and then its
// paddock's; it returns those its remotes have now that the mover didn't
// see: not noted.
func (m *Manager) noteSeenOwners(pid, by string, seen []string) []string {
	g, ok := m.ghPaddocks()
	if !ok {
		return nil
	}
	p, ok := m.st.Project(pid)
	if !ok || p.Home || p.Elsewhere != nil || p.Paddock == "" {
		return nil
	}
	owners, left := seenOf(projectOwnersNow(g, p), seen)
	m.noteTheseOwners(p, by, owners)
	return left
}

// PaddockOwnersView is what noting the owners of a paddock's
// repositories again would do: Noted are those it has, Now those its
// projects' remotes say now; Added and Removed what would change.
type PaddockOwnersView struct {
	Noted   []string `json:"noted"`
	Now     []string `json:"now"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// PaddockOwners says, to the paddock's owner, what noting the owners of
// its repositories again would note (NotePaddockOwners takes what this
// showed).
func (m *Manager) PaddockOwners(a Actor, id string) (PaddockOwnersView, error) {
	pd, err := m.ownersPaddock(a, id)
	if err != nil {
		return PaddockOwnersView{}, err
	}
	v := PaddockOwnersView{Noted: nonNil(pd.GitHubOwners), Now: []string{}, Added: []string{}, Removed: []string{}}
	g, ok := m.ghPaddocks()
	if !ok {
		return v, nil
	}
	for _, p := range m.st.Projects() {
		if p.Home || p.Elsewhere != nil || p.Paddock != pd.ID {
			continue
		}
		for _, o := range projectOwnersNow(g, p) {
			if !hasOwner(v.Now, o) {
				v.Now = append(v.Now, o)
			}
		}
	}
	sortOwners(v.Now)
	for _, o := range v.Now {
		if !hasOwner(v.Noted, o) {
			v.Added = append(v.Added, o)
		}
	}
	for _, o := range v.Noted {
		if !hasOwner(v.Now, o) {
			v.Removed = append(v.Removed, o)
		}
	}
	return v, nil
}

func (m *Manager) ownersPaddock(a Actor, id string) (model.Paddock, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return pd, err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return pd, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	return pd, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return slices.Clone(s)
}
