package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Claude Code plugins are defined at five levels, merged in this order (a
// later level overrides an earlier one for the same plugin, so false turns
// off a plugin enabled above):
//
//	global    shared/claude/plugins.json               admins
//	group     groups/<id>/plugins.json                 the group's owners; its projects
//	personal  users/<id>/profile/claude/plugins.json   the user; all of their projects
//	project   homes/<project>.plugins.json             the project's managers
//	repo      .claude/settings.json and settings.local.json in the session's directory
//
// In a paddock other than the default one, the group and personal levels
// reach every project of the group's, or the user's, so of them come in
// only the group's plugins its owner chose for its projects (not its
// Homes) and the user's own that they turned on there, while its owner
// allows it (bring.go).
// The files use Claude Code's own keys (enabledPlugins, extraKnownMarketplaces).
// Enabling a plugin does not make Claude Code install it, so before a Claude
// agent starts Collie installs what is missing — and removes what it installed
// earlier and is no longer wanted — with `claude plugin` inside the user's
// container. Plugins therefore live in the container home, i.e. per
// (project, user). Ones installed by hand in a terminal are left alone, and
// false only means "Collie does not install it".

// BuiltinMarketplace is Anthropic's plugin directory, which Claude Code
// knows without adding it.
const BuiltinMarketplace = "anthropic-plugin-directory"

// Plugin levels, in merge order.
const (
	LevelGlobal   = "global"
	LevelGroup    = "group"
	LevelPersonal = "personal"
	LevelProject  = "project"
	LevelRepo     = "repo"
)

type PluginSet struct {
	EnabledPlugins         map[string]bool        `json:"enabledPlugins,omitempty"`
	ExtraKnownMarketplaces map[string]Marketplace `json:"extraKnownMarketplaces,omitempty"`
}

// Same reports whether both say the same.
func (s PluginSet) Same(o PluginSet) bool {
	return maps.Equal(s.EnabledPlugins, o.EnabledPlugins) && maps.Equal(s.ExtraKnownMarketplaces, o.ExtraKnownMarketplaces)
}

type Marketplace struct {
	Source MarketplaceSource `json:"source"`
}

// MarketplaceSource is where a marketplace comes from, as in Claude Code's
// settings: {"source": "github", "repo": "owner/repo"}, {"source": "git",
// "url": …} or {"source": "url", "url": …/marketplace.json}. A repository
// may also point at a marketplace inside itself: {"source": "directory",
// "path": …}.
type MarketplaceSource struct {
	Source string `json:"source"`
	Repo   string `json:"repo,omitempty"`
	URL    string `json:"url,omitempty"`
	Path   string `json:"path,omitempty"`
}

// Summary names what a set turns on and off and its marketplaces (for the
// audit log).
func (s PluginSet) Summary() map[string]any {
	on, off := s.Names()
	markets := []string{}
	for k := range s.ExtraKnownMarketplaces {
		markets = append(markets, k)
	}
	sort.Strings(markets)
	return map[string]any{"on": on, "off": off, "marketplaces": markets}
}

// Names are the plugins a set turns on, and those it turns off, sorted.
func (s PluginSet) Names() (on, off []string) {
	on, off = []string{}, []string{}
	for k, v := range s.EnabledPlugins {
		if v {
			on = append(on, k)
		} else {
			off = append(off, k)
		}
	}
	sort.Strings(on)
	sort.Strings(off)
	return on, off
}

// Level is one level's definition.
type Level struct {
	Name string
	Set  PluginSet
	// Pins: of a paddock's pinned plugins (pins.go), each by the
	// name@paddock-<marketplace> it installs as.
	Pins map[string]PinnedPlugin
}

// EffectivePlugin is a plugin after merging the levels.
type EffectivePlugin struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	From    string `json:"from"` // the level that decided
}

const maxPlugins = 200

var (
	pluginIDRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}@[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	mktNameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	ghRepoRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9._-]+$`)
	safeIDRe    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	sourceURLRe = regexp.MustCompile(`^(?:(?:https?|ssh|git)://[^\s]+|[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[^\s]+)$`)
)

// Validate checks a definition edited in the UI. (Repositories' settings are
// filtered by the same rules when read, see clean.)
func (s PluginSet) Validate() error {
	if len(s.EnabledPlugins) > maxPlugins {
		return fmt.Errorf("too many plugins (max %d)", maxPlugins)
	}
	for id := range s.EnabledPlugins {
		if !pluginIDRe.MatchString(id) {
			return fmt.Errorf("invalid plugin %q (use name@marketplace)", id)
		}
	}
	for name, mk := range s.ExtraKnownMarketplaces {
		if err := validMarketplace(name, mk.Source, false); err != nil {
			return err
		}
	}
	return nil
}

