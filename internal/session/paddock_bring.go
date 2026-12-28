package session

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// What comes into a paddock besides what is the paddock's own
// (sandbox/bring.go): each member's MCP servers and plugins and their
// claude.ai connectors (with Codex's apps), each only while its owner
// allows members to bring them (model.Paddock.AllowOwn,
// AllowConnectors) and only once that member turned it on there; and of
// its group's plugins, those its owner chose for its projects
// (GroupPlugins). Everything is off to begin with. What lets more in
// takes a recent passkey check (Fresh), and every change stops the
// containers in the paddock that what it changes is in, with their
// agents: their next start brings in what comes in then.

// maxGroupPlugins is how many of its group's plugins a paddock takes.
const maxGroupPlugins = 200

var (
	errBringOwn        = errors.New("the paddock's owner doesn't let members bring their own MCP servers and plugins into it")
	errBringConnectors = errors.New("the paddock's owner doesn't let members use claude.ai's connectors in it")
	errGroupPlugins    = errors.New("only a group's paddock takes plugins of a group: its own group's")
)

// BringItem is one of the user's own MCP servers or plugins, and whether
// it comes into the paddock: On, they turned it on there; Changed, they
// did, but it changed in their profile since, and stays out until they
// turn it on again.
type BringItem struct {
	sandbox.OwnItem
	On      bool `json:"on"`
	Changed bool `json:"changed,omitempty"`
}

// PaddockBringView is what the user may bring into a paddock and what
// they do: AllowOwn and AllowConnectors are its owner's.
type PaddockBringView struct {
	AllowOwn        bool        `json:"allowOwn"`
	AllowConnectors bool        `json:"allowConnectors"`
	Items           []BringItem `json:"items"`
	Connectors      bool        `json:"connectors"`
}

// PaddockBringReq is what the user turns on in a paddock: their MCP
// servers by name (all the others are off), their plugins by
// name@marketplace (likewise), and connectors. What is nil stays as it is.
type PaddockBringReq struct {
	MCP        *[]string `json:"mcp"`
	Plugins    *[]string `json:"plugins"`
	Connectors *bool     `json:"connectors"`
	// Was is what of these was on where the user began to change it:
	// anything else on now was turned on or off meanwhile, on another
	// device (ErrPaddockChanged).
	Was *PaddockBringWas `json:"was"`
	// Fresh: the request's session made a recent passkey check, which
	// turning something on needs (ErrFreshWiden).
	Fresh bool `json:"-"`
}

// PaddockBringWas is some of what a page had on (see PaddockBringReq.Was).
type PaddockBringWas struct {
	MCP        *[]string `json:"mcp"`
	Plugins    *[]string `json:"plugins"`
	Connectors *bool     `json:"connectors"`
}

// overwrites reports whether the request would undo what the user turned
// on or off in the paddock on another device: v is what is on there now.
func (req PaddockBringReq) overwrites(v PaddockBringView) bool {
	w := req.Was
	if w == nil {
		return false
	}
	on := func(kind string) []string {
		out := []string{}
		for _, it := range v.Items {
			if it.Kind == kind && it.On {
				out = append(out, it.Name)
			}
		}
		return out
	}
	return meanwhileList(w.MCP, req.MCP, on("mcp")) || meanwhileList(w.Plugins, req.Plugins, on("plugin")) || meanwhile(w.Connectors, req.Connectors, v.Connectors)
}

// PaddockBring is what the user brings into a paddock they see.
func (m *Manager) PaddockBring(a Actor, id string) (PaddockBringView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockBringView{}, err
	}
	if m.sb == nil {
		return PaddockBringView{}, errNoSandbox
	}
	return m.bringView(a.ID, pd)
}

func (m *Manager) bringView(uid string, pd model.Paddock) (PaddockBringView, error) {
	b, err := m.sb.PaddockBring(uid, pd.ID)
	if err != nil {
		return PaddockBringView{}, err
	}
	v := PaddockBringView{AllowOwn: pd.AllowOwn, AllowConnectors: pd.AllowConnectors, Items: []BringItem{}, Connectors: b.Connectors && pd.AllowConnectors}
	for _, it := range m.sb.OwnItems(uid) {
		h, on := b.MCP[it.Name]
		if it.Kind == "plugin" {
			h, on = b.Plugins[it.Name]
		}
		x := BringItem{OwnItem: it}
		if on && pd.AllowOwn {
			x.On, x.Changed = h == it.Hash, h != it.Hash
		}
		v.Items = append(v.Items, x)
	}
	return v, nil
}

