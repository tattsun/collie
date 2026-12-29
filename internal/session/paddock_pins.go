package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Pinned plugins in a paddock (sandbox/pins.go): the group's plugins its
// owner chooses, and the plugins of their own a member turns on there,
// are pinned to what they are when chosen; only those pins come in. A
// check, every few hours and whenever someone asks, finds updates, which
// come in only once taken in (by the paddock's owner for the group's, by
// the member for their own), with a recent passkey check, and what
// marketplaces no longer list, which is dropped (said on the paddock's
// page, and in the audit log).

// pinCheckEvery: how often the pins of every paddock are checked.
var pinCheckEvery = 6 * time.Hour

// pinCheckGap: a check someone asks for waits this long after another.
const pinCheckGap = time.Minute

// pinCheckFor: how long a check of a paddock may take (the group's run,
// then members' own, a few at a time).
const pinCheckFor = 30 * time.Minute

var (
	errPinMeanwhile = errors.New("what is chosen changed while the plugins were being pinned: try again")
	errPinChecking  = errors.New("the plugins were checked a moment ago: try again in a minute")
)

// pinCtx is the time pinning may take.
func pinCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 11*time.Minute)
}

// prePinGroup pins what a change of the paddock's group plugins adds,
// before PatchPaddock takes the lock (pinning takes a while): nothing for
// a change that adds none, ErrFreshWiden for one without the passkey check
// adding takes.
func (m *Manager) prePinGroup(a Actor, id string, req PaddockReq) (map[string]sandbox.PinnedPlugin, error) {
	if req.GroupPlugins == nil || m.sb == nil {
		return nil, nil
	}
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return nil, err
	}
	if !m.PaddockManageable(a.ID, pd) {
		return nil, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	if req.overwrites(pd) {
		return nil, ErrPaddockChanged
	}
	list, err := m.groupPluginsFor(pd, *req.GroupPlugins)
	if err != nil {
		return nil, err
	}
	var need []string
	for _, id := range list {
		if !slices.Contains(pd.GroupPlugins, id) {
			need = append(need, id)
		}
	}
	if len(need) == 0 {
		return nil, nil
	}
	if !req.Fresh {
		return nil, ErrFreshWiden
	}
	ctx, cancel := pinCtx()
	defer cancel()
	return m.sb.PinGroupPlugins(ctx, pd.OwnerGroup, need)
}

// prePinOwn pins the plugins of their own a member turns on in the
// paddock (or on again, as they are now), before SetPaddockBring takes
// the lock.
func (m *Manager) prePinOwn(a Actor, id string, req PaddockBringReq) (map[string]sandbox.PinnedPlugin, error) {
	if req.Plugins == nil || len(*req.Plugins) == 0 || m.sb == nil {
		return nil, nil
	}
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return nil, err
	}
	if req.Was != nil {
		if v, err := m.bringView(a.ID, pd); err == nil && req.overwrites(v) {
			return nil, ErrPaddockChanged
		}
	}
	was, _ := m.sb.PaddockBring(a.ID, pd.ID)
	hash := map[string]string{}
	for _, it := range m.sb.OwnItems(a.ID) {
		if it.Kind == "plugin" {
			hash[it.Name] = it.Hash
		}
	}
	var need []string
	for _, n := range *req.Plugins {
		h, ok := hash[n]
		if !ok {
			return nil, fmt.Errorf("your profile has no plugin %q turned on", n)
		}
		if !pd.AllowOwn || was.Plugins[n] != h {
			need = append(need, n)
		}
	}
	if len(need) == 0 {
		return nil, nil
	}
	if !pd.AllowOwn {
		return nil, fmt.Errorf("%w: %v", ErrForbidden, errBringOwn)
	}
	if !req.Fresh {
		return nil, ErrFreshWiden
	}
	ctx, cancel := pinCtx()
	defer cancel()
	return m.sb.PinOwnPlugins(ctx, a.ID, need)
}

// ---- what the page shows ----

// PinView is a pinned plugin as the page shows it: the version and
// commit it came in at; Update, other content its marketplace lists now,
// to take in; Problem, why the last check couldn't tell; not Pinned, one
// chosen without a pin (chosen before pins were, or a pin that couldn't
// be read), which stays out until one is taken in. Where its files come
// from (Source), and why a check failed, only those who take its
// updates in see.
type PinView struct {
	ID      string    `json:"id"`
	Pinned  bool      `json:"pinned"`
	Version string    `json:"version,omitempty"`
	Commit  string    `json:"commit,omitempty"`
	Source  string    `json:"source,omitempty"`
	At      int64     `json:"at,omitempty"`
	Update  *PinNewer `json:"update,omitempty"`
	Problem string    `json:"problem,omitempty"`
	Out     string    `json:"out,omitempty"` // why it doesn't come in now
}

