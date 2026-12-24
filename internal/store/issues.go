package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

// IssuesFile holds issues and epics. It is kept apart from state.json,
// which is rewritten on every change to a session (several times a
// minute while agents work): issues change far less often, and their
// descriptions and histories would make each of those writes larger.
const IssuesFile = "issues.json"

type issueState struct {
	Issues []*model.Issue `json:"issues"`
	Epics  []*model.Epic  `json:"epics"`
	// Keys are the projects' issue keys (API in API-41), by project id;
	// Next the number each project's next issue gets.
	Keys map[string]string `json:"keys,omitempty"`
	Next map[string]int    `json:"next,omitempty"`
	// Landed is, by project id, the tip of the project's default branch
	// when Collie last looked at what came onto it (session
	// issue_commits.go).
	Landed map[string]string `json:"landed,omitempty"`
}

// issueStore is the part of the store that holds issues and epics, with
// its own lock and its own debounced write of IssuesFile.
type issueStore struct {
	writeMu sync.Mutex
	mu      sync.Mutex
	issues  map[string]*model.Issue
	epics   map[string]*model.Epic
	keys    map[string]string
	next    map[string]int
	landed  map[string]string
	dirty   bool
	timer   *time.Timer
	fails   int
	// lost: the file was unreadable when Collie started, so issues may be
	// missing (IssuesLost).
	lost bool
}

func (s *Store) loadIssues() error {
	is := &s.is
	is.issues, is.epics, is.keys, is.next, is.landed = map[string]*model.Issue{}, map[string]*model.Epic{}, map[string]string{}, map[string]int{}, map[string]string{}
	path := filepath.Join(s.dir, IssuesFile)
	st, err := readIssues(path)
	if err != nil {
		// Unreadable: start from the version before, and keep the broken
		// file for whoever wants to look at it (it would be overwritten).
		prev := fsutil.PrevPath(path)
		aside := fmt.Sprintf("%s.broken-%d", path, time.Now().Unix())
		_ = os.Rename(path, aside)
		st2, err2 := readIssues(prev)
		if err2 != nil {
			st2 = issueState{}
		}
		st = st2
		is.lost = true
		ops.Emit(ops.Event{Kind: "state.issues", Level: "error", Alert: true,
			Text:  fmt.Sprintf("%s was unreadable (%v); kept it as %s and started from %s", path, err, aside, map[bool]string{true: "the previous version", false: "no issues"}[err2 == nil]),
			Attrs: map[string]any{"path": path, "aside": aside}})
	}
	for _, x := range st.Issues {
		is.issues[x.ID] = x
	}
	for _, x := range st.Epics {
		is.epics[x.ID] = x
	}
	for k, v := range st.Keys {
		is.keys[k] = v
	}
	for k, v := range st.Next {
		is.next[k] = v
	}
	for k, v := range st.Landed {
		is.landed[k] = v
	}
	return nil
}

// readIssues reads an issues file; a missing one is empty.
func readIssues(path string) (issueState, error) {
	var st issueState
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return issueState{}, err
	}
	return st, nil
}

// saveIssues must be called with s.is.mu held.
func (s *Store) saveIssues() {
	s.is.dirty = true
	if s.is.timer == nil && !s.closed.Load() {
		s.is.timer = time.AfterFunc(300*time.Millisecond, func() { _ = s.flushIssues() })
	}
}

