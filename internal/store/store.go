// Package store persists projects, sessions and per-session timelines.
//
// Metadata lives in a single state.json that is rewritten (debounced,
// atomically) on change. Timelines are append-only JSONL files where the
// latest line for a given item id wins.
package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

type state struct {
	Projects  []*model.Project  `json:"projects"`
	Sessions  []*model.Session  `json:"sessions"`
	Schedules []*model.Schedule `json:"schedules,omitempty"`
	Settings  *model.Settings   `json:"settings,omitempty"`
	// Seen is each session's SeenBy, kept apart so that a session's JSON
	// (as browsers get it) never carries who read it when.
	Seen map[string]map[string]int64 `json:"seen,omitempty"`
	// CommentSeen is each session's CommentSeenBy, kept apart likewise.
	CommentSeen map[string]map[string]int64 `json:"commentSeen,omitempty"`
	Paddocks    []*model.Paddock            `json:"paddocks,omitempty"`
	// Walled are the folders of projects deleted while in a paddock other
	// than the default one: their files stay, and no Home of another
	// paddock may read them (see session/paddocks.go).
	Walled []string `json:"walled,omitempty"`
}

type Store struct {
	dir string

	// writeMu keeps writes of state.json in the order their contents were
	// taken.
	writeMu sync.Mutex

	mu        sync.Mutex
	projects  map[string]*model.Project
	sessions  map[string]*model.Session
	schedules map[string]*model.Schedule
	paddocks  map[string]*model.Paddock
	walled    []string
	settings  model.Settings
	timer     *time.Timer
	dirty     bool
	// failures counts the writes of state.json that failed in a row (the
	// changes stay pending and are tried again).
	failures int
	saveErr  error
	// closed: Close was called, and nothing is written any more.
	closed atomic.Bool

	logMu sync.Mutex

	// is holds issues and epics (issues.go).
	is issueStore
}

// errClosed is what writes after Close return.
var errClosed = errors.New("the store is closed")

// StateFile is the name of the file that holds projects, sessions,
// schedules and settings.
const StateFile = "state.json"

func Open(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "sessions"), filepath.Join(dir, "uploads"), filepath.Join(dir, "files"), filepath.Join(dir, "worktrees")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	s := &Store{dir: dir, projects: map[string]*model.Project{}, sessions: map[string]*model.Session{}, schedules: map[string]*model.Schedule{},
		paddocks: map[string]*model.Paddock{}}
	st, err := loadState(dir)
	if err != nil {
		return nil, err
	}
	for _, p := range st.Projects {
		s.projects[p.ID] = p
	}
	for _, x := range st.Sessions {
		s.sessions[x.ID] = x
	}
	for id, seen := range st.Seen {
		if x := s.sessions[id]; x != nil {
			x.SeenBy = seen
		}
	}
	for id, seen := range st.CommentSeen {
		if x := s.sessions[id]; x != nil {
			x.CommentSeenBy = seen
		}
	}
	for _, x := range st.Schedules {
		s.schedules[x.ID] = x
	}
	for _, x := range st.Paddocks {
		s.paddocks[x.ID] = x
	}
	s.walled = st.Walled
	if st.Settings != nil {
		s.settings = *st.Settings
	}
	if err := s.loadIssues(); err != nil {
		return nil, err
	}
	return s, nil
}