// PinNewer is the content an update brings: Hash, to take in just that;
// Moved, its files come from another repository or folder than now.
type PinNewer struct {
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit"`
	Hash    string `json:"hash,omitempty"`
	Source  string `json:"source,omitempty"`
	Moved   bool   `json:"moved,omitempty"`
}

// pinSource: where a pin's files come from, as the page says it.
func pinSource(p sandbox.PinnedPlugin) string {
	u, dir := p.Source()
	u = strings.TrimSuffix(strings.TrimPrefix(u, "https://"), ".git")
	if dir != "" {
		u += " · " + dir
	}
	if len(u) > 200 { // (printable ASCII: pluginpin.Check)
		u = u[:200] + "…"
	}
	return u
}

// PinsView is what the paddock's page shows of pinned plugins: the
// group's its owner chose (for everyone who sees the paddock; only its
// owner takes their updates in), and the user's own; Dropped, what was
// dropped, newest first; Checked, when they were last checked.
type PinsView struct {
	Group        []PinView            `json:"group"`
	GroupDropped []sandbox.DroppedPin `json:"groupDropped"`
	GroupChecked int64                `json:"groupChecked,omitempty"`
	Own          []PinView            `json:"own"`
	OwnDropped   []sandbox.DroppedPin `json:"ownDropped"`
	OwnChecked   int64                `json:"ownChecked,omitempty"`
	// CanTake: the user may take the group's updates in.
	CanTake bool `json:"canTake"`
}

// pinViews: can, the user takes their updates in (sees where they come
// from, and why a check failed).
func pinViews(ids []string, v sandbox.Pins, can bool, out func(id string) string) []PinView {
	list := []PinView{}
	for _, id := range ids {
		x := PinView{ID: id}
		p, pinned := v.Pins[id]
		if pinned {
			x.Pinned, x.Version, x.Commit, x.At = true, p.Version, p.Commit, p.At
		}
		if u, ok := v.Updates[id]; ok {
			x.Update = &PinNewer{Version: u.Version, Commit: u.Commit}
			if can {
				x.Update.Hash, x.Update.Source = u.Hash, pinSource(u)
				x.Update.Moved = pinned && pinSource(p) != x.Update.Source
			}
		}
		if can {
			x.Problem = v.Problems[id]
			if pinned {
				x.Source = pinSource(p)
			}
		}
		if out != nil {
			x.Out = out(id)
		}
		list = append(list, x)
	}
	return list
}

// PaddockPins is what the paddock's page shows of its pinned plugins.
func (m *Manager) PaddockPins(a Actor, id string) (PinsView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PinsView{}, err
	}
	if m.sb == nil {
		return PinsView{}, errNoSandbox
	}
	return m.pinsView(a.ID, pd), nil
}

func (m *Manager) pinsView(uid string, pd model.Paddock) PinsView {
	v := PinsView{CanTake: m.PaddockManageable(uid, pd), GroupDropped: []sandbox.DroppedPin{}, OwnDropped: []sandbox.DroppedPin{}}
	if pd.OwnerGroup != "" {
		g := m.sb.GroupPins(pd.ID)
		v.Group = pinViews(pd.GroupPlugins, g, v.CanTake, nil)
		v.GroupDropped = append(v.GroupDropped, g.Dropped...)
		v.GroupChecked = g.Checked
	} else {
		v.Group = []PinView{}
	}
	b, _ := m.sb.PaddockBring(uid, pd.ID)
	o := m.sb.OwnPins(uid, pd.ID)
	hash := map[string]string{}
	for _, it := range m.sb.OwnItems(uid) {
		if it.Kind == "plugin" {
			hash[it.Name] = it.Hash
		}
	}
	ids := []string{}
	if pd.AllowOwn {
		ids = slices.Sorted(maps.Keys(b.Plugins))
	}
	v.Own = pinViews(ids, o, true, func(id string) string {
		if b.Plugins[id] != hash[id] {
			return "changed" // in their profile since: BringItem.Changed says it
		}
		if p, ok := o.Pins[id]; ok && p.Def != hash[id] {
			return "changed"
		}
		return ""
	})
	v.OwnDropped = append(v.OwnDropped, o.Dropped...)
	v.OwnChecked = o.Checked
	return v
}

