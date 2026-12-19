package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/pluginpin"
)

// Pinned plugins. In a paddock, the group's plugins its owner chose for it
// and each member's own come in as they were when chosen: each is pinned
// then (package pluginpin) to the entry its marketplace listed, with its
// files at a commit. Their containers install them from a marketplace
// Collie writes in each home (paddock-<marketplace>, which no level may
// declare), whose entries name those commits, so neither an update
// upstream nor a change to the group's or the member's plugins reaches
// the paddock by itself. A check (CheckPins) finds what changed: an
// update, which comes in only once its owner (the paddock's for the
// group's, the member for their own) takes it in, and what its
// marketplace no longer lists, which is dropped.

// PinnedPlugin is a plugin as it was pinned for a paddock.
type PinnedPlugin struct {
	pluginpin.Pin
	// Def: for a member's own, the hash of its definition it was pinned
	// for (pluginHash); once that changes, it stays out.
	Def string `json:"def,omitempty"`
	At  int64  `json:"at"`
}

// Pins are a paddock's pinned plugins (its group's, or a member's own
// there), by name@marketplace, with what the last check found: Updates,
// other content its marketplace lists now; Dropped, pinned ones it no
// longer lists; Problems, why it couldn't tell for one.
type Pins struct {
	Pins     map[string]PinnedPlugin `json:"pins,omitempty"`
	Updates  map[string]PinnedPlugin `json:"updates,omitempty"`
	Dropped  []DroppedPin            `json:"dropped,omitempty"`
	Problems map[string]string       `json:"problems,omitempty"`
	Checked  int64                   `json:"checked,omitempty"`
}

// DroppedPin is a pinned plugin that was dropped: its marketplace no
// longer lists it.
type DroppedPin struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit"`
	At      int64  `json:"at"`
}

// maxDropped: how many dropped ones a page keeps saying.
const maxDropped = 20

// pinPrefix starts the names of the marketplaces Collie writes for pinned
// plugins (validMarketplace keeps levels off them).
const pinPrefix = "paddock-"

// pinMarketName is the marketplace a pinned plugin of mkt installs from
// ("" when the name would be too long for a plugin's).
func pinMarketName(mkt string) string {
	if len(pinPrefix)+len(mkt) > 100 {
		return ""
	}
	return pinPrefix + mkt
}

// pinsDir is where those marketplaces are, in a container home.
const pinsDir = ".claude/collie-pins"

func (m *Manager) groupPinsPath(paddock string) string {
	if !paddockIDRe.MatchString(paddock) {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, "paddocks", paddock, "group-plugins.json")
}

func (m *Manager) ownPinsPath(userID, paddock string) string {
	d := m.paddockDir(userID, paddock)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "plugin-pins.json")
}

// readPins reads a pins file; pins that aren't ones Check made don't
// count (an unreadable file: none).
func (m *Manager) readPins(file string) Pins {
	var v Pins
	if file == "" {
		return v
	}
	b, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(b, &v) != nil {
		return Pins{}
	}
	for _, set := range []map[string]PinnedPlugin{v.Pins, v.Updates} {
		for id, p := range set {
			if !pluginIDRe.MatchString(id) || p.Name() != PluginName(id) || !p.Valid(false) {
				delete(set, id)
			}
		}
	}
	return v
}