// loadState reads state.json. If it is missing, empty or unreadable while
// the data directory has sessions, it starts from the previous version
// (state.json.1) instead, keeping the broken file aside; without one it
// refuses to start: Collie would otherwise come up with no projects and
// overwrite what is left.
func loadState(dir string) (state, error) {
	path := filepath.Join(dir, StateFile)
	st, why, err := readState(path)
	if err != nil {
		return st, err
	}
	if why == "" {
		return st, nil
	}
	if why == "missing" && !hasSessions(dir) {
		return state{}, nil // a new data directory
	}
	prev := fsutil.PrevPath(path)
	st, prevWhy, err := readState(prev)
	if err == nil && prevWhy == "" {
		aside := ""
		if why != "missing" {
			aside = path + ".broken-" + time.Now().Format("20060102-150405")
			if err := os.Rename(path, aside); err != nil {
				return state{}, fmt.Errorf("%s is %s; keep it aside: %w", path, why, err)
			}
		}
		text := fmt.Sprintf("%s was %s, so Collie started from the previous version (%s)", path, why, prev)
		if aside != "" {
			text += "; the broken file is " + aside
		}
		ops.Emit(ops.Event{Kind: "state.restored", Level: ops.Error, Alert: true, Text: text,
			Attrs: map[string]any{"path": path, "problem": why, "from": prev}})
		return st, nil
	}
	if why == "empty" && !hasSessions(dir) {
		return state{}, nil // made but never written to (nothing was there yet)
	}
	return state{}, fmt.Errorf("%s is %s, and there is no usable previous version (%s). "+
		"Collie won't start: it would come up without projects and overwrite what is left. "+
		"Restore %s from a backup (see docs/operations.md; an update also leaves a copy in %s), "+
		"or, to really start over, move %s away",
		path, why, prev, StateFile, filepath.Join(dir, "update", "backup"), filepath.Join(dir, "sessions"))
}

// readState reads a state file; why says what is wrong with it ("missing",
// "empty", "unreadable: …"), "" if nothing is.
func readState(path string) (st state, why string, err error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return st, "missing", nil
	case err != nil:
		return st, "", err
	case len(bytes.TrimSpace(b)) == 0:
		return st, "empty", nil
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return state{}, "unreadable (" + err.Error() + ")", nil
	}
	return st, "", nil
}

// hasSessions reports whether the data directory holds any session's
// timeline: then it is in use, and an empty state is a loss, not a start.
func hasSessions(dir string) bool {
	ents, err := os.ReadDir(filepath.Join(dir, "sessions"))
	if err != nil {
		return false
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			return true
		}
	}
	return false
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) scheduleSave() {
	s.dirty = true
	if s.timer == nil && !s.closed.Load() {
		s.timer = time.AfterFunc(250*time.Millisecond, s.flushLater)
	}
}

func (s *Store) flushLater() { _ = s.Flush() }

// writeState writes state.json (tests make it fail).
var writeState = fsutil.WriteFileKeep

// retryDelay is how long to wait before trying a failed write again.
func retryDelay(failures int) time.Duration {
	d := time.Second << min(failures-1, 6)
	return min(d, time.Minute)
}

// SaveError is why the last write of state.json failed (nil if it worked):
// the changes since are only in memory until a write works.
func (s *Store) SaveError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveErr
}

// Flush writes state.json if there are pending changes. If that fails
// (a full disk, say), they stay pending and are tried again shortly.
func (s *Store) Flush() error {
	ierr := s.flushIssues()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return errors.Join(s.flush(), ierr)
}

// Close writes the pending changes and stops writing: it waits for a
// write under way, and after it nothing is saved or tried again (changes
// stay in memory) and timelines are no longer written to. Collie never
// closes its store; tests do, before their temporary directory is
// removed (see session.Manager.Close).
func (s *Store) Close() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.closed.Load() {
		return nil
	}
	err := errors.Join(s.flush(), s.flushIssues())
	s.is.mu.Lock()
	if s.is.timer != nil {
		s.is.timer.Stop()
		s.is.timer = nil
	}
	s.is.mu.Unlock()
	s.mu.Lock()
	s.closed.Store(true)
	if s.timer != nil {
		s.timer.Stop() // a try again after a failed write
		s.timer = nil
	}
	s.mu.Unlock()
	// Wait for an append to a timeline under way.
	s.logMu.Lock()
	s.logMu.Unlock()
	return err
}

