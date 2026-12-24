package session

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// The models a user's OpenCode offers in a project. They come from the keys
// the user has there, so each user has a list for each project, which is
// theirs alone, in their own folder. Two things fill it:
//
//   - Collie asks OpenCode 2 itself, without a session and without calling a
//     model (sandbox/opencode_models.go): with each model's efforts, price
//     and context. It asks when someone is about to choose a model and the
//     list is missing or may be out of date: the keys, the settings or the
//     image changed, or it is openCodeModelsAge old.
//   - Each session lists the models it could change to. With OpenCode 1,
//     which can't be asked, that is all there is.
//
// Until a project has a list, the user's newest one from the same paddock
// stands in for it. Whatever fails, the list from before stays.

const (
	// A provider may have some 600 models, a gateway thousands, and all
	// that OpenCode knows are some 10,000: those fit, so that none is left
	// out in practice. If any is, the list says how many (Caps.Cut).
	maxOpenCodeModels     = 20000
	maxOpenCodeModelsText = 4 << 20
	// openCodeModelsAge is when a list is asked for again though nothing
	// Collie knows of changed: providers add and drop models.
	openCodeModelsAge = 12 * time.Hour
	// openCodeModelsRetry is how long Collie waits after it couldn't ask,
	// if the user doesn't ask for it.
	openCodeModelsRetry = 10 * time.Minute
	// maxOpenCodeAsks is how many OpenCodes are asked at once: each takes
	// some 400 MB while it answers.
	maxOpenCodeAsks = 2
	// maxOpenCodeLists is how many lists are kept in memory.
	maxOpenCodeLists = 32
)

// openCodeList is a user's list for a project, as kept.
type openCodeList struct {
	// Asked is when Collie asked for it (ms), 0 if a session listed it, and
	// Key what it depended on then (sandbox.OpenCodeModelsKey).
	Asked int64  `json:"asked,omitempty"`
	Key   string `json:"key,omitempty"`
	// Listed is when it was last known to be so, Paddock where.
	Listed  int64            `json:"listed"`
	Paddock string           `json:"paddock,omitempty"`
	Version string           `json:"version,omitempty"`
	Cut     int              `json:"cut,omitempty"`
	Default string           `json:"default,omitempty"`
	Models  []model.ModelOpt `json:"models"`
}

// openCodeAsk is how asking for a list last went.
type openCodeAsk struct {
	at  time.Time
	key string
	v1  bool   // it is OpenCode 1
	err string // why it couldn't be asked
}

// OpenCodeModelList is a list as the user's pages get it.
type OpenCodeModelList struct {
	// Tag tells this list from another: a page that has it gets no Models
	// (Same).
	Tag    string           `json:"tag"`
	Same   bool             `json:"same,omitempty"`
	Models []model.ModelOpt `json:"models"`
	// Cut is how many models more OpenCode has.
	Cut     int    `json:"cut,omitempty"`
	Default string `json:"default,omitempty"`
	// Listed is when (ms), Stand that it stands in for the project's own,
	// from another project of theirs.
	Listed int64 `json:"listed,omitempty"`
	Stand  bool  `json:"stand,omitempty"`
	// Asking: OpenCode is being asked, and the page hears of it
	// ({"t":"models"}).
	Asking bool `json:"asking,omitempty"`
	// V1: this OpenCode can't be asked: its sessions list its models.
	V1    bool   `json:"v1,omitempty"`
	Error string `json:"error,omitempty"`
}

// openCodeCaps is cleanCaps for OpenCode, which has more models.
func openCodeCaps(c model.Caps) model.Caps {
	return cleanCapsTo(c, maxOpenCodeModels, maxOpenCodeModelsText)
}

func (m *Manager) openCodeListPath(uid, pid string) string {
	if m.sb == nil {
		return "" // (kept in memory only)
	}
	return filepath.Join(m.sb.UserDir(uid), "opencode-models", pid+".json")
}

// openCodeListLocked is the user's list for the project, nil if there is
// none. m.ocMu must be held; the list isn't to be changed.
func (m *Manager) openCodeListLocked(uid, pid string) *openCodeList {
	if l, ok := m.ocLists[uid+"/"+pid]; ok {
		return l
	}
	p := m.openCodeListPath(uid, pid)
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var l openCodeList
	if json.Unmarshal(b, &l) != nil {
		return nil
	}
	c := openCodeCaps(model.Caps{Models: l.Models, Cut: l.Cut})
	l.Models, l.Cut = c.Models, c.Cut
	m.rememberListLocked(uid, pid, &l)
	return &l
}

func (m *Manager) rememberListLocked(uid, pid string, l *openCodeList) {
	if m.ocLists == nil {
		m.ocLists = map[string]*openCodeList{}
	}
	for k := range m.ocLists {
		if len(m.ocLists) < maxOpenCodeLists {
			break
		}
		delete(m.ocLists, k)
	}
	m.ocLists[uid+"/"+pid] = l
}