func (s *Store) flushIssues() error {
	s.is.writeMu.Lock()
	defer s.is.writeMu.Unlock()
	if s.closed.Load() {
		return errClosed
	}
	is := &s.is
	is.mu.Lock()
	if is.timer != nil {
		is.timer.Stop()
		is.timer = nil
	}
	if !is.dirty {
		is.mu.Unlock()
		return nil
	}
	is.dirty = false
	st := issueState{Issues: []*model.Issue{}, Epics: []*model.Epic{}, Keys: map[string]string{}, Next: map[string]int{}, Landed: map[string]string{}}
	for _, x := range is.issues {
		c := cloneIssue(x)
		st.Issues = append(st.Issues, &c)
	}
	for _, x := range is.epics {
		c := cloneEpic(x)
		st.Epics = append(st.Epics, &c)
	}
	for k, v := range is.keys {
		st.Keys[k] = v
	}
	for k, v := range is.next {
		st.Next[k] = v
	}
	for k, v := range is.landed {
		st.Landed[k] = v
	}
	is.mu.Unlock()
	sort.Slice(st.Issues, func(i, j int) bool { return st.Issues[i].CreatedAt < st.Issues[j].CreatedAt })
	sort.Slice(st.Epics, func(i, j int) bool { return st.Epics[i].CreatedAt < st.Epics[j].CreatedAt })
	b, err := json.MarshalIndent(st, "", " ")
	if err == nil {
		err = writeState(filepath.Join(s.dir, IssuesFile), b, 0o600)
	}
	is.mu.Lock()
	defer is.mu.Unlock()
	if err != nil {
		// The changes stay pending; try again later.
		is.fails++
		is.dirty = true
		if is.fails == 1 {
			log.Printf("store: write %s: %v", IssuesFile, err)
		}
		if is.timer == nil && !s.closed.Load() {
			is.timer = time.AfterFunc(retryDelay(is.fails), func() { _ = s.flushIssues() })
		}
		return err
	}
	is.fails = 0
	return nil
}

func cloneIssue(x *model.Issue) model.Issue {
	c := *x
	c.Labels = slices.Clone(x.Labels)
	c.BlockedBy = slices.Clone(x.BlockedBy)
	c.Checklist = slices.Clone(x.Checklist)
	c.Sessions = slices.Clone(x.Sessions)
	c.Events = slices.Clone(x.Events)
	return c
}

func cloneEpic(x *model.Epic) model.Epic {
	c := *x
	c.Projects = slices.Clone(x.Projects)
	c.Notes = slices.Clone(x.Notes)
	return c
}

// IssuesLost reports whether the issues file was unreadable at startup:
// issues it held may be missing, so what refers to them is kept.
func (s *Store) IssuesLost() bool {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	return s.is.lost
}

// Issues returns copies of every issue.
func (s *Store) Issues() []model.Issue {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	out := make([]model.Issue, 0, len(s.is.issues))
	for _, x := range s.is.issues {
		out = append(out, cloneIssue(x))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (s *Store) Issue(id string) (model.Issue, bool) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	x, ok := s.is.issues[id]
	if !ok {
		return model.Issue{}, false
	}
	return cloneIssue(x), true
}

// IssueByNumber finds a project's issue by its number.
func (s *Store) IssueByNumber(projectID string, n int) (model.Issue, bool) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	for _, x := range s.is.issues {
		if x.ProjectID == projectID && x.Number == n {
			return cloneIssue(x), true
		}
	}
	return model.Issue{}, false
}

// AddIssue stores a new issue, numbered as the project's next one.
func (s *Store) AddIssue(x model.Issue) model.Issue {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	n := max(s.is.next[x.ProjectID], 1)
	x.Number = n
	s.is.next[x.ProjectID] = n + 1
	c := cloneIssue(&x)
	s.is.issues[x.ID] = &c
	s.saveIssues()
	return cloneIssue(&c)
}

// UpdateIssue changes an issue in place; fn reports whether it changed
// anything.
func (s *Store) UpdateIssue(id string, fn func(*model.Issue) bool) (model.Issue, bool) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	x, ok := s.is.issues[id]
	if !ok {
		return model.Issue{}, false
	}
	c := cloneIssue(x)
	if !fn(&c) {
		return cloneIssue(x), false
	}
	s.is.issues[id] = &c
	s.saveIssues()
	return cloneIssue(&c), true
}

func (s *Store) DeleteIssue(id string) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	if _, ok := s.is.issues[id]; ok {
		delete(s.is.issues, id)
		s.saveIssues()
	}
}

// IssueKey is the project's issue key ("" if it has none yet).
func (s *Store) IssueKey(projectID string) string {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	return s.is.keys[projectID]
}

// IssueKeys returns every project's issue key, by project id.
func (s *Store) IssueKeys() map[string]string {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	out := make(map[string]string, len(s.is.keys))
	for k, v := range s.is.keys {
		out[k] = v
	}
	return out
}