// flush is Flush with s.writeMu held.
func (s *Store) flush() error {
	if s.closed.Load() {
		return errClosed
	}
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirty {
		s.mu.Unlock()
		return nil
	}
	s.dirty = false
	st := state{}
	if s.settings != (model.Settings{}) {
		c := s.settings
		st.Settings = &c
	}
	for _, p := range s.projects {
		// A failed clone stays failed after a restart, and one that was
		// running is marked failed then (session.NewManager).
		c := *p
		st.Projects = append(st.Projects, &c)
	}
	for _, x := range s.sessions {
		c := *x
		st.Sessions = append(st.Sessions, &c)
		if len(x.SeenBy) > 0 {
			if st.Seen == nil {
				st.Seen = map[string]map[string]int64{}
			}
			// Writers replace SeenBy rather than change it (see
			// UpdateSession), so the map can be marshaled unlocked.
			st.Seen[x.ID] = x.SeenBy
		}
		if len(x.CommentSeenBy) > 0 {
			if st.CommentSeen == nil {
				st.CommentSeen = map[string]map[string]int64{}
			}
			st.CommentSeen[x.ID] = x.CommentSeenBy
		}
	}
	for _, x := range s.schedules {
		c := cloneSchedule(x)
		st.Schedules = append(st.Schedules, &c)
	}
	for _, x := range s.paddocks {
		c := clonePaddock(x)
		st.Paddocks = append(st.Paddocks, &c)
	}
	st.Walled = slices.Clone(s.walled)
	s.mu.Unlock()
	sort.Slice(st.Paddocks, func(i, j int) bool { return st.Paddocks[i].CreatedAt < st.Paddocks[j].CreatedAt })
	sort.Slice(st.Projects, func(i, j int) bool { return st.Projects[i].CreatedAt < st.Projects[j].CreatedAt })
	sort.Slice(st.Sessions, func(i, j int) bool { return st.Sessions[i].CreatedAt < st.Sessions[j].CreatedAt })
	sort.Slice(st.Schedules, func(i, j int) bool { return st.Schedules[i].CreatedAt < st.Schedules[j].CreatedAt })
	b, err := json.MarshalIndent(st, "", " ")
	if err == nil {
		err = writeState(filepath.Join(s.dir, StateFile), b, 0o600)
	}
	s.saved(err)
	return err
}

// saved notes how a write of state.json went: after a failure the changes
// are pending again, and a write is tried again later.
func (s *Store) saved(err error) {
	path := filepath.Join(s.dir, StateFile)
	s.mu.Lock()
	failures := s.failures
	if err == nil {
		s.failures, s.saveErr = 0, nil
		s.mu.Unlock()
		if failures > 0 {
			ops.Emit(ops.Event{Kind: "state.saved", Text: fmt.Sprintf("Saved %s again after %d failed tries", path, failures),
				Attrs: map[string]any{"path": path, "failures": failures}})
		}
		return
	}
	if _, serr := os.Stat(s.dir); errors.Is(serr, fs.ErrNotExist) {
		// The data directory itself is gone (in tests, a temporary one
		// removed at their end): there is nowhere to save to.
		s.mu.Unlock()
		log.Printf("state: %s is gone; changes are not saved", s.dir)
		return
	}
	s.failures++
	failures = s.failures
	s.saveErr = err
	s.dirty = true
	delay := retryDelay(failures)
	switch {
	case s.closed.Load():
	case s.timer == nil:
		s.timer = time.AfterFunc(delay, s.flushLater)
	default:
		s.timer.Reset(delay)
	}
	s.mu.Unlock()
	if failures == 1 {
		ops.Emit(ops.Event{Kind: "state.save_failed", Level: ops.Error, Alert: true,
			Text:  fmt.Sprintf("Can't save %s: %v. Changes are kept in memory and saved once writing works again; if Collie stops before that, they are lost", path, err),
			Attrs: map[string]any{"path": path, "error": err.Error()}})
	} else {
		log.Printf("state: saving %s failed again (%d times, next try in %s): %v", path, failures, delay, err)
	}
}