func validMarketplace(name string, src MarketplaceSource, allowDir bool) error {
	if !mktNameRe.MatchString(name) || name == BuiltinMarketplace {
		return fmt.Errorf("invalid marketplace name %q", name)
	}
	if strings.HasPrefix(name, pinPrefix) {
		return fmt.Errorf("marketplace %s: names starting with %s are Collie's", name, pinPrefix)
	}
	if _, err := src.arg(allowDir); err != nil {
		return fmt.Errorf("marketplace %s: %v", name, err)
	}
	return nil
}

// arg is the source as `claude plugin marketplace add` takes it. Nothing
// returned starts with "-" (it is passed as an argument).
func (s MarketplaceSource) arg(allowDir bool) (string, error) {
	switch s.Source {
	case "github":
		if ghRepoRe.MatchString(s.Repo) {
			return s.Repo, nil
		}
		return "", errors.New("a github source needs repo: owner/repo")
	case "git", "url":
		if sourceURLRe.MatchString(s.URL) {
			return s.URL, nil
		}
		return "", errors.New("needs a URL (https://…)")
	case "directory":
		if allowDir && filepath.IsAbs(s.Path) {
			return filepath.Clean(s.Path), nil
		}
		if allowDir {
			return "", errors.New("needs a path")
		}
	}
	return "", fmt.Errorf("unsupported source %q (use github, git or url)", s.Source)
}

// clean drops what Validate would reject, reporting each problem.
func (s PluginSet) clean(allowDir bool) (PluginSet, []error) {
	var errs []error
	out := PluginSet{EnabledPlugins: map[string]bool{}, ExtraKnownMarketplaces: map[string]Marketplace{}}
	for _, id := range slices.Sorted(maps.Keys(s.EnabledPlugins)) {
		if !pluginIDRe.MatchString(id) {
			errs = append(errs, fmt.Errorf("invalid plugin %q (use name@marketplace)", id))
			continue
		}
		if len(out.EnabledPlugins) >= maxPlugins {
			errs = append(errs, fmt.Errorf("too many plugins (max %d)", maxPlugins))
			break
		}
		out.EnabledPlugins[id] = s.EnabledPlugins[id]
	}
	for _, name := range slices.Sorted(maps.Keys(s.ExtraKnownMarketplaces)) {
		mk := s.ExtraKnownMarketplaces[name]
		if err := validMarketplace(name, mk.Source, allowDir); err != nil {
			errs = append(errs, err)
			continue
		}
		out.ExtraKnownMarketplaces[name] = mk
	}
	return out, errs
}

// MergePlugins merges the levels in order. Marketplaces declared at a later
// level replace earlier ones of the same name. Of Collie's marketplaces of
// pinned plugins (paddock-…), only what is pinned now counts, whatever a
// level turns on there.
func MergePlugins(levels []Level) ([]EffectivePlugin, map[string]MarketplaceSource) {
	byID := map[string]EffectivePlugin{}
	mkts := map[string]MarketplaceSource{}
	pinned := map[string]bool{}
	for _, l := range levels {
		for id := range l.Pins {
			pinned[id] = true
		}
	}
	for _, l := range levels {
		for id, on := range l.Set.EnabledPlugins {
			if strings.HasPrefix(pluginMarket(id), pinPrefix) && !pinned[id] {
				continue
			}
			byID[id] = EffectivePlugin{ID: id, Enabled: on, From: l.Name}
		}
		for name, mk := range l.Set.ExtraKnownMarketplaces {
			mkts[name] = mk.Source
		}
	}
	out := make([]EffectivePlugin, 0, len(byID))
	for _, e := range byID {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, mkts
}

// ---- where the levels are kept ----

func (m *Manager) GlobalPluginsPath() string {
	return filepath.Join(m.SharedPath(), "claude", "plugins.json")
}

func (m *Manager) PersonalPluginsPath(userID string) string {
	return filepath.Join(m.PersonalDir(userID), "claude", "plugins.json")
}

func (m *Manager) groupDir(groupID string) string {
	return filepath.Join(m.cfg.DataDir, "groups", groupID)
}

func (m *Manager) GroupPluginsPath(groupID string) string {
	return filepath.Join(m.groupDir(groupID), "plugins.json")
}

func (m *Manager) ProjectPluginsPath(projectID string) string {
	return filepath.Join(m.cfg.DataDir, "homes", projectID+".plugins.json")
}

// RemoveGroup deletes a group's data (its plugin definition).
func (m *Manager) RemoveGroup(groupID string) {
	if safeIDRe.MatchString(groupID) {
		_ = os.RemoveAll(m.groupDir(groupID))
	}
}

// ReadPluginSet reads a level's definition ("" content or no file: empty).
func ReadPluginSet(path string) (PluginSet, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return PluginSet{}, nil
	}
	if err != nil {
		return PluginSet{}, err
	}
	var s PluginSet
	if len(bytes.TrimSpace(b)) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return PluginSet{}, fmt.Errorf("%s: %v", filepath.Base(path), err)
	}
	return s, nil
}