// ---- checking ----

type pinChecks struct {
	mu   sync.Mutex
	at   map[string]time.Time // last check someone asked for, by paddock
	busy map[string]bool
}

// CheckPaddockPins checks the paddock's pins now (see sandbox.CheckPins),
// at most once a minute.
func (m *Manager) CheckPaddockPins(a Actor, id string) (PinsView, error) {
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PinsView{}, err
	}
	if m.sb == nil {
		return PinsView{}, errNoSandbox
	}
	m.pinCk.mu.Lock()
	if m.pinCk.at == nil {
		m.pinCk.at, m.pinCk.busy = map[string]time.Time{}, map[string]bool{}
	}
	if m.pinCk.busy[pd.ID] || time.Since(m.pinCk.at[pd.ID]) < pinCheckGap {
		m.pinCk.mu.Unlock()
		return PinsView{}, errPinChecking
	}
	m.pinCk.busy[pd.ID] = true
	m.pinCk.mu.Unlock()
	defer func() {
		m.pinCk.mu.Lock()
		m.pinCk.at[pd.ID], m.pinCk.busy[pd.ID] = time.Now(), false
		m.pinCk.mu.Unlock()
	}()
	m.checkPins(pd, []string{a.ID})
	pd, err = m.visiblePaddock(a.ID, id)
	if err != nil {
		return PinsView{}, err
	}
	return m.pinsView(a.ID, pd), nil
}

// checkPins checks the paddock's pins (of members' own, users'; nil for
// all) and drops what is no longer listed.
func (m *Manager) checkPins(pd model.Paddock, users []string) {
	ctx, cancel := context.WithTimeout(context.Background(), pinCheckFor)
	defer cancel()
	alive := func() bool { _, ok := m.st.Paddock(pd.ID); return ok }
	c := m.sb.CheckPins(ctx, pd.ID, pd.OwnerGroup, pd.GroupPlugins, users, alive)
	m.pinsDropped(pd.ID, c)
}

// pinsDropped takes what a check dropped off what is chosen: off the
// group's plugins its owner chose, and off what each member turned on,
// so that it stays out (until chosen again: pinned anew, as it is then).
// Each is in the audit log, as Collie's doing.
func (m *Manager) pinsDropped(paddock string, c sandbox.PinCheck) {
	if len(c.Group) == 0 && len(c.Own) == 0 {
		return
	}
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	pd, ok := m.st.Paddock(paddock)
	if !ok {
		return
	}
	if len(c.Group) > 0 {
		var ids []string
		for _, d := range c.Group {
			ids = append(ids, d.ID)
		}
		np, ok := m.st.UpdatePaddock(pd.ID, func(x *model.Paddock) {
			x.GroupPlugins = slices.DeleteFunc(slices.Clone(x.GroupPlugins), func(id string) bool { return slices.Contains(ids, id) })
			x.UpdatedAt = model.NowMs()
		})
		if ok {
			if err := m.sb.SetGroupPins(np.ID, np.GroupPlugins, nil); err != nil {
				log.Printf("paddock %s: plugins dropped: %v", np.ID, err)
			}
			m.pushPaddock(np)
			m.record(Actor{}, m.paddockEntry(np, audit.Entry{Action: audit.PaddockPlugins, Detail: droppedDetail("group", c.Group)}))
		}
	}
	for _, uid := range slices.Sorted(maps.Keys(c.Own)) {
		ds := c.Own[uid]
		b, err := m.sb.PaddockBring(uid, pd.ID)
		if err != nil {
			continue
		}
		for _, d := range ds {
			delete(b.Plugins, d.ID)
		}
		if err := m.sb.SetPaddockBring(uid, pd.ID, b); err != nil {
			log.Printf("paddock %s, user %s: plugins dropped: %v", pd.ID, uid, err)
			continue
		}
		_ = m.sb.SetOwnPins(uid, pd.ID, slices.Collect(maps.Keys(b.Plugins)), nil)
		m.record(Actor{}, audit.Entry{Action: audit.PaddockPlugins, Scope: audit.ScopePersonal, User: uid, Target: "paddock:" + pd.ID, TargetName: pd.Name,
			Detail: droppedDetail("own", ds)})
	}
}

// droppedDetail: the audit log's detail of what was dropped (ids, and
// the commits they were pinned at).
func droppedDetail(scope string, ds []sandbox.DroppedPin) map[string]any {
	ids, commits := []string{}, []string{}
	for _, d := range ds {
		ids, commits = append(ids, d.ID), append(commits, shortCommit(d.Commit))
	}
	return map[string]any{"scope": scope, "dropped": ids, "commits": commits}
}