// ---- settings ----

// Settings are the server-wide settings admins change in Collie.
func (s *Store) Settings() model.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

func (s *Store) UpdateSettings(fn func(*model.Settings)) model.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.settings)
	s.scheduleSave()
	return s.settings
}

// ---- projects ----

func (s *Store) Projects() []model.Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Project, 0, len(s.projects))
	for _, p := range s.projects {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (s *Store) Project(id string) (model.Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return model.Project{}, false
	}
	return *p, true
}

func (s *Store) PutProject(p model.Project) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects[p.ID] = &p
	s.scheduleSave()
}

func (s *Store) UpdateProject(id string, fn func(*model.Project)) (model.Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.projects[id]
	if !ok {
		return model.Project{}, false
	}
	fn(p)
	s.scheduleSave()
	return *p, true
}

func (s *Store) DeleteProject(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.projects, id)
	s.scheduleSave()
}

// ---- sessions ----

func (s *Store) Sessions() []model.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Session, 0, len(s.sessions))
	for _, x := range s.sessions {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

// EachSession calls fn with each session, under the store's lock (so fn
// must be quick, and must neither keep nor change the session): for
// counting without copying them all.
func (s *Store) EachSession(fn func(*model.Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.sessions {
		fn(x)
	}
}

func (s *Store) Session(id string) (model.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.sessions[id]
	if !ok {
		return model.Session{}, false
	}
	return *x, true
}

func (s *Store) PutSession(x model.Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[x.ID] = &x
	s.scheduleSave()
}

// UpdateSession changes a session in place. fn must replace SeenBy,
// CommentSeenBy (and the other maps and slices) rather than change them:
// the copies handed out earlier share them.
func (s *Store) UpdateSession(id string, fn func(*model.Session)) (model.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.sessions[id]
	if !ok {
		return model.Session{}, false
	}
	fn(x)
	s.scheduleSave()
	return *x, true
}

func (s *Store) DeleteSession(id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.scheduleSave()
	s.mu.Unlock()
	s.logMu.Lock()
	if path, err := s.logPath(id); err == nil {
		_ = os.Remove(path)
	}
	if path, err := s.commentsPath(id); err == nil {
		_ = os.Remove(path)
	}
	if path, err := s.reactionsPath(id); err == nil {
		_ = os.Remove(path)
	}
	s.logMu.Unlock()
}

// ---- schedules ----

// cloneSchedule copies a schedule with its own Runs (callers get copies
// they may keep while the store's one changes).
func cloneSchedule(x *model.Schedule) model.Schedule {
	c := *x
	c.Runs = append([]model.ScheduleRun(nil), x.Runs...)
	return c
}

func (s *Store) Schedules() []model.Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Schedule, 0, len(s.schedules))
	for _, x := range s.schedules {
		out = append(out, cloneSchedule(x))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt || out[i].CreatedAt == out[j].CreatedAt && out[i].ID < out[j].ID
	})
	return out
}

func (s *Store) Schedule(id string) (model.Schedule, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.schedules[id]
	if !ok {
		return model.Schedule{}, false
	}
	return cloneSchedule(x), true
}

func (s *Store) PutSchedule(x model.Schedule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := cloneSchedule(&x)
	s.schedules[x.ID] = &c
	s.scheduleSave()
}

// UpdateSchedule changes a schedule in place; fn reports whether it
// changed anything. It returns the schedule (zero if there is none) and
// whether it changed.
func (s *Store) UpdateSchedule(id string, fn func(*model.Schedule) bool) (model.Schedule, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.schedules[id]
	if !ok {
		return model.Schedule{}, false
	}
	changed := fn(x)
	if changed {
		s.scheduleSave()
	}
	return cloneSchedule(x), changed
}

func (s *Store) DeleteSchedule(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.schedules, id)
	s.scheduleSave()
}