// WritePluginSet validates and replaces a level's definition.
func WritePluginSet(path string, s PluginSet) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := path + ".collie-tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readRepoPlugins reads the plugin keys of the repository's Claude Code
// settings in dir (settings.local.json over settings.json). The directory
// is the agent's to write, so it is read through os.Root and only what
// passes validation is kept; relative directory marketplaces are resolved
// against dir.
func readRepoPlugins(dir string) (PluginSet, []error) {
	out := PluginSet{EnabledPlugins: map[string]bool{}, ExtraKnownMarketplaces: map[string]Marketplace{}}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out, nil
	}
	defer root.Close()
	var errs []error
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json"} {
		b, err := readInRoot(root, name, 1<<20)
		if err != nil {
			continue
		}
		var raw struct {
			EnabledPlugins         map[string]any             `json:"enabledPlugins"`
			ExtraKnownMarketplaces map[string]json.RawMessage `json:"extraKnownMarketplaces"`
		}
		if err := json.Unmarshal(b, &raw); err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", name, err))
			continue
		}
		for id, v := range raw.EnabledPlugins {
			if on, ok := v.(bool); ok {
				out.EnabledPlugins[id] = on
			}
		}
		for mk, v := range raw.ExtraKnownMarketplaces {
			var decl Marketplace
			if json.Unmarshal(v, &decl) != nil {
				errs = append(errs, fmt.Errorf("%s: marketplace %s: unreadable source", name, mk))
				continue
			}
			if decl.Source.Source == "directory" && decl.Source.Path != "" && !filepath.IsAbs(decl.Source.Path) {
				decl.Source.Path = filepath.Join(dir, decl.Source.Path)
			}
			out.ExtraKnownMarketplaces[mk] = decl
		}
	}
	cleaned, cerrs := out.clean(true)
	return cleaned, append(errs, cerrs...)
}

// PluginLevels are the definitions that apply to the user's agents in the
// project, in merge order; cwd is the agent's directory, whose repository
// settings come last ("" leaves them out). Problems (unreadable files,
// invalid entries, which are skipped) are returned alongside.
func (m *Manager) PluginLevels(p model.Project, userID, cwd string) ([]Level, []error) {
	var levels []Level
	var errs []error
	addOf := func(name, path string, pick func(PluginSet) PluginSet) {
		s, err := ReadPluginSet(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s plugins: %v", name, err))
			return
		}
		s, cerrs := s.clean(false)
		for _, e := range cerrs {
			errs = append(errs, fmt.Errorf("%s plugins: %v", name, e))
		}
		if pick != nil {
			s = pick(s)
		}
		levels = append(levels, Level{Name: name, Set: s})
	}
	add := func(name, path string) { addOf(name, path, nil) }
	add(LevelGlobal, m.GlobalPluginsPath())
	if pd := m.paddock(p.ID); pd == "" && m.isWalled(p.ID) {
		// The default paddock's walled Home: none of the group's or the
		// user's own, as in a paddock's Home with none brought in.
	} else if pd == "" {
		if p.OwnerGroup != "" {
			add(LevelGroup, m.GroupPluginsPath(p.OwnerGroup))
		}
		add(LevelPersonal, m.PersonalPluginsPath(userID))
	} else {
		// In a paddock: of the group's plugins those its owner chose, and
		// of the user's own those they turned on there, as each was
		// pinned (pins.go).
		if chosen := m.paddockRules(pd).GroupPlugins; p.OwnerGroup != "" && !p.Home && len(chosen) > 0 {
			gs, err := ReadPluginSet(m.GroupPluginsPath(p.OwnerGroup))
			if err != nil {
				errs = append(errs, fmt.Errorf("%s plugins: %v", LevelGroup, err))
			}
			gs, _ = gs.clean(false)
			s := pickPlugins(gs, func(id string) bool { return slices.Contains(chosen, id) })
			levels = append(levels, pinLevel(LevelGroup, s, m.GroupPins(pd).Pins, nil))
		}
		if want := m.brought(userID, pd).Plugins; len(want) > 0 {
			own := m.ownPlugins(userID)
			def := func(id string) string { return pluginHash(own, id) }
			s := pickPlugins(own, func(id string) bool { h, ok := want[id]; return ok && h == def(id) })
			levels = append(levels, pinLevel(LevelPersonal, s, m.OwnPins(userID, pd).Pins, def))
		}
	}
	add(LevelProject, m.ProjectPluginsPath(p.ID))
	if cwd != "" {
		s, rerrs := readRepoPlugins(cwd)
		for _, e := range rerrs {
			errs = append(errs, fmt.Errorf("repository plugins: %v", e))
		}
		levels = append(levels, Level{Name: LevelRepo, Set: s})
	}
	return levels, errs
}