// EnsureIssueKey gives the project a key, unless it has one: the first
// of want(0), want(1)… that no other project has.
func (s *Store) EnsureIssueKey(projectID string, want func(i int) string) string {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	if k := s.is.keys[projectID]; k != "" {
		return k
	}
	taken := map[string]bool{}
	for pid, k := range s.is.keys {
		if pid != projectID {
			taken[k] = true
		}
	}
	for i := 0; ; i++ {
		if k := want(i); !taken[k] {
			s.is.keys[projectID] = k
			s.saveIssues()
			return k
		}
	}
}

// LandedTip is the tip of the project's default branch when Collie last
// looked at what came onto it ("" if it never did).
func (s *Store) LandedTip(projectID string) string {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	return s.is.landed[projectID]
}

// SetLandedTip notes the tip of the project's default branch.
func (s *Store) SetLandedTip(projectID, tip string) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	if s.is.landed[projectID] != tip {
		s.is.landed[projectID] = tip
		s.saveIssues()
	}
}

// ErrIssueKeyTaken: another project has that issue key.
var ErrIssueKeyTaken = errors.New("another project has that issue key")

// SetIssueKey gives the project the key, unless another project has it.
func (s *Store) SetIssueKey(projectID, key string) error {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	for pid, k := range s.is.keys {
		if pid != projectID && k == key {
			return ErrIssueKeyTaken
		}
	}
	if s.is.keys[projectID] != key {
		s.is.keys[projectID] = key
		s.saveIssues()
	}
	return nil
}

// ForgetProjectIssues removes a project's issues and key; it returns the
// issues removed.
func (s *Store) ForgetProjectIssues(projectID string) []model.Issue {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	var out []model.Issue
	for id, x := range s.is.issues {
		if x.ProjectID == projectID {
			out = append(out, cloneIssue(x))
			delete(s.is.issues, id)
		}
	}
	_, hadKey := s.is.keys[projectID]
	delete(s.is.keys, projectID)
	delete(s.is.next, projectID)
	delete(s.is.landed, projectID)
	if len(out) > 0 || hadKey {
		s.saveIssues()
	}
	return out
}

// Epics returns copies of every epic.
func (s *Store) Epics() []model.Epic {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	out := make([]model.Epic, 0, len(s.is.epics))
	for _, x := range s.is.epics {
		out = append(out, cloneEpic(x))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (s *Store) Epic(id string) (model.Epic, bool) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	x, ok := s.is.epics[id]
	if !ok {
		return model.Epic{}, false
	}
	return cloneEpic(x), true
}

func (s *Store) PutEpic(x model.Epic) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	c := cloneEpic(&x)
	s.is.epics[x.ID] = &c
	s.saveIssues()
}

// UpdateEpic changes an epic in place; fn reports whether it changed
// anything.
func (s *Store) UpdateEpic(id string, fn func(*model.Epic) bool) (model.Epic, bool) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	x, ok := s.is.epics[id]
	if !ok {
		return model.Epic{}, false
	}
	c := cloneEpic(x)
	if !fn(&c) {
		return cloneEpic(x), false
	}
	s.is.epics[id] = &c
	s.saveIssues()
	return cloneEpic(&c), true
}

// UnlinkEpicProject removes a project from the epics linked to it; it
// returns the epics changed.
func (s *Store) UnlinkEpicProject(projectID string) []model.Epic {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	var out []model.Epic
	for id, x := range s.is.epics {
		if !slices.Contains(x.Projects, projectID) {
			continue
		}
		c := cloneEpic(x)
		c.Projects = slices.DeleteFunc(c.Projects, func(p string) bool { return p == projectID })
		if len(c.Projects) == 0 {
			c.Projects = nil
		}
		s.is.epics[id] = &c
		out = append(out, cloneEpic(&c))
	}
	if len(out) > 0 {
		s.saveIssues()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (s *Store) DeleteEpic(id string) {
	s.is.mu.Lock()
	defer s.is.mu.Unlock()
	if _, ok := s.is.epics[id]; ok {
		delete(s.is.epics, id)
		s.saveIssues()
	}
}