// ---- paddocks ----

func clonePaddock(x *model.Paddock) model.Paddock {
	c := *x
	c.NetAllow = slices.Clone(x.NetAllow)
	c.GitHubOwners = slices.Clone(x.GitHubOwners)
	c.Secrets = slices.Clone(x.Secrets)
	return c
}

func (s *Store) Paddocks() []model.Paddock {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Paddock, 0, len(s.paddocks))
	for _, x := range s.paddocks {
		out = append(out, clonePaddock(x))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt < out[j].CreatedAt || out[i].CreatedAt == out[j].CreatedAt && out[i].ID < out[j].ID
	})
	return out
}

func (s *Store) Paddock(id string) (model.Paddock, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.paddocks[id]
	if !ok {
		return model.Paddock{}, false
	}
	return clonePaddock(x), true
}

func (s *Store) PutPaddock(x model.Paddock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := clonePaddock(&x)
	s.paddocks[x.ID] = &c
	s.scheduleSave()
}

func (s *Store) UpdatePaddock(id string, fn func(*model.Paddock)) (model.Paddock, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, ok := s.paddocks[id]
	if !ok {
		return model.Paddock{}, false
	}
	fn(x)
	s.scheduleSave()
	return clonePaddock(x), true
}

func (s *Store) DeletePaddock(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.paddocks, id)
	s.scheduleSave()
}

// Walled lists the folders of projects deleted while in a paddock other
// than the default one (see state.Walled).
func (s *Store) Walled() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.walled)
}

// SetWalled replaces that list.
func (s *Store) SetWalled(paths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(paths, s.walled) {
		return
	}
	s.walled = slices.Clone(paths)
	s.scheduleSave()
}

// ---- timelines ----

// sessionIDRe matches session ids (model.NewID), and nothing that could
// step out of the sessions folder.
var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var errBadSessionID = errors.New("invalid session id")

// LogPath is where a session's timeline is kept.
func (s *Store) LogPath(sid string) (string, error) { return s.logPath(sid) }

func (s *Store) logPath(sid string) (string, error) {
	if !sessionIDRe.MatchString(sid) {
		return "", errBadSessionID
	}
	return filepath.Join(s.dir, "sessions", sid+".jsonl"), nil
}

func (s *Store) AppendItem(sid string, it *model.Item) error {
	b, err := json.Marshal(it)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.closed.Load() {
		return errClosed
	}
	path, err := s.logPath(sid)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// LoadItems folds the timeline log: items keep the position of their first
// appearance and the content of their last.
func (s *Store) LoadItems(sid string) ([]*model.Item, int, error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	path, err := s.logPath(sid)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var items []*model.Item
	lines := 0
	idx := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		lines++
		var it model.Item
		if json.Unmarshal(sc.Bytes(), &it) != nil || it.ID == "" {
			continue
		}
		if i, ok := idx[it.ID]; ok {
			items[i] = &it
		} else {
			idx[it.ID] = len(items)
			items = append(items, &it)
		}
	}
	return items, lines, sc.Err()
}