// ---- installing into a container ----

// What Collie finds in a container home (all read on the host).
type homePlugins struct {
	installed map[string]bool   // installed at user scope
	commits   map[string]string // of those, the commit Claude Code says it installed
	markets   map[string]bool   // added marketplaces
	dirs      map[string]string // of those, the folder of a directory one
	managed   map[string]bool   // installed by Collie
	pins      map[string]string // of those, a pinned one's Pin.Hash
}

const managedFile = ".claude/collie-plugins.json"

func readHomePlugins(root *os.Root) homePlugins {
	h := homePlugins{installed: map[string]bool{}, commits: map[string]string{}, markets: map[string]bool{}, dirs: map[string]string{}, managed: map[string]bool{}, pins: map[string]string{}}
	read := func(name string, v any) {
		if b, err := readRegular(root, name, 8<<20); err == nil {
			_ = json.Unmarshal(b, v)
		}
	}
	var inst struct {
		Plugins map[string][]struct {
			Scope  string `json:"scope"`
			Commit string `json:"gitCommitSha"`
		} `json:"plugins"`
	}
	read(".claude/plugins/installed_plugins.json", &inst)
	for id, entries := range inst.Plugins {
		for _, e := range entries {
			if e.Scope == "user" {
				h.installed[id] = true
				h.commits[id] = e.Commit
			}
		}
	}
	var mk map[string]json.RawMessage
	read(".claude/plugins/known_marketplaces.json", &mk)
	for name, raw := range mk {
		h.markets[name] = true
		var v struct {
			Source MarketplaceSource `json:"source"`
		}
		if json.Unmarshal(raw, &v) == nil && v.Source.Source == "directory" {
			h.dirs[name] = v.Source.Path
		}
	}
	var st struct {
		Managed []string          `json:"managed"`
		Pins    map[string]string `json:"pins"`
	}
	read(managedFile, &st)
	for _, id := range st.Managed {
		h.managed[id] = true
		if p := st.Pins[id]; p != "" {
			h.pins[id] = p
		}
	}
	return h
}

// InstalledByCollie lists the plugins Collie installed in the user's home
// for the project and still finds there: the ones a level turning them
// off removes before the next Claude agent starts.
func (m *Manager) InstalledByCollie(projectID, userID string) map[string]bool {
	out := map[string]bool{}
	root, err := os.OpenRoot(m.HomeDir(projectID, userID))
	if err != nil {
		return out
	}
	defer root.Close()
	h := readHomePlugins(root)
	for id := range h.managed {
		if h.installed[id] {
			out[id] = true
		}
	}
	return out
}

// PluginName is a plugin's name without its marketplace (name@marketplace).
func PluginName(id string) string {
	if i := strings.LastIndex(id, "@"); i >= 0 {
		return id[:i]
	}
	return id
}