// SetPaddockBring sets what the user brings into a paddock they see: of
// the MCP servers, of the plugins or for the connectors, whichever the
// request has, what it names is on and the rest off. It takes only what is
// theirs now (as it is now: what changes since stays out), and only what
// the paddock's owner allows; turning on what wasn't takes req.Fresh. The
// containers of theirs that run in the paddock stop, with their agents,
// when what comes in changed. With ErrPaddockChanged it answers with what
// is on now.
func (m *Manager) SetPaddockBring(a Actor, id string, req PaddockBringReq) (PaddockBringView, error) {
	pins, err := m.prePinOwn(a, id, req)
	if errors.Is(err, ErrPaddockChanged) {
		now, _ := m.PaddockBring(a, id)
		return now, err
	}
	if err != nil {
		return PaddockBringView{}, err
	}
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PaddockBringView{}, err
	}
	if m.sb == nil {
		return PaddockBringView{}, errNoSandbox
	}
	was, err := m.sb.PaddockBring(a.ID, pd.ID)
	if err != nil {
		was = sandbox.Bring{}
	}
	if req.Was != nil {
		if v, err := m.bringView(a.ID, pd); err == nil && req.overwrites(v) {
			return v, ErrPaddockChanged
		}
	}
	own := map[string]sandbox.OwnItem{}
	for _, it := range m.sb.OwnItems(a.ID) {
		own[it.Kind+"\x00"+it.Name] = it
	}
	// What was on is what came in: of what the owner allows.
	if !pd.AllowOwn {
		was.MCP, was.Plugins = nil, nil
	}
	if !pd.AllowConnectors {
		was.Connectors = false
	}
	next := sandbox.Bring{Connectors: was.Connectors}
	if req.Connectors != nil {
		next.Connectors = *req.Connectors
	}
	take := func(kind string, names *[]string, was map[string]string) (map[string]string, error) {
		if names == nil {
			return was, nil // (as they were turned on)
		}
		var out map[string]string
		for _, n := range *names {
			it, ok := own[kind+"\x00"+n]
			if !ok {
				if kind == "mcp" {
					return nil, fmt.Errorf("your profile has no MCP server %q", n)
				}
				return nil, fmt.Errorf("your profile has no plugin %q turned on", n)
			}
			if out == nil {
				out = map[string]string{}
			}
			out[n] = it.Hash
		}
		return out, nil
	}
	if next.MCP, err = take("mcp", req.MCP, was.MCP); err != nil {
		return PaddockBringView{}, err
	}
	if next.Plugins, err = take("plugin", req.Plugins, was.Plugins); err != nil {
		return PaddockBringView{}, err
	}
	if (len(next.MCP) > 0 || len(next.Plugins) > 0) && !pd.AllowOwn {
		return PaddockBringView{}, fmt.Errorf("%w: %v", ErrForbidden, errBringOwn)
	}
	if next.Connectors && !pd.AllowConnectors {
		return PaddockBringView{}, fmt.Errorf("%w: %v", ErrForbidden, errBringConnectors)
	}
	added := addedTo(was.MCP, next.MCP)
	addedPlugins := addedTo(was.Plugins, next.Plugins)
	if (len(added) > 0 || len(addedPlugins) > 0 || (next.Connectors && !was.Connectors)) && !req.Fresh {
		return PaddockBringView{}, ErrFreshWiden
	}
	// Each plugin turned on comes in as it was pinned for it now.
	for _, n := range addedPlugins {
		if p, ok := pins[n]; !ok || p.Def != next.Plugins[n] {
			return PaddockBringView{}, errPinMeanwhile
		}
	}
	stored, _ := m.sb.PaddockBring(a.ID, pd.ID)
	if next.Same(stored) {
		return m.bringView(a.ID, pd)
	}
	add := map[string]sandbox.PinnedPlugin{}
	for _, n := range addedPlugins {
		add[n] = pins[n]
	}
	keep := slices.Collect(maps.Keys(next.Plugins))
	if err := m.sb.SetOwnPins(a.ID, pd.ID, append(keep, slices.Collect(maps.Keys(stored.Plugins))...), add); err != nil {
		return PaddockBringView{}, err
	}
	if err := m.sb.SetPaddockBring(a.ID, pd.ID, next); err != nil {
		return PaddockBringView{}, err
	}
	if err := m.sb.SetOwnPins(a.ID, pd.ID, keep, nil); err != nil {
		log.Printf("paddock %s, user %s: pins: %v", pd.ID, a.ID, err)
	}
	if err := m.sb.RebuildPaddockProfile(a.ID, pd.ID); err != nil {
		log.Printf("paddock %s, user %s: write the profile anew: %v", pd.ID, a.ID, err)
	}
	m.refreshCodex(pd.ID, []string{a.ID})
	if !next.Same(was) {
		m.stopInPaddock(pd.ID, true, []string{a.ID}, a.ID)
	}
	d := map[string]any{"mcp": slices.Sorted(maps.Keys(next.MCP)), "plugins": slices.Sorted(maps.Keys(next.Plugins)), "connectors": next.Connectors}
	if x := addedTo(next.MCP, was.MCP); len(x) > 0 {
		d["mcpOff"] = x
	}
	if x := addedTo(next.Plugins, was.Plugins); len(x) > 0 {
		d["pluginsOff"] = x
	}
	m.record(a, audit.Entry{Action: audit.PaddockBring, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name, Detail: d})
	return m.bringView(a.ID, pd)
}