func writePins(file string, v Pins) error {
	if file == "" {
		return errors.New("not a paddock")
	}
	if len(v.Pins)+len(v.Updates)+len(v.Dropped)+len(v.Problems) == 0 && v.Checked == 0 {
		err := os.Remove(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(v)
	tmp := file + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// updatePins changes a pins file under its lock.
func (m *Manager) updatePins(file string, f func(*Pins)) error {
	if file == "" {
		return errors.New("not a paddock")
	}
	l := m.lock("pins:" + file)
	l.Lock()
	defer l.Unlock()
	v := m.readPins(file)
	f(&v)
	return writePins(file, v)
}

// GroupPins are the paddock's pins of its group's plugins.
func (m *Manager) GroupPins(paddock string) Pins { return m.readPins(m.groupPinsPath(paddock)) }

// OwnPins are the user's pins of their own plugins for the paddock.
func (m *Manager) OwnPins(userID, paddock string) Pins {
	return m.readPins(m.ownPinsPath(userID, paddock))
}

// keepPins keeps of v what is about the chosen plugins, adding add's
// pins (and forgetting what a check said of them).
func keepPins(v *Pins, chosen []string, add map[string]PinnedPlugin) {
	for _, set := range []map[string]PinnedPlugin{v.Pins, v.Updates} {
		for id := range set {
			if !slices.Contains(chosen, id) {
				delete(set, id)
			}
		}
	}
	for id := range v.Problems {
		if !slices.Contains(chosen, id) {
			delete(v.Problems, id)
		}
	}
	for id, p := range add {
		if v.Pins == nil {
			v.Pins = map[string]PinnedPlugin{}
		}
		v.Pins[id] = p
		delete(v.Updates, id)
		delete(v.Problems, id)
	}
	if len(chosen) == 0 {
		*v = Pins{Dropped: v.Dropped} // (what the page says, until cleared)
	}
}

// SetGroupPins keeps the paddock's pins of the chosen group plugins,
// adding add's.
func (m *Manager) SetGroupPins(paddock string, chosen []string, add map[string]PinnedPlugin) error {
	return m.updatePins(m.groupPinsPath(paddock), func(v *Pins) { keepPins(v, chosen, add) })
}

// SetOwnPins keeps the user's pins for the paddock of the chosen plugins,
// adding add's.
func (m *Manager) SetOwnPins(userID, paddock string, chosen []string, add map[string]PinnedPlugin) error {
	return m.updatePins(m.ownPinsPath(userID, paddock), func(v *Pins) { keepPins(v, chosen, add) })
}

// ---- pinning ----

// officialMarket: Anthropic's marketplace, which Claude Code takes only
// from there.
const officialMarket = "claude-plugins-official"

// pinMarket is where a plugin's marketplace comes from, of the sets (the
// last that declares it), else as Claude Code knows it.
func pinMarket(id string, sets ...PluginSet) (pluginpin.Market, error) {
	mkt := pluginMarket(id)
	switch mkt {
	case BuiltinMarketplace:
		return pluginpin.Market{Name: mkt, Directory: true}, nil
	case officialMarket:
		return pluginpin.Market{Name: mkt, Git: "https://github.com/anthropics/claude-plugins-official.git"}, nil
	}
	for i := len(sets) - 1; i >= 0; i-- {
		mk, ok := sets[i].ExtraKnownMarketplaces[mkt]
		if !ok {
			continue
		}
		s := mk.Source
		switch s.Source {
		case "github":
			if ghRepoRe.MatchString(s.Repo) {
				return pluginpin.Market{Name: mkt, Git: "https://github.com/" + s.Repo + ".git"}, nil
			}
		case "git", "url":
			if !strings.HasPrefix(s.URL, "https://") {
				return pluginpin.Market{}, fmt.Errorf("marketplace %s: only one at an https URL can be pinned from", mkt)
			}
			u := s.URL
			if i := strings.IndexAny(u, "?#"); i >= 0 {
				u = u[:i]
			}
			if s.Source == "url" && strings.HasSuffix(u, ".json") {
				return pluginpin.Market{Name: mkt, JSON: s.URL}, nil
			}
			return pluginpin.Market{Name: mkt, Git: s.URL}, nil
		}
		return pluginpin.Market{}, fmt.Errorf("marketplace %s can't be pinned from", mkt)
	}
	return pluginpin.Market{}, fmt.Errorf("unknown marketplace %s", mkt)
}

// PinOutcome is what pinning a plugin came to: its Pin, or Missing (its
// marketplace doesn't list it), or Err.
type PinOutcome struct {
	Pin     pluginpin.Pin
	Missing bool
	Err     error
}

// PinAsk is a plugin to pin (name@marketplace) and where its marketplace
// comes from.
type PinAsk struct {
	ID     string
	Market pluginpin.Market
}

// pinTimeout: how long pinning may take (its container's time); a
// check's, pinCheckTimeout.
const (
	pinTimeout      = 10 * time.Minute
	pinCheckTimeout = 5 * time.Minute
)

// PinFor is whose plugins a run pins: Key, the group's ("group:<id>") or
// a member's own ("user:<id>"); Check, it checks pins (else someone is
// choosing, and waits for it); Member, it is a member's own check, whose
// marketplaces are theirs to make slow.
type PinFor struct {
	Key    string
	Check  bool
	Member bool
}

// ResolvePins pins each plugin as its marketplace lists it now, in one
// run: the outcomes are in the order of asks. What the run says is from
// outside (the marketplaces' servers): its errors are cleanText'd.
func (m *Manager) ResolvePins(ctx context.Context, who PinFor, asks []PinAsk) []PinOutcome {
	out := make([]PinOutcome, len(asks))
	if len(asks) == 0 {
		return out
	}
	// Each marketplace once; the same name from elsewhere apart.
	keys := map[pluginpin.Market]string{}
	var req pluginpin.Request
	for _, a := range asks {
		key, ok := keys[a.Market]
		if !ok {
			key = a.Market.Name
			for n := 2; slices.ContainsFunc(req.Markets, func(x pluginpin.Market) bool { return x.Name == key }); n++ {
				key = fmt.Sprintf("%s (%d)", a.Market.Name, n)
			}
			keys[a.Market] = key
			x := a.Market
			x.Name = key
			req.Markets = append(req.Markets, x)
		}
		req.Plugins = append(req.Plugins, pluginpin.Want{Market: key, Name: PluginName(a.ID)})
	}
	res, err := m.runPins(ctx, who, req)
	if err == nil && len(res.Plugins) != len(req.Plugins) {
		err = errors.New("pinning answered for other plugins")
	}
	for i, w := range req.Plugins {
		if err != nil {
			out[i] = PinOutcome{Err: errors.New(cleanText(err.Error()))}
			continue
		}
		r := res.Plugins[i]
		switch {
		case r.Market != w.Market || r.Name != w.Name:
			out[i] = PinOutcome{Err: errors.New("pinning answered for another plugin")}
		case r.Err != "":
			out[i] = PinOutcome{Err: errors.New(cleanText(r.Err))}
		case r.Missing:
			out[i] = PinOutcome{Missing: true}
		default:
			p, err := pluginpin.Check(w, r, false)
			out[i] = PinOutcome{Pin: p, Err: err}
		}
	}
	return out
}

// cleanText is text from outside (a marketplace's server, or git's
// words of it) as a page may show it: one line, without control or
// format characters (those that turn text around, say), at most 300
// characters.
func cleanText(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			continue
		}
		if n == 300 {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// How many pinning containers run at once (each up to 1 GiB): all of
// them, and of those, members' own checks, so that one is left for the
// groups' and for someone choosing. One at a time for each group or
// member, so that one member's slow marketplaces hold at most one.
const (
	pinSlots       = 3
	pinMemberSlots = 2
)

type pinPool struct {
	mu      sync.Mutex
	all     int
	members int
	by      map[string]bool
	wake    chan struct{} // closed when a run ends
}

func (p *pinPool) take(ctx context.Context, who PinFor) (func(), error) {
	for {
		p.mu.Lock()
		if p.by == nil {
			p.by, p.wake = map[string]bool{}, make(chan struct{})
		}
		if !p.by[who.Key] && p.all < pinSlots && (!who.Member || p.members < pinMemberSlots) {
			p.by[who.Key] = true
			p.all++
			if who.Member {
				p.members++
			}
			p.mu.Unlock()
			return func() {
				p.mu.Lock()
				delete(p.by, who.Key)
				p.all--
				if who.Member {
					p.members--
				}
				close(p.wake)
				p.wake = make(chan struct{})
				p.mu.Unlock()
			}, nil
		}
		wake := p.wake
		p.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// runPins runs `collie plugin-pin` in a throwaway container, on the
// network of a project with internet access (tests replace it).
func (m *Manager) runPins(ctx context.Context, who PinFor, req pluginpin.Request) (pluginpin.Response, error) {
	done, err := m.pins.take(ctx, who)
	if err != nil {
		return pluginpin.Response{}, err
	}
	defer done()
	timeout := pinTimeout
	if who.Check {
		timeout = pinCheckTimeout
	}
	if m.pinRun != nil {
		return m.pinRun(ctx, req)
	}
	if !m.available {
		return pluginpin.Response{}, ErrUnavailable
	}
	if !m.Status().Ready {
		return pluginpin.Response{}, errors.New("the agent image is not built yet")
	}
	b, _ := json.Marshal(req)
	run, err := m.RunOnce(ctx, RunSpec{Cmd: []string{CollieBinPath, "plugin-pin"}, CollieBin: true, Network: NetInternet,
		Stdin: bytes.NewReader(b), Name: "collie-pin-", Timeout: timeout, MaxOutput: 32 << 20, Memory: "1g", Pids: 512})
	if err == nil && run.Exit != 0 {
		err = fmt.Errorf("plugin-pin exited with %d: %s", run.Exit, strings.TrimSpace(run.Stderr))
	}
	if err != nil {
		return pluginpin.Response{}, err
	}
	lines := strings.Split(strings.TrimSpace(run.Stdout), "\n")
	var res pluginpin.Response
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &res); err != nil {
		return pluginpin.Response{}, fmt.Errorf("plugin-pin: %v", err)
	}
	return res, nil
}

// SetPinRunner replaces what pins plugins (tests: pluginpin.Resolve on
// this machine).
func (m *Manager) SetPinRunner(f func(context.Context, pluginpin.Request) (pluginpin.Response, error)) {
	m.pinRun = f
}

func (m *Manager) pluginSet(path string) PluginSet {
	s, err := ReadPluginSet(path)
	if err != nil {
		return PluginSet{}
	}
	s, _ = s.clean(false)
	return s
}

// pinAll pins plugins of the sets; each one that can't be is an error.
func (m *Manager) pinAll(ctx context.Context, who PinFor, ids []string, def func(string) string, sets ...PluginSet) (map[string]PinnedPlugin, error) {
	var asks []PinAsk
	var errs []error
	for _, id := range ids {
		mk, err := pinMarket(id, sets...)
		if err == nil && pinMarketName(pluginMarket(id)) == "" {
			err = errors.New("its marketplace's name is too long")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s can't be pinned: %v", id, err))
			continue
		}
		asks = append(asks, PinAsk{ID: id, Market: mk})
	}
	out := map[string]PinnedPlugin{}
	for i, o := range m.ResolvePins(ctx, who, asks) {
		id := asks[i].ID
		switch {
		case o.Missing:
			errs = append(errs, fmt.Errorf("%s: its marketplace doesn't list it", id))
		case o.Err != nil:
			errs = append(errs, fmt.Errorf("%s can't be pinned: %v", id, o.Err))
		default:
			p := PinnedPlugin{Pin: o.Pin, At: model.NowMs()}
			if def != nil {
				p.Def = def(id)
			}
			out[id] = p
		}
	}
	return out, errors.Join(errs...)
}

// PinGroupPlugins pins the group's plugins as their marketplaces list
// them now (the admin's marketplaces count, as for installing).
func (m *Manager) PinGroupPlugins(ctx context.Context, group string, ids []string) (map[string]PinnedPlugin, error) {
	return m.pinAll(ctx, PinFor{Key: "group:" + group}, ids, nil, m.pluginSet(m.GlobalPluginsPath()), m.pluginSet(m.GroupPluginsPath(group)))
}

// PinOwnPlugins pins the user's plugins as their marketplaces list them
// now, each for its definition in their profile now.
func (m *Manager) PinOwnPlugins(ctx context.Context, userID string, ids []string) (map[string]PinnedPlugin, error) {
	own := m.ownPlugins(userID)
	return m.pinAll(ctx, PinFor{Key: "user:" + userID}, ids, func(id string) string { return pluginHash(own, id) }, m.pluginSet(m.GlobalPluginsPath()), own)
}

// ---- checking for updates ----

// PinCheck is what a check of a paddock's pins dropped: of its group's,
// and of each member's own.
type PinCheck struct {
	Group []DroppedPin
	Own   map[string][]DroppedPin
}

type pinTarget struct {
	who  PinFor
	file string
	user string // "" for the group's
	ids  []string
	asks []PinAsk // (of ids, in their order)
	def  func(string) string
	pins map[string]PinnedPlugin // as they were before the check
}

// CheckPins checks the paddock's pins against what their marketplaces
// list now: of the group's plugins its owner chose (chosen; group "" for
// none) those the group has on, and each member's own that they turned on
// there as they are in their profile (users: only theirs; nil for every
// member's). Other content is an update, to take in; a pinned one no
// longer listed is dropped (and returned); a chosen one without a pin
// (chosen before pins were) gets one, as an update to take in. What it
// couldn't tell is a problem: the pin stays.
//
// The group's are checked first, then each member's in a run of their
// own: what one member's marketplaces do (take long, say) neither holds
// up the others' checks nor reaches them. alive says, before a check's
// findings are kept, whether the paddock is still there.
func (m *Manager) CheckPins(ctx context.Context, paddock, group string, chosen, users []string, alive func() bool) PinCheck {
	out := PinCheck{Own: map[string][]DroppedPin{}}
	if !paddockIDRe.MatchString(paddock) {
		return out
	}
	global := m.pluginSet(m.GlobalPluginsPath())
	add := func(t *pinTarget, id string, sets ...PluginSet) {
		mk, err := pinMarket(id, sets...)
		if err != nil || pinMarketName(pluginMarket(id)) == "" {
			return
		}
		t.ids = append(t.ids, id)
		t.asks = append(t.asks, PinAsk{ID: id, Market: mk})
	}
	now := model.NowMs()
	check := func(t *pinTarget) []DroppedPin {
		if len(t.ids) == 0 {
			return nil
		}
		got := m.ResolvePins(ctx, t.who, t.asks)
		if alive != nil && !alive() {
			return nil
		}
		return m.keepCheck(t, got, now)
	}
	if group != "" && len(chosen) > 0 {
		gs := m.pluginSet(m.GroupPluginsPath(group))
		t := &pinTarget{who: PinFor{Key: "group:" + group, Check: true}, file: m.groupPinsPath(paddock)}
		t.pins = m.readPins(t.file).Pins
		for _, id := range chosen {
			if gs.EnabledPlugins[id] {
				add(t, id, global, gs)
			}
		}
		out.Group = check(t)
	}
	files, _ := filepath.Glob(filepath.Join(m.cfg.DataDir, "users", "*", "paddocks", paddock, "bring.json"))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, f := range files {
		uid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(f))))
		if users != nil && !slices.Contains(users, uid) {
			continue
		}
		b, err := m.PaddockBring(uid, paddock)
		if err != nil || len(b.Plugins) == 0 {
			continue
		}
		own := m.ownPlugins(uid)
		t := &pinTarget{who: PinFor{Key: "user:" + uid, Check: true, Member: true}, file: m.ownPinsPath(uid, paddock), user: uid,
			def: func(id string) string { return pluginHash(own, id) }}
		t.pins = m.readPins(t.file).Pins
		for _, id := range slices.Sorted(maps.Keys(b.Plugins)) {
			if own.EnabledPlugins[id] && b.Plugins[id] == t.def(id) {
				add(t, id, global, own)
			}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if d := check(t); len(d) > 0 {
				mu.Lock()
				out.Own[t.user] = d
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// keepCheck keeps in the target's file what its check found (got, in the
// order of its asks), returning what it dropped.
func (m *Manager) keepCheck(t *pinTarget, got []PinOutcome, now int64) []DroppedPin {
	var dropped []DroppedPin
	_ = m.updatePins(t.file, func(v *Pins) {
		if v.Problems == nil {
			v.Problems = map[string]string{}
		}
		if v.Updates == nil {
			v.Updates = map[string]PinnedPlugin{}
		}
		for i, id := range t.ids {
			o := got[i]
			was, pinned := v.Pins[id]
			if was.Hash != t.pins[id].Hash {
				continue // changed meanwhile: the next check
			}
			switch {
			case o.Missing && pinned:
				delete(v.Pins, id)
				delete(v.Updates, id)
				delete(v.Problems, id)
				d := DroppedPin{ID: id, Version: was.Version, Commit: was.Commit, At: now}
				v.Dropped = append([]DroppedPin{d}, v.Dropped...)
				dropped = append(dropped, d)
			case o.Missing:
				v.Problems[id] = "its marketplace doesn't list it"
			case o.Err != nil:
				v.Problems[id] = cleanText(o.Err.Error())
			default:
				delete(v.Problems, id)
				if pinned && was.Content == o.Pin.Content {
					delete(v.Updates, id)
					continue
				}
				p := PinnedPlugin{Pin: o.Pin, At: now}
				if t.def != nil {
					p.Def = t.def(id)
				}
				v.Updates[id] = p
			}
		}
		if len(v.Dropped) > maxDropped {
			v.Dropped = v.Dropped[:maxDropped]
		}
		v.Checked = now
	})
	return dropped
}

// ErrPinUpdateChanged: an update to take in isn't the one asked for (a
// check found another since the page showed it).
var ErrPinUpdateChanged = errors.New("the update changed since this page showed it: look at it again")

// takePinUpdates takes in the updates the last check found for the
// plugins: want, by id, the hash of the update the user saw (Updates'
// Hash). Any other than that takes nothing in (ErrPinUpdateChanged); one
// no longer there (taken in already) is passed over. It returns what
// each was and is now.
func (m *Manager) takePinUpdates(file string, want map[string]string) (map[string][2]PinnedPlugin, error) {
	taken := map[string][2]PinnedPlugin{}
	err := m.updatePins(file, func(v *Pins) {
		for id, h := range want {
			if u, ok := v.Updates[id]; ok && u.Hash != h {
				taken = nil
				return
			}
		}
		for id := range want {
			u, ok := v.Updates[id]
			if !ok {
				continue
			}
			if v.Pins == nil {
				v.Pins = map[string]PinnedPlugin{}
			}
			taken[id] = [2]PinnedPlugin{v.Pins[id], u}
			v.Pins[id] = u
			delete(v.Updates, id)
		}
	})
	if err == nil && taken == nil {
		err = ErrPinUpdateChanged
	}
	return taken, err
}

// TakeGroupPinUpdates takes in updates of the paddock's group plugins.
func (m *Manager) TakeGroupPinUpdates(paddock string, want map[string]string) (map[string][2]PinnedPlugin, error) {
	return m.takePinUpdates(m.groupPinsPath(paddock), want)
}

// TakeOwnPinUpdates takes in updates of the user's own for the paddock.
func (m *Manager) TakeOwnPinUpdates(userID, paddock string, want map[string]string) (map[string][2]PinnedPlugin, error) {
	return m.takePinUpdates(m.ownPinsPath(userID, paddock), want)
}

// ForgetGroupDropped clears what the paddock's page says was dropped of
// its group's plugins.
func (m *Manager) ForgetGroupDropped(paddock string) error {
	return m.updatePins(m.groupPinsPath(paddock), func(v *Pins) { v.Dropped = nil })
}

// ForgetOwnDropped clears what it says was dropped of the user's own.
func (m *Manager) ForgetOwnDropped(userID, paddock string) error {
	return m.updatePins(m.ownPinsPath(userID, paddock), func(v *Pins) { v.Dropped = nil })
}

// ---- installing them ----

// pinLevel is a level of pinned plugins: of picked (the plugins a level
// has that come in), those with a pin (for def's definition, when set),
// each as name@paddock-<marketplace> from Collie's marketplace.
func pinLevel(name string, picked PluginSet, pins map[string]PinnedPlugin, def func(string) string) Level {
	l := Level{Name: name, Set: PluginSet{EnabledPlugins: map[string]bool{}, ExtraKnownMarketplaces: map[string]Marketplace{}}, Pins: map[string]PinnedPlugin{}}
	for id, on := range picked.EnabledPlugins {
		p, ok := pins[id]
		pm := pinMarketName(pluginMarket(id))
		if !on || !ok || pm == "" || (def != nil && p.Def != def(id)) {
			continue
		}
		pid := PluginName(id) + "@" + pm
		l.Set.EnabledPlugins[pid] = true
		l.Set.ExtraKnownMarketplaces[pm] = Marketplace{Source: MarketplaceSource{Source: "directory", Path: path.Join(Home, pinsDir, pm)}}
		l.Pins[pid] = p
	}
	return l
}

// PinnedID is the name@marketplace a pinned plugin installs as.
func PinnedID(id string) string {
	pm := pinMarketName(pluginMarket(id))
	if pm == "" {
		return ""
	}
	return PluginName(id) + "@" + pm
}

// writePinMarkets writes Collie's marketplaces of pinned plugins in the
// home (byMkt: marketplace → plugin name → pin), and removes the others
// it wrote there earlier.
func writePinMarkets(root *os.Root, byMkt map[string]map[string]PinnedPlugin, removeOthers bool) error {
	var errs []error
	for pm, pins := range byMkt {
		var entries []json.RawMessage
		for _, name := range slices.Sorted(maps.Keys(pins)) {
			entries = append(entries, pins[name].Entry)
		}
		b, _ := json.MarshalIndent(map[string]any{"name": pm, "owner": map[string]string{"name": "Collie"}, "plugins": entries}, "", "  ")
		dir := path.Join(pinsDir, pm, ".claude-plugin")
		if err := root.MkdirAll(dir, 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := writeBytesInto(root, path.Join(dir, "marketplace.json"), append(b, '\n')); err != nil {
			errs = append(errs, err)
		}
	}
	if removeOthers {
		if d, err := root.Open(pinsDir); err == nil {
			names, _ := d.Readdirnames(-1)
			d.Close()
			for _, n := range names {
				if _, ok := byMkt[n]; !ok && strings.HasPrefix(n, pinPrefix) {
					_ = root.RemoveAll(path.Join(pinsDir, n))
				}
			}
		}
	}
	return errors.Join(errs...)
}