func writeManaged(root *os.Root, managed map[string]bool, pins map[string]string) error {
	v := map[string]any{"managed": slices.Sorted(maps.Keys(managed))}
	if len(pins) > 0 {
		v["pins"] = pins
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	if err := root.MkdirAll(".claude", 0o755); err != nil {
		return err
	}
	return writeBytesInto(root, managedFile, append(b, '\n'))
}

type pluginPlan struct {
	install   []string
	uninstall []string
	managed   map[string]bool // Collie's plugins that stay
}

// planPlugins: install what is wanted and missing; uninstall what Collie
// installed and is no longer wanted. Plugins installed by hand are never
// removed, and do not become Collie's when they are also wanted.
func planPlugins(want []string, h homePlugins) pluginPlan {
	p := pluginPlan{managed: map[string]bool{}}
	wanted := map[string]bool{}
	for _, id := range want {
		wanted[id] = true
		if !h.installed[id] {
			p.install = append(p.install, id)
		}
	}
	for id := range h.managed {
		switch {
		case !h.installed[id]:
			// removed by hand: forget it (reinstalled above if still wanted)
		case wanted[id]:
			p.managed[id] = true
		default:
			p.uninstall = append(p.uninstall, id)
		}
	}
	sort.Strings(p.install)
	sort.Strings(p.uninstall)
	return p
}

// SyncPlugins brings the plugins in the user's (running) container for the
// project in line with levels. notify, if set, gets progress and problems
// worth showing the user; the problems are also returned.
//
// Pinned plugins (Level.Pins) install from Collie's marketplaces, written
// in the home first, whatever a level declares of the same name; one
// installed at another pin (or by hand) installs again.
func (m *Manager) SyncPlugins(p model.Project, userID string, levels []Level, notify func(string)) error {
	if notify == nil {
		notify = func(string) {}
	}
	l := m.lock("plugins/" + p.ID + "/" + userID)
	l.Lock()
	defer l.Unlock()

	var errs []error
	report := func(err error) {
		errs = append(errs, err)
		notify(err.Error())
	}
	eff, mkts := MergePlugins(levels)
	// Of two pins of one plugin, the first level's (the group's before
	// the user's own).
	pins := map[string]PinnedPlugin{}
	byMkt := map[string]map[string]PinnedPlugin{}
	for _, lv := range levels {
		for _, pid := range slices.Sorted(maps.Keys(lv.Pins)) {
			pin := lv.Pins[pid]
			if had, ok := pins[pid]; ok {
				if had.Hash != pin.Hash {
					report(fmt.Errorf("Plugin %s: the group's version comes in, not your own", pid))
				}
				continue
			}
			pins[pid] = pin
			pm := pluginMarket(pid)
			if byMkt[pm] == nil {
				byMkt[pm] = map[string]PinnedPlugin{}
			}
			byMkt[pm][PluginName(pid)] = pin
		}
	}
	for pm := range byMkt {
		mkts[pm] = MarketplaceSource{Source: "directory", Path: path.Join(Home, pinsDir, pm)}
	}
	root, err := os.OpenRoot(m.HomeDir(p.ID, userID))
	if err != nil {
		return err
	}
	defer root.Close()
	skip := map[string]bool{} // pinned marketplaces that can't be used now
	if err := writePinMarkets(root, byMkt, false); err != nil {
		report(fmt.Errorf("Pinned plugins could not be written: %v", err))
		for pm := range byMkt {
			skip[pm] = true
		}
	}
	h := readHomePlugins(root)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cli := func(args ...string) error {
		// Removing needs no network: one try.
		stepCtx, cancel := context.WithTimeout(ctx, pluginStepTimeout)
		defer cancel()
		_, err := m.pluginCLI(stepCtx, p.ID, userID, args...)
		return err
	}
	// A Collie marketplace the home has from elsewhere is added anew;
	// removing it removes its plugins, which install again.
	for _, pm := range slices.Sorted(maps.Keys(byMkt)) {
		if skip[pm] || !h.markets[pm] || h.dirs[pm] == path.Join(Home, pinsDir, pm) {
			continue
		}
		if err := cli("marketplace", "remove", pm); err != nil {
			skip[pm] = true
			report(fmt.Errorf("Marketplace %s could not be removed: %v", pm, err))
			continue
		}
		delete(h.markets, pm)
		for id := range h.installed {
			if pluginMarket(id) == pm {
				delete(h.installed, id)
			}
		}
	}
	var want []string
	for _, e := range eff {
		if e.Enabled && !skip[pluginMarket(e.ID)] {
			want = append(want, e.ID)
		}
	}
	// A pinned one installed at another pin, or by hand, installs again.
	atPin := map[string]bool{} // pinned ones installed at their pin
	for _, id := range want {
		pin, ok := pins[id]
		switch {
		case !ok || !h.installed[id]:
		case h.managed[id] && h.pins[id] == pin.Hash && h.commits[id] == pin.Commit:
			atPin[id] = true
		default:
			if err := cli("uninstall", id, "--scope", "user"); err != nil {
				report(fmt.Errorf("Plugin %s could not be removed to install its pinned version: %v", id, err))
				continue
			}
			delete(h.installed, id)
		}
	}
	plan := planPlugins(want, h)
	pinsNow := func() map[string]string {
		out := map[string]string{}
		for id := range plan.managed {
			if atPin[id] {
				out[id] = pins[id].Hash
			}
		}
		return out
	}
	if len(plan.install) == 0 && len(plan.uninstall) == 0 {
		if now := pinsNow(); !maps.Equal(plan.managed, h.managed) || !maps.Equal(now, h.pins) {
			if err := writeManaged(root, plan.managed, now); err != nil {
				errs = append(errs, err)
			}
		}
		_ = writePinMarkets(root, byMkt, true)
		return errors.Join(errs...)
	}

	if len(plan.install) > 0 {
		notify("Installing Claude plugins: " + strings.Join(plan.install, ", "))
	}
	added, failed := map[string]bool{}, map[string]bool{}
	for _, id := range plan.install {
		mkt := pluginMarket(id)
		if mkt != BuiltinMarketplace && !h.markets[mkt] && !added[mkt] {
			if failed[mkt] {
				continue
			}
			src, ok := mkts[mkt]
			if !ok {
				failed[mkt] = true
				report(fmt.Errorf("Plugin %s: unknown marketplace %s (add it to the plugin settings)", id, mkt))
				continue
			}
			arg, err := src.arg(true)
			if err == nil {
				var res cliResult
				res, err = m.pluginStep(ctx, p.ID, userID, "marketplace", "add", arg)
				if err == nil && res.Marketplace != "" && res.Marketplace != mkt {
					if strings.HasPrefix(res.Marketplace, pinPrefix) {
						// Collie's names come from nowhere else (it is added now).
						_ = cli("marketplace", "remove", res.Marketplace)
					}
					err = fmt.Errorf("it is named %s, not %s", res.Marketplace, mkt)
				}
			}
			if err != nil {
				failed[mkt] = true
				report(fmt.Errorf("Marketplace %s could not be added: %v", mkt, err))
				continue
			}
			added[mkt] = true
		}
		if _, err := m.pluginStep(ctx, p.ID, userID, "install", id, "--scope", "user"); err != nil {
			report(fmt.Errorf("Plugin %s could not be installed: %v", id, err))
			continue
		}
		plan.managed[id] = true
		if pin, ok := pins[id]; ok {
			// Pinned: only as Claude Code says it installed it.
			if got := readHomePlugins(root).commits[id]; got != pin.Commit {
				report(fmt.Errorf("Plugin %s was installed at another commit than its pinned one (%.12s): it is removed", id, got))
				if err := cli("uninstall", id, "--scope", "user"); err == nil {
					delete(plan.managed, id)
				}
				continue
			}
			atPin[id] = true
		}
	}
	if len(plan.uninstall) > 0 {
		notify("Removing Claude plugins: " + strings.Join(plan.uninstall, ", "))
	}
	for _, id := range plan.uninstall {
		if err := cli("uninstall", id, "--scope", "user"); err != nil {
			plan.managed[id] = true // still Collie's: try again next time
			report(fmt.Errorf("Plugin %s could not be removed: %v", id, err))
		}
	}
	if err := writeManaged(root, plan.managed, pinsNow()); err != nil {
		errs = append(errs, err)
	}
	_ = writePinMarkets(root, byMkt, true)
	return errors.Join(errs...)
}

// cliResult is the line `claude plugin … --json` prints.
type cliResult struct {
	Outcome     string `json:"outcome"`
	Message     string `json:"message"`
	Marketplace string `json:"marketplace"`
	FailureCode string `json:"failureCode"`
}

// pluginStepTimeout bounds one step (a plugin's install, say), its second
// try included.
const pluginStepTimeout = 3 * time.Minute

// pluginRetryWait is how long a step that failed for want of a connection,
// or because the service was busy, waits before its second try (a variable
// for tests).
var pluginRetryWait = 3 * time.Second

// errStepTimedOut: the step ran out of time (it isn't tried again).
var errStepTimedOut = errors.New("timed out")

// cliError is a step that Claude Code reported as failed.
type cliError struct {
	res    cliResult
	stderr string
	msg    string // what is shown: the JSON message, else stderr's last line
}

func (e *cliError) Error() string { return e.msg }

// netError is a step that failed twice because a connection could not be
// made (to host, when the message names one).
type netError struct {
	host string
	err  error
}

func (e *netError) Error() string {
	to := "the network"
	if e.host != "" {
		to = e.host
	}
	return "could not connect to " + to + " (tried twice): " + e.err.Error()
}

func (e *netError) Unwrap() error { return e.err }

// pluginStep runs `claude plugin <args> --json` like pluginCLI and, when
// that fails because a connection could not be made (a moment of trouble
// with the network, the server's or the proxy's) or the service said it is
// busy, tries once more after pluginRetryWait. Both tries share
// pluginStepTimeout.
func (m *Manager) pluginStep(ctx context.Context, projectID, userID string, args ...string) (cliResult, error) {
	ctx, cancel := context.WithTimeout(ctx, pluginStepTimeout)
	defer cancel()
	res, err := m.pluginCLI(ctx, projectID, userID, args...)
	if why, _ := whyFailed(err); why == failedOther {
		return res, err
	}
	log.Printf("project %s, user %s: claude plugin %s: %v (trying again)", projectID, userID, strings.Join(args, " "), err)
	select {
	case <-ctx.Done():
		return res, err
	case <-time.After(pluginRetryWait):
	}
	res, err = m.pluginCLI(ctx, projectID, userID, args...)
	if why, host := whyFailed(err); why == failedConnect {
		err = &netError{host: host, err: err}
	}
	return res, err
}

// Why a step failed, as far as trying it again goes.
type failure int

const (
	failedOther   failure = iota
	failedConnect         // a connection could not be made
	failedBusy            // the service said it can't answer for a moment
)

// Signs, in what Claude Code (2.1.337) and the git it runs report, that
// a connection could not be made: refused, reset, timed out, or the name
// not resolved, also where the container reached Collie's proxy and the
// proxy could not reach the host (Claude Code then says the proxy refused
// the connection). Matched in lower case.
var connectSigns = []string{
	"could not be reached", // Anthropic Directory: "it could not be reached; check your network connection"
	"check your network connection",
	"check your internet connection",
	"could not connect to",    // a URL marketplace: "Could not connect to https://…"; curl: "Could not connect to server"
	"failed to connect to",    // git: "Failed to connect to github.com port 443 …"
	"could not resolve host:", // git; not ssh's "Could not resolve hostname", which every clone over ssh says on an allowlist
	"proxy refused the connection",
	"connection refused", "connection reset", "connection timed out", "network is unreachable",
	"econnrefused", "econnreset", "etimedout", "enotfound", "eai_again", "enetunreach", "ehostunreach",
	"socket hang up",
}

// What Claude Code says when Anthropic's directory answers 429 or 5xx:
// "Anthropic Directory is unavailable: it is temporarily unavailable; try
// again shortly" (the same for both). The message itself says why it
// failed, so it is shown as it is.
var busySigns = []string{"temporarily unavailable", "try again shortly"}

// Signs that the place was reached and answered, or that Collie's proxy
// turned the host away (it isn't on the project's allowlist): trying again
// would fail the same way.
var answeredSigns = []string{
	"not found",
	"response 403", // git through the proxy: "CONNECT tunnel failed, response 403"
	"blocked by your organization",
}

// whyFailed tells why err's step failed, with the host the message names
// (if any) when a connection could not be made. A step that timed out is
// failedOther: it had its time.
func whyFailed(err error) (failure, string) {
	var ce *cliError
	if !errors.As(err, &ce) || ce.res.FailureCode == "not_found" {
		return failedOther, ""
	}
	text := ce.msg + "\n" + ce.stderr
	lower := strings.ToLower(text)
	for _, s := range answeredSigns {
		if strings.Contains(lower, s) {
			return failedOther, ""
		}
	}
	for _, s := range connectSigns {
		if strings.Contains(lower, s) {
			return failedConnect, connectHost(text)
		}
	}
	for _, s := range busySigns {
		if strings.Contains(lower, s) {
			return failedBusy, ""
		}
	}
	return failedOther, ""
}

// Where a message names the host it couldn't connect to, most telling first.
var connectHostRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)failed to connect to (\[[0-9a-f:.]+\]|[a-z0-9.-]+) port`),
	regexp.MustCompile(`(?i)could not resolve host: (\[[0-9a-f:.]+\]|[a-z0-9.-]+)`),
	regexp.MustCompile(`(?i)connect to host (\[[0-9a-f:.]+\]|[a-z0-9.-]+) port`),
	regexp.MustCompile(`(?:ENOTFOUND|EAI_AGAIN) ([A-Za-z0-9.-]+)`),
	regexp.MustCompile(`(?i)\b(?:https?|ssh|git)://(?:[^@/\s]+@)?(\[[0-9a-f:.]+\]|[a-z0-9.-]+)`),
}