// addedTo lists what of next isn't in was as it is there (sorted).
func addedTo(was, next map[string]string) []string {
	var out []string
	for k, h := range next {
		if was[k] != h {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// groupPluginsFor checks a choice of its group's plugins for the paddock:
// each one turned on in the group's plugins now, or chosen already.
func (m *Manager) groupPluginsFor(pd model.Paddock, list []string) ([]string, error) {
	out := []string{}
	for _, id := range list {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	if pd.OwnerGroup == "" {
		return nil, errGroupPlugins
	}
	if len(out) > maxGroupPlugins {
		return nil, fmt.Errorf("a paddock takes at most %d of its group's plugins", maxGroupPlugins)
	}
	if m.sb == nil {
		return nil, errNoSandbox
	}
	set, err := sandbox.ReadPluginSet(m.sb.GroupPluginsPath(pd.OwnerGroup))
	if err != nil {
		return nil, err
	}
	for _, id := range out {
		if !set.EnabledPlugins[id] && !slices.Contains(pd.GroupPlugins, id) {
			return nil, fmt.Errorf("the group has no plugin %q turned on", id)
		}
	}
	slices.Sort(out)
	return out, nil
}

// bringChanged applies a change of what the paddock's owner lets in
// (PatchPaddock): what members turned on of what is no longer allowed is
// off (and stays off when it is allowed again: each turns theirs on
// again), and the containers in the paddock that what changed is in stop.
func (m *Manager) bringChanged(was, now model.Paddock, by string) int {
	if m.sb == nil {
		return 0
	}
	ownOff := was.AllowOwn && !now.AllowOwn
	connOff := was.AllowConnectors && !now.AllowConnectors
	var users []string
	if ownOff || connOff {
		users = m.sb.DropPaddockBring(now.ID, ownOff, connOff)
		m.refreshCodex(now.ID, users)
		if len(users) > 0 {
			m.stopInPaddock(now.ID, true, users, by)
		}
	}
	if !slices.Equal(was.GroupPlugins, now.GroupPlugins) {
		// Pins of those no longer chosen go: chosen again, each is pinned
		// anew.
		if err := m.sb.SetGroupPins(now.ID, now.GroupPlugins, nil); err != nil {
			log.Printf("paddock %s: the group's pins: %v", now.ID, err)
		}
		m.stopInPaddock(now.ID, false, nil, by)
	}
	return len(users)
}

// refreshCodex copies the users' Codex config for the paddock anew into
// their container homes there, at once: a container that a stop missed
// (it was being made) reads no server that no longer comes in.
func (m *Manager) refreshCodex(paddock string, users []string) {
	for _, p := range m.st.Projects() {
		if m.PaddockOf(p) != paddock {
			continue
		}
		for _, uid := range users {
			if _, err := os.Stat(m.sb.HomeDir(p.ID, uid)); err != nil {
				continue
			}
			if err := m.sb.PrepareCodex(p.ID, uid); err != nil {
				log.Printf("paddock %s: copy the Codex config of %s anew for %s: %v", paddock, uid, p.ID, err)
			}
		}
	}
}

// stopInPaddock stops the containers that run in the paddock, with their
// agents: its projects', and its Homes' with homes; of users (nil: of
// everyone). When Podman can't say which run, it is every one of those
// that may.
func (m *Manager) stopInPaddock(paddock string, homes bool, users []string, by string) {
	if m.sb == nil || !m.sb.Available() {
		return
	}
	in := func(p model.Project) bool { return m.PaddockOf(p) == paddock && (homes || !p.Home) }
	list, err := m.sb.RunningList()
	if err != nil {
		log.Printf("paddock %s: what comes in changed, and Podman can't list what runs (%v): stopping each container there", paddock, err)
		for _, p := range m.st.Projects() {
			if !in(p) {
				continue
			}
			if users == nil {
				_ = m.stopProject(p.ID, "", false, whyBring, by)
				continue
			}
			for _, uid := range users {
				_ = m.stopProject(p.ID, uid, false, whyBring, by)
			}
		}
		return
	}
	for _, c := range list {
		if c.UserID == "" || (users != nil && !slices.Contains(users, c.UserID)) {
			continue
		}
		if p, ok := m.st.Project(c.ProjectID); ok && in(p) {
			if err := m.stopProject(p.ID, c.UserID, false, whyBring, by); err != nil {
				log.Printf("paddock %s: stop %s of %s: %v", paddock, p.ID, c.UserID, err)
			}
		}
	}
}

// bringDetail adds to an audit entry's detail what the paddock lets
// members bring in, as changed says (nil: what it allows at all).
func bringDetail(d map[string]any, pd model.Paddock, changed []string) {
	has := func(f string, on bool) bool { return slices.Contains(changed, f) || (changed == nil && on) }
	if has("allowOwn", pd.AllowOwn) {
		d["allowOwn"] = pd.AllowOwn
	}
	if has("allowConnectors", pd.AllowConnectors) {
		d["allowConnectors"] = pd.AllowConnectors
	}
	if has("groupPlugins", len(pd.GroupPlugins) > 0) {
		d["groupPlugins"] = noNil(pd.GroupPlugins)
	}
}