func shortCommit(c string) string { return c[:min(12, len(c))] }

// watchPins checks every paddock's pins every few hours.
func (m *Manager) watchPins() {
	stop := m.bg.stopped()
	wait := 5 * time.Minute
	for {
		select {
		case <-time.After(wait):
		case <-stop:
			return
		}
		wait = pinCheckEvery
		if !m.sb.Available() {
			continue
		}
		for _, pd := range m.st.Paddocks() {
			select {
			case <-stop:
				return
			default:
			}
			// (Also while someone's check of it runs, which is of the
			// group's and their own only: the runs of one group or member
			// take turns, sandbox.PinFor.)
			m.checkPins(pd, nil)
		}
	}
}

// ---- taking updates in ----

// PaddockPinsReq takes in the updates the last check found: of the
// group's plugins (Group, which its owner takes in) and of the user's
// own (Own), each by its id with the hash of the update the page showed
// (PinNewer.Hash: another takes nothing in); Forget clears what the page
// says was dropped ("group", "own").
type PaddockPinsReq struct {
	Group  map[string]string `json:"group"`
	Own    map[string]string `json:"own"`
	Forget string            `json:"forget"`
	// Fresh: the request's session made a recent passkey check, which
	// taking an update in needs (ErrFreshWiden).
	Fresh bool `json:"-"`
}

// TakePaddockPins takes the updates in: each comes in at once (the
// containers it comes into stop, with their agents), and is in the
// audit log.
func (m *Manager) TakePaddockPins(a Actor, id string, req PaddockPinsReq) (PinsView, error) {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return PinsView{}, err
	}
	if m.sb == nil {
		return PinsView{}, errNoSandbox
	}
	manager := m.PaddockManageable(a.ID, pd)
	if (len(req.Group) > 0 || req.Forget == "group") && !manager {
		return PinsView{}, fmt.Errorf("%w: %v", ErrForbidden, errPaddockMakers)
	}
	switch req.Forget {
	case "group":
		err = m.sb.ForgetGroupDropped(pd.ID)
	case "own":
		err = m.sb.ForgetOwnDropped(a.ID, pd.ID)
	}
	if err != nil {
		return PinsView{}, err
	}
	group := maps.Clone(req.Group)
	maps.DeleteFunc(group, func(id, _ string) bool { return !slices.Contains(pd.GroupPlugins, id) })
	b, _ := m.sb.PaddockBring(a.ID, pd.ID)
	own := maps.Clone(req.Own)
	maps.DeleteFunc(own, func(id, _ string) bool { _, on := b.Plugins[id]; return !on || !pd.AllowOwn })
	if len(group)+len(own) == 0 {
		return m.pinsView(a.ID, pd), nil
	}
	if !req.Fresh {
		return PinsView{}, ErrFreshWiden
	}
	if len(group) > 0 {
		taken, err := m.sb.TakeGroupPinUpdates(pd.ID, group)
		if err != nil {
			return PinsView{}, err
		}
		if len(taken) > 0 {
			m.stopInPaddock(pd.ID, false, nil, a.ID)
			m.record(a, m.paddockEntry(pd, audit.Entry{Action: audit.PaddockPlugins, Detail: takenDetail("group", taken)}))
		}
	}
	if len(own) > 0 {
		taken, err := m.sb.TakeOwnPinUpdates(a.ID, pd.ID, own)
		if err != nil {
			return PinsView{}, err
		}
		if len(taken) > 0 {
			m.stopInPaddock(pd.ID, true, []string{a.ID}, a.ID)
			m.record(a, audit.Entry{Action: audit.PaddockPlugins, Scope: audit.ScopePersonal, User: a.ID, Target: "paddock:" + pd.ID, TargetName: pd.Name,
				Detail: takenDetail("own", taken)})
		}
	}
	return m.pinsView(a.ID, pd), nil
}

// takenDetail: the audit log's detail of updates taken in (ids, and the
// commits each went from and to).
func takenDetail(scope string, taken map[string][2]sandbox.PinnedPlugin) map[string]any {
	ids, commits := []string{}, []string{}
	for _, id := range slices.Sorted(maps.Keys(taken)) {
		t := taken[id]
		ids = append(ids, id)
		commits = append(commits, cmp.Or(shortCommit(t[0].Commit), "-")+" → "+shortCommit(t[1].Commit))
	}
	return map[string]any{"scope": scope, "updated": ids, "commits": commits}
}