// connectHost is the host a message says it couldn't connect to, or "".
// The loopback is left out: on an allowlist, that is the proxy's bridge in
// the container, not where Claude Code was going.
func connectHost(text string) string {
	for _, re := range connectHostRes {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			h := strings.TrimRight(strings.ToLower(m[1]), ".")
			if h == "" || h == "localhost" || h == "[::1]" || strings.HasPrefix(h, "127.") {
				continue
			}
			return h
		}
	}
	return ""
}

// pluginCLI runs `claude plugin <args> --json` in the user's container,
// until ctx ends.
func (m *Manager) pluginCLI(ctx context.Context, projectID, userID string, args ...string) (cliResult, error) {
	argv := append(append([]string{"claude", "plugin"}, args...), "--json")
	argv, kill := m.Exec(projectID, userID, Home, "plugins-"+randomHex(6), false, nil, argv)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = 5 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	stop := context.AfterFunc(ctx, func() { kill("KILL") })
	err := cmd.Run()
	stop()
	var res cliResult
	for _, line := range strings.Split(out.String(), "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "{") {
			_ = json.Unmarshal([]byte(line), &res)
		}
	}
	if ctx.Err() != nil {
		return res, errStepTimedOut
	}
	if err != nil || (res.Outcome != "" && res.Outcome != "ok") {
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = lastLine(errb.String())
		}
		if msg == "" && err != nil {
			msg = err.Error()
		}
		return res, &cliError{res: res, stderr: errb.String(), msg: msg}
	}
	return res, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- the plugin directory (for the UI's search) ----

// CatalogPlugin is a plugin listed in Anthropic's directory.
type CatalogPlugin struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

const (
	catalogTTL   = 6 * time.Hour
	catalogRetry = time.Minute
	// The directory lists thousands of plugins: a few MB of JSON (3.3 MB
	// for 5,400 plugins in December 2026), more than RunOnce keeps by
	// default.
	catalogMaxOutput = 64 << 20
)

func (m *Manager) catalogPath() string { return filepath.Join(m.cfg.DataDir, "plugin-catalog.json") }

// PluginCatalog lists the plugins of Anthropic's directory. It is fetched
// with the agent image's Claude Code in a throwaway container and cached
// for a few hours (a stale list is used when refreshing fails).
func (m *Manager) PluginCatalog() ([]CatalogPlugin, error) {
	m.catMu.Lock()
	defer m.catMu.Unlock()
	if m.catalog == nil {
		if b, err := os.ReadFile(m.catalogPath()); err == nil {
			var list []CatalogPlugin
			if json.Unmarshal(b, &list) == nil {
				m.catalog = list
				if fi, err := os.Stat(m.catalogPath()); err == nil {
					m.catAt = fi.ModTime()
				}
			}
		}
	}
	if m.catalog != nil && time.Since(m.catAt) < catalogTTL {
		return m.catalog, nil
	}
	// After a failure, wait a little before starting another container
	// (the UI searches as the user types).
	list, err := m.catalog, m.catErr
	if err == nil || time.Since(m.catErrAt) >= catalogRetry {
		list, err = m.fetchCatalog()
		m.catErr, m.catErrAt = err, time.Now()
	}
	if err != nil {
		if m.catalog != nil {
			log.Printf("plugin catalog: %v (using the cached one)", err)
			return m.catalog, nil
		}
		return nil, err
	}
	m.catalog, m.catAt = list, time.Now()
	if b, err := json.Marshal(list); err == nil {
		tmp := m.catalogPath() + ".collie-tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, m.catalogPath())
		}
	}
	return list, nil
}