// saveOpenCodeListLocked makes l the user's list for the project and tells their
// pages.
func (m *Manager) saveOpenCodeListLocked(uid, pid string, l *openCodeList) {
	m.rememberListLocked(uid, pid, l)
	p := m.openCodeListPath(uid, pid)
	if p == "" {
		return
	}
	b, err := json.Marshal(l)
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
			err = fsutil.WriteFile(p, b, 0o600)
		}
	}
	if err != nil {
		log.Printf("save opencode's models of %s: %v", uid, err)
	}
}

func (m *Manager) tellOpenCodeModels(uid, pid string) {
	m.hub.BroadcastWhere(map[string]any{"t": "models", "project": pid}, func(id string) bool { return id == uid })
}

// openCodeListOr is the user's list for the project, or what stands in for
// it (stand): their newest one from the same paddock, or, from before
// lists were each project's, the last any session of theirs listed.
func (m *Manager) openCodeListOr(uid string, p model.Project) (l *openCodeList, stand bool) {
	pd := m.PaddockOf(p)
	m.ocMu.Lock()
	defer m.ocMu.Unlock()
	if l := m.openCodeListLocked(uid, p.ID); l != nil && l.Paddock == pd {
		return l, false
	}
	// The newest first, by when the file was written: only the one that
	// fits is read.
	type file struct {
		pid string
		at  time.Time
	}
	var files []file
	if dir := m.openCodeListPath(uid, p.ID); dir != "" {
		es, _ := os.ReadDir(filepath.Dir(dir))
		for _, e := range es {
			pid, ok := strings.CutSuffix(e.Name(), ".json")
			if fi, err := e.Info(); ok && err == nil && pid != p.ID && m.ProjectPaddock(pid) == pd {
				files = append(files, file{pid, fi.ModTime()})
			}
		}
		slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	} else {
		for k, l := range m.ocLists {
			if pid, ok := strings.CutPrefix(k, uid+"/"); ok && m.ProjectPaddock(pid) == pd {
				files = append(files, file{pid, time.UnixMilli(l.Listed)})
			}
		}
		slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	}
	for _, f := range files {
		if l := m.openCodeListLocked(uid, f.pid); l != nil && l.Paddock == pd && len(l.Models) > 0 {
			return l, true
		}
	}
	m.cmu.Lock()
	defer m.cmu.Unlock()
	if c := m.capsLocked(uid)["opencode"]; len(c.Models) > 0 {
		return &openCodeList{Models: c.Models, Cut: c.Cut}, true
	}
	return &openCodeList{}, true
}

// OpenCodeModels is what the user's OpenCode offers in the project, as far
// as Collie knows. With ask, OpenCode is asked again if that may be out of
// date, and with refresh in any case: the answer comes in the background.
// have is the Tag of the list the page has.
func (m *Manager) OpenCodeModels(a Actor, pid, have string, ask, refresh bool) (OpenCodeModelList, error) {
	p, err := m.visibleProject(a.ID, pid)
	if err != nil {
		return OpenCodeModelList{}, err
	}
	if !p.Isolated() && !a.Admin {
		return OpenCodeModelList{}, errHostOnly
	}
	m.ocMu.Lock()
	asking := m.ocAsking[a.ID+"/"+pid] != nil
	m.ocMu.Unlock()
	if ask || refresh {
		asking = m.askOpenCodeIfOld(p, a.ID, refresh)
	}
	l, stand := m.openCodeListOr(a.ID, p)
	out := OpenCodeModelList{Models: l.Models, Cut: l.Cut, Default: l.Default, Listed: l.Listed, Stand: stand, Asking: asking}
	m.ocMu.Lock()
	try := m.ocTries[a.ID+"/"+pid]
	m.ocMu.Unlock()
	if !asking {
		out.V1, out.Error = try.v1, try.err
	}
	out.Tag = strconv.FormatInt(l.Listed, 36) + "-" + strconv.Itoa(len(l.Models)) + "-" + l.Key
	if stand {
		out.Tag += "-s"
	}
	if have == out.Tag {
		out.Models, out.Same = nil, true
	} else if out.Models == nil {
		out.Models = []model.ModelOpt{}
	}
	return out, nil
}