// CompactItems rewrites the log with one line per item.
func (s *Store) CompactItems(sid string, items []*model.Item) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.closed.Load() {
		return errClosed
	}
	path, err := s.logPath(sid)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, it := range items {
		if err := enc.Encode(it); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- comments ----

// A session's comment threads are kept like its timeline: an append-only
// JSONL file, beside it, where the latest line of a thread wins.

func (s *Store) commentsPath(sid string) (string, error) {
	if !sessionIDRe.MatchString(sid) {
		return "", errBadSessionID
	}
	return filepath.Join(s.dir, "sessions", sid+".comments.jsonl"), nil
}

// AppendThread writes a thread as it is now (Deleted: it is gone).
func (s *Store) AppendThread(sid string, t *model.Thread) error {
	return s.appendSide(sid, s.commentsPath, t)
}

// appendSide adds a line to one of the logs kept beside a session's
// timeline.
func (s *Store) appendSide(sid string, pathOf func(string) (string, error), v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.closed.Load() {
		return errClosed
	}
	if _, ok := s.Session(sid); !ok {
		return errNoSession // deleted meanwhile: don't leave a file behind
	}
	path, err := pathOf(sid)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

var errNoSession = errors.New("no such session")

// LoadThreads folds a session's comment log into its threads, oldest
// first; lines counts the log's lines (to tell when to compact it).
func (s *Store) LoadThreads(sid string) (threads []*model.Thread, lines int, err error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	path, err := s.commentsPath(sid)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	idx := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 16<<20)
	for sc.Scan() {
		lines++
		var t model.Thread
		if json.Unmarshal(sc.Bytes(), &t) != nil || t.ID == "" {
			continue
		}
		if i, ok := idx[t.ID]; ok {
			threads[i] = &t
		} else {
			idx[t.ID] = len(threads)
			threads = append(threads, &t)
		}
	}
	out := threads[:0]
	for _, t := range threads {
		if !t.Deleted {
			out = append(out, t)
		}
	}
	return out, lines, sc.Err()
}

// CompactThreads rewrites a session's comment log with one line per
// thread.
func (s *Store) CompactThreads(sid string, threads []*model.Thread) error {
	return compactSide(s, sid, s.commentsPath, threads)
}

// compactSide rewrites one of the logs beside a session's timeline with
// the given lines.
func compactSide[T any](s *Store, sid string, pathOf func(string) (string, error), lines []T) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.closed.Load() {
		return errClosed
	}
	if _, ok := s.Session(sid); !ok {
		return errNoSession
	}
	path, err := pathOf(sid)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, v := range lines {
		if err := enc.Encode(v); err != nil {
			return err
		}
	}
	return fsutil.WriteFile(path, b.Bytes(), 0o600)
}

// ---- reactions ----

// The reactions to a session's timeline items are kept like its comments,
// in their own log, where the latest line of an item wins.

func (s *Store) reactionsPath(sid string) (string, error) {
	if !sessionIDRe.MatchString(sid) {
		return "", errBadSessionID
	}
	return filepath.Join(s.dir, "sessions", sid+".reactions.jsonl"), nil
}

// AppendReactions writes an item's reactions as they are now (none: it
// has none left).
func (s *Store) AppendReactions(sid string, r model.ItemReactions) error {
	return s.appendSide(sid, s.reactionsPath, r)
}

// LoadReactions folds a session's reactions log into each item's
// reactions; lines counts the log's lines.
func (s *Store) LoadReactions(sid string) (items map[string][]model.Reaction, lines int, err error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	path, err := s.reactionsPath(sid)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string][]model.Reaction{}, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	items = map[string][]model.Reaction{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<16), 16<<20)
	for sc.Scan() {
		lines++
		var r model.ItemReactions
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.Item == "" {
			continue
		}
		if len(r.Reactions) == 0 {
			delete(items, r.Item)
		} else {
			items[r.Item] = r.Reactions
		}
	}
	return items, lines, sc.Err()
}

// CompactReactions rewrites a session's reactions log with one line per
// item that has any.
func (s *Store) CompactReactions(sid string, items map[string][]model.Reaction) error {
	ids := slices.Sorted(maps.Keys(items))
	lines := make([]model.ItemReactions, 0, len(ids))
	for _, id := range ids {
		lines = append(lines, model.ItemReactions{Item: id, Reactions: items[id]})
	}
	return compactSide(s, sid, s.reactionsPath, lines)
}

func (s *Store) UploadsDir() string   { return filepath.Join(s.dir, "uploads") }
func (s *Store) FilesDir() string     { return filepath.Join(s.dir, "files") }
func (s *Store) WorktreesDir() string { return filepath.Join(s.dir, "worktrees") }