func (m *Manager) fetchCatalog() ([]CatalogPlugin, error) {
	if !m.available {
		return nil, ErrUnavailable
	}
	if !m.Status().Ready {
		return nil, errors.New("the agent image is not built yet")
	}
	// The network of a project with internet access.
	run, err := m.RunOnce(context.Background(), RunSpec{Cmd: []string{"claude", "plugin", "list", "--available", "--json"},
		Network: NetInternet, Name: "collie-plugins-", Timeout: 2 * time.Minute, MaxOutput: catalogMaxOutput})
	if err == nil && run.Exit != 0 {
		err = fmt.Errorf("claude plugin list exited with %d: %s", run.Exit, strings.TrimSpace(run.Stderr))
	}
	if err != nil {
		return nil, err
	}
	var raw struct {
		Available []struct {
			PluginID    string `json:"pluginId"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"available"`
	}
	if err := json.Unmarshal([]byte(run.Stdout), &raw); err != nil {
		if len(run.Stdout) >= catalogMaxOutput {
			return nil, fmt.Errorf("plugin list: more than %d MB of output", catalogMaxOutput>>20)
		}
		return nil, fmt.Errorf("plugin list: %v", err)
	}
	// An empty list is a fetch that failed (Claude Code prints one when it
	// couldn't get the directory), not one to keep for hours: the last
	// list is used meanwhile.
	if len(raw.Available) == 0 {
		return nil, errors.New("plugin list: the directory came back empty")
	}
	list := make([]CatalogPlugin, 0, len(raw.Available))
	for _, a := range raw.Available {
		if pluginIDRe.MatchString(a.PluginID) {
			list = append(list, CatalogPlugin{ID: a.PluginID, Name: a.Name, Description: a.Description})
		}
	}
	return list, nil
}

// SearchCatalog returns up to limit plugins matching q: name matches
// before description matches, otherwise in the directory's order.
func SearchCatalog(list []CatalogPlugin, q string, limit int) []CatalogPlugin {
	q = strings.ToLower(strings.TrimSpace(q))
	out := []CatalogPlugin{}
	if q == "" {
		return append(out, list[:min(limit, len(list))]...)
	}
	var prefix, name, desc []CatalogPlugin
	for _, c := range list {
		n := strings.ToLower(c.Name)
		switch {
		case strings.HasPrefix(n, q):
			prefix = append(prefix, c)
		case strings.Contains(n, q):
			name = append(name, c)
		case strings.Contains(strings.ToLower(c.Description), q):
			desc = append(desc, c)
		}
	}
	for _, part := range [][]CatalogPlugin{prefix, name, desc} {
		for _, c := range part {
			if len(out) == limit {
				return out
			}
			out = append(out, c)
		}
	}
	return out
}