// askOpenCodeIfOld asks for the user's list for the project in the
// background if it may be out of date, or with force in any case; asking
// says that it is being asked for.
func (m *Manager) askOpenCodeIfOld(p model.Project, uid string, force bool) (asking bool) {
	key, ok := m.openCodeKey(p, uid)
	k := uid + "/" + p.ID
	pd := m.PaddockOf(p)
	m.ocMu.Lock()
	defer m.ocMu.Unlock()
	if m.ocAsking[k] != nil {
		return true
	}
	if !ok {
		return false
	}
	if !force {
		if l := m.openCodeListLocked(uid, p.ID); l != nil && l.Paddock == pd && m.openCodeFreshLocked(l, key) {
			return false
		}
		if t := m.ocTries[k]; t.key == key && t.at.After(m.ocBuilt) {
			wait := openCodeModelsRetry
			if t.v1 {
				wait = openCodeModelsAge
			}
			if time.Since(t.at) < wait {
				return false
			}
		}
	}
	if !m.bg.enter() {
		return false
	}
	if m.ocAsking == nil {
		m.ocAsking = map[string]chan struct{}{}
		m.ocSlots = make(chan struct{}, maxOpenCodeAsks)
	}
	done := make(chan struct{})
	m.ocAsking[k] = done
	go func() {
		defer m.bg.leave()
		m.askOpenCode(p, uid, key)
		m.ocMu.Lock()
		delete(m.ocAsking, k)
		m.ocMu.Unlock()
		close(done)
		m.tellOpenCodeModels(uid, p.ID)
	}()
	return true
}

// openCodeFreshLocked: nothing the list was asked with has changed since.
func (m *Manager) openCodeFreshLocked(l *openCodeList, key string) bool {
	at := time.UnixMilli(l.Asked)
	return l.Asked > 0 && l.Key == key && time.Since(at) < openCodeModelsAge && at.After(m.ocBuilt)
}

// openCodeDir is the folder to ask for the project's models in: the
// project's own only once the user has run OpenCode in it. Its
// opencode.json may add providers and models, but also plugins, which are
// the repository's code: choosing a model mustn't be what runs that first.
func (m *Manager) openCodeDir(p model.Project, uid string) string {
	if p.Home {
		return p.Path
	}
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID && s.Owner == uid && s.Agent == "opencode" {
			return p.Path
		}
	}
	return ""
}

// openCodeKey is what the user's list for the project depends on
// (sandbox.OpenCodeModelsKey); false when OpenCode can't be asked there now.
func (m *Manager) openCodeKey(p model.Project, uid string) (string, bool) {
	if p.Elsewhere != nil || projectReady(p) != nil || m.homeShut(p) && !paddockAgent("opencode") {
		return "", false
	}
	dir := m.openCodeDir(p, uid)
	if !p.Isolated() {
		bin := m.acpBin("opencode")
		if _, err := exec.LookPath(bin); err != nil {
			return "", false
		}
		return sandbox.HostOpenCodeModelsKey(bin, m.HostEnv(p, uid), dir), true
	}
	if m.sb == nil {
		return "", false
	}
	image := m.sb.ReadyImage(p.Image)
	if image == "" {
		return "", false // (choosing a model doesn't wait for a build)
	}
	key := m.sb.OpenCodeModelsKey(p.ID, uid, image, dir)
	if m.sb.Stale(p.ID, uid) {
		// The container in use still runs the image from before: what its
		// OpenCode says doesn't hold for the next one.
		key += "-before"
	}
	return key, true
}

var errOpenCodeStale = errors.New("OpenCode still has a provider here that was removed")

// askOpenCode asks the user's OpenCode in the project for its models, and
// keeps them. key is what they depended on when it was decided.
func (m *Manager) askOpenCode(p model.Project, uid, key string) {
	ctx, cancel := m.bgContext()
	defer cancel()
	select {
	case m.ocSlots <- struct{}{}:
		defer func() { <-m.ocSlots }()
	case <-ctx.Done():
		return
	}
	start := time.Now()
	res, err := func() (sandbox.OpenCodeModels, error) {
		dir := m.openCodeDir(p, uid)
		if !p.Isolated() {
			if dir == "" {
				dir, _ = os.UserHomeDir()
			}
			return sandbox.HostOpenCodeModels(ctx, m.acpBin("opencode"), append(os.Environ(), m.HostEnv(p, uid)...), dir)
		}
		if err := m.EnsureContainer(p, uid); err != nil {
			return sandbox.OpenCodeModels{}, err
		}
		var stale *sandbox.StaleOpenCodeError
		if err := m.syncOpenCode(p.ID, uid); errors.As(err, &stale) {
			return sandbox.OpenCodeModels{}, errOpenCodeStale
		}
		// (A provider signed in to in the container became theirs.)
		if k, ok := m.openCodeKey(p, uid); ok {
			key = k
		}
		return m.sb.OpenCodeModels(ctx, p.ID, uid, cmp.Or(dir, sandbox.Home))
	}()
	if ctx.Err() != nil {
		return
	}
	try := openCodeAsk{at: start, key: key, v1: err == nil && !res.V2}
	if err != nil {
		log.Printf("opencode's models of %s in %s: %v", uid, p.ID, err)
		try.err = capText(err.Error(), 300)
	}
	var caps model.Caps
	if err == nil && res.V2 {
		caps = openCodeCaps(model.Caps{Models: res.Models, Cut: res.Total - len(res.Models)})
	}
	m.ocMu.Lock()
	if m.ocTries == nil {
		m.ocTries = map[string]openCodeAsk{}
	}
	m.ocTries[uid+"/"+p.ID] = try
	if caps.Models != nil {
		l := &openCodeList{Asked: start.UnixMilli(), Key: key, Listed: start.UnixMilli(), Paddock: m.PaddockOf(p),
			Version: res.Version, Cut: caps.Cut, Models: caps.Models}
		if slices.ContainsFunc(l.Models, func(mo model.ModelOpt) bool { return mo.ID == res.Default }) {
			l.Default = res.Default
		}
		m.saveOpenCodeListLocked(uid, p.ID, l)
	}
	m.ocMu.Unlock()
}

// openCodeListed takes the models a session of OpenCode's listed (cleaned)
// into its owner's list for the project. A session says the efforts of the
// model it is set to only, and no prices: the rest stays as known.
func (m *Manager) openCodeListed(sess model.Session, c model.Caps) {
	p, ok := m.st.Project(sess.ProjectID)
	if !ok || sess.Owner == "" || c.Models == nil {
		return
	}
	known, stand := m.openCodeListOr(sess.Owner, p)
	by := make(map[string]model.ModelOpt, len(known.Models))
	for _, mo := range known.Models {
		by[mo.ID] = mo
	}
	key, _ := m.openCodeKey(p, sess.Owner)
	m.ocMu.Lock()
	// A list Collie asked for a moment ago has all there are; a session,
	// as it starts, may not yet know those of a gateway or a server of the
	// user's own. So it only adds to it.
	keep := !stand && m.openCodeFreshLocked(known, key)
	m.ocMu.Unlock()
	var added, listed []model.ModelOpt
	has := make(map[string]bool, len(c.Models))
	for _, mo := range c.Models {
		has[mo.ID] = true
		old, ok := by[mo.ID]
		if ok {
			if mo.Efforts != nil {
				old.Efforts = mo.Efforts
			}
			old.Label, old.Provider = cmp.Or(old.Label, mo.Label), cmp.Or(old.Provider, mo.Provider)
			by[mo.ID] = old
			listed = append(listed, old)
		} else {
			added = append(added, mo)
		}
	}
	l := *known
	l.Paddock = m.PaddockOf(p)
	if stand {
		l = openCodeList{Paddock: m.PaddockOf(p), Cut: c.Cut}
		l.Models = make([]model.ModelOpt, 0, len(c.Models))
		for _, mo := range c.Models {
			if old, ok := by[mo.ID]; ok {
				mo = old
			}
			l.Models = append(l.Models, mo)
		}
	} else {
		l.Models = append(make([]model.ModelOpt, 0, len(known.Models)+len(added)), added...)
		for _, mo := range known.Models {
			if keep || has[mo.ID] {
				l.Models = append(l.Models, by[mo.ID])
			}
		}
		if !keep {
			l.Cut = c.Cut
		}
	}
	if !stand && reflect.DeepEqual(l.Models, known.Models) && l.Cut == known.Cut {
		return // (OpenCode lists its models again with every option set)
	}
	l.Listed = time.Now().UnixMilli()
	m.ocMu.Lock()
	m.saveOpenCodeListLocked(sess.Owner, p.ID, &l)
	m.ocMu.Unlock()
	m.tellOpenCodeModels(sess.Owner, p.ID)
}

// awaitOpenCodeModels is the user's list for the project, waiting a moment
// for it if it may be out of date.
func (m *Manager) awaitOpenCodeModels(p model.Project, uid string, wait time.Duration) *openCodeList {
	if m.askOpenCodeIfOld(p, uid, false) {
		m.ocMu.Lock()
		done := m.ocAsking[uid+"/"+p.ID]
		m.ocMu.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(wait):
			case <-m.bg.stopped():
			}
		}
	}
	l, _ := m.openCodeListOr(uid, p)
	return l
}

// openCodeBuilt: the agent image was built again, maybe with another
// OpenCode: the providers it knows are read again (not the users' models:
// those once they are looked at).
func (m *Manager) openCodeBuilt() {
	m.ocMu.Lock()
	m.ocBuilt = time.Now()
	m.ocMu.Unlock()
	m.probeOpenCode()
}

func (m *Manager) probeOpenCode() {
	if m.sb == nil || !m.sb.Available() || !m.sb.Status().Ready {
		return
	}
	ctx, cancel := m.bgContext()
	defer cancel()
	m.sb.LogOpenCodeProbe(ctx)
}
