package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
)

// Settings → Containers and storage: how much disk space each project, user
// and session takes, and what is left of deleted projects. Admins see names, owners and
// sizes, never what is in the files or what was said in a session.

// StorageReport is one scan of the disk space Collie's data takes.
type StorageReport struct {
	At   int64 `json:"at"`   // when the scan finished (unix ms)
	Took int64 `json:"took"` // ms

	Projects []ProjectStorage `json:"projects"`
	Users    []UserStorage    `json:"users"`
	// Sessions are the largest ones.
	Sessions []SessionStorage `json:"sessions"`
	// ArchivedWorktrees is what archived sessions' worktrees take, in
	// ArchivedCount sessions: their owners can remove them (see
	// worktrees.go).
	ArchivedWorktrees int64 `json:"archivedWorktrees"`
	ArchivedCount     int   `json:"archivedCount"`
	// Data is the data directory, by folder.
	Data   []NamedSize        `json:"data"`
	Podman *sandbox.PodmanUse `json:"podman,omitempty"`
	// Leftovers are folders of deleted projects (and Collie's data of
	// them) that nothing uses any more.
	Leftovers []Leftover `json:"leftovers"`
	// Partial lists folders that couldn't be read completely: their sizes
	// are too low.
	Partial []string `json:"partial,omitempty"`
}

type NamedSize struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// ProjectStorage: Files is the project's folder; Worktrees its sessions'
// worktrees; Homes the per-user home folders of its containers;
// Containers what its containers wrote outside those (Podman's storage);
// Nested the storage of Podman inside them.
type ProjectStorage struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Owner      string `json:"owner"` // a user's or a group's name
	Group      bool   `json:"group,omitempty"`
	Home       bool   `json:"home,omitempty"`
	Sessions   int    `json:"sessions"`
	Files      int64  `json:"files"`
	Worktrees  int64  `json:"worktrees"`
	Homes      int64  `json:"homes"`
	Containers int64  `json:"containers"`
	Nested     int64  `json:"nested"`
	Logs       int64  `json:"logs"` // its sessions' timelines and attachments
	Total      int64  `json:"total"`
}

// UserStorage is what a user's containers and sessions take (their
// personal projects' folders are under Projects).
type UserStorage struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Homes      int64  `json:"homes"`
	Containers int64  `json:"containers"`
	Nested     int64  `json:"nested"`
	Sessions   int64  `json:"sessions"` // worktrees, timelines and attachments of the sessions they started
	Profile    int64  `json:"profile"`  // settings, accounts, Home
	Total      int64  `json:"total"`
	// Archived is what the worktrees of their archived sessions take (part
	// of Sessions).
	Archived int64 `json:"archived"`
}

type SessionStorage struct {
	ID        string `json:"id"`
	Project   string `json:"project"`
	Owner     string `json:"owner"`
	Archived  bool   `json:"archived,omitempty"`
	Scheduled bool   `json:"scheduled,omitempty"`
	// WorktreeRemoved: its owner removed the worktree to free disk.
	WorktreeRemoved bool  `json:"worktreeRemoved,omitempty"`
	UpdatedAt       int64 `json:"updatedAt"`
	Worktree        int64 `json:"worktree"`
	Log             int64 `json:"log"`
	Attachments     int64 `json:"attachments"`
	Total           int64 `json:"total"`
}

// Leftover is a folder nothing in Collie uses: Kind "project" is a folder
// in an owner's projects folder that is no project's (one deleted from
// Collie, whose files stay), "data" Collie's own data of a deleted project
// or session.
type Leftover struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Owner   string `json:"owner,omitempty"` // "users/alice", "groups/team"
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

// maxSessionsListed bounds StorageReport.Sessions.
const maxSessionsListed = 50

// storageState is the latest scan and whether one is running.
type storageState struct {
	mu      sync.Mutex
	running bool
	last    *StorageReport
}

// StorageReport returns the latest scan (nil if none) and whether one is
// running.
func (m *Manager) StorageReport() (*StorageReport, bool) {
	m.storage.mu.Lock()
	defer m.storage.mu.Unlock()
	return m.storage.last, m.storage.running
}

// StartStorageScan scans in the background, unless a scan is running.
func (m *Manager) StartStorageScan() bool {
	m.storage.mu.Lock()
	if m.storage.running {
		m.storage.mu.Unlock()
		return false
	}
	m.storage.running = true
	m.storage.mu.Unlock()
	m.goBg(func() {
		r := m.scanStorage(context.Background())
		m.storage.mu.Lock()
		m.storage.running, m.storage.last = false, &r
		m.storage.mu.Unlock()
	})
	return true
}

func (m *Manager) ownerName(p model.Project) (string, bool) {
	if p.OwnerGroup != "" {
		if m.acc != nil {
			return m.acc.GroupName(p.OwnerGroup), true
		}
		return p.OwnerGroup, true
	}
	return m.loginName(p.OwnerUser), false
}

// loginName is a user's login name, or their id if they are gone.
func (m *Manager) loginName(uid string) string {
	if m.acc != nil {
		if n := m.acc.UserName(uid); n != "" {
			return n
		}
	}
	return uid
}

// scanStorage measures everything (it can take a while on big projects).
func (m *Manager) scanStorage(ctx context.Context) StorageReport {
	start := time.Now()
	var sz ops.Sizer
	data := m.st.Dir()
	// A folder a container wrote may have files Collie's user can't read;
	// Podman's user namespace can.
	size := func(path string) int64 {
		before := len(sz.Partial)
		n := sz.Size(path)
		if len(sz.Partial) > before && m.sb != nil && m.sb.Available() {
			if u, err := m.sb.SizeAsContainers(path); err == nil {
				sz.Partial = sz.Partial[:before]
				return u
			}
		}
		return n
	}
	rep := StorageReport{Projects: []ProjectStorage{}, Users: []UserStorage{}, Sessions: []SessionStorage{}, Data: []NamedSize{}, Leftovers: []Leftover{}}
	projects := m.st.Projects()
	sessions := m.st.Sessions()
	byProject := map[string]*ProjectStorage{}
	users := map[string]*UserStorage{}
	user := func(uid string) *UserStorage {
		if uid == "" {
			return nil
		}
		u := users[uid]
		if u == nil {
			u = &UserStorage{ID: uid, Name: m.loginName(uid)}
			users[uid] = u
		}
		return u
	}

	// Attachments, by the session that holds them.
	attach := map[string]int64{}
	if ents, err := os.ReadDir(m.st.UploadsDir()); err == nil {
		for _, e := range ents {
			if c, ok := m.uploadClaim(e.Name()); ok {
				if sid := claimOf(c); sid != "" {
					attach[sid] += sz.Size(filepath.Join(m.st.UploadsDir(), e.Name()))
				}
			}
		}
	}
	if ents, err := os.ReadDir(m.st.FilesDir()); err == nil {
		for _, e := range ents {
			if c, ok := m.fileClaim(e.Name()); ok {
				if sid := claimOf(c); sid != "" {
					attach[sid] += sz.Size(filepath.Join(m.st.FilesDir(), e.Name()))
				}
			}
		}
	}

	for _, p := range projects {
		owner, group := m.ownerName(p)
		ps := &ProjectStorage{ID: p.ID, Name: p.Name, Owner: owner, Group: group, Home: p.Home}
		if ctx.Err() == nil {
			ps.Files = size(p.Path)
		}
		byProject[p.ID] = ps
		if m.sb != nil {
			for _, uid := range subdirs(filepath.Join(data, "homes", p.ID)) {
				n := size(m.sb.HomeDir(p.ID, uid))
				ps.Homes += n
				if u := user(uid); u != nil {
					u.Homes += n
				}
			}
			for _, uid := range subdirs(filepath.Join(data, "nested", p.ID)) {
				n := size(m.sb.NestedStorage(p.ID, uid))
				ps.Nested += n
				if u := user(uid); u != nil {
					u.Nested += n
				}
			}
			ps.Homes += sz.Size(m.sb.MemoryDir(p.ID))
		}
	}

	knownWorktrees := map[string]bool{}
	for _, s := range sessions {
		ss := SessionStorage{ID: s.ID, Project: s.ProjectID, Owner: m.loginName(s.Owner), Archived: s.Archived,
			Scheduled: s.Schedule != "", UpdatedAt: s.UpdatedAt, Attachments: attach[s.ID], WorktreeRemoved: s.WorktreeRemoved}
		if path, err := m.st.LogPath(s.ID); err == nil {
			ss.Log = sz.Size(path)
		}
		if s.Worktree && within(s.Cwd, m.st.WorktreesDir()) && s.Cwd != m.st.WorktreesDir() {
			// The path, and the folder in its owner's folder of
			// worktrees it may lead to (sandbox/worktrees.go).
			real := s.Cwd
			if m.sb != nil {
				real = m.sb.RealWorktree(s.ProjectID, s.Owner, s.Cwd)
			}
			knownWorktrees[filepath.Clean(s.Cwd)] = true
			knownWorktrees[filepath.Clean(real)] = true
			if ctx.Err() == nil && !s.WorktreeRemoved {
				ss.Worktree = size(real)
			}
		}
		if s.Archived && ss.Worktree > 0 {
			rep.ArchivedWorktrees += ss.Worktree
			rep.ArchivedCount++
			if u := user(s.Owner); u != nil {
				u.Archived += ss.Worktree
			}
		}
		ss.Total = ss.Worktree + ss.Log + ss.Attachments
		if ps := byProject[s.ProjectID]; ps != nil {
			ps.Sessions++
			ps.Worktrees += ss.Worktree
			ps.Logs += ss.Log + ss.Attachments
			ss.Project = ps.Name
		}
		if u := user(s.Owner); u != nil {
			u.Sessions += ss.Total
		}
		rep.Sessions = append(rep.Sessions, ss)
	}

	if m.sb != nil && m.sb.Available() {
		dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		if pu, err := m.sb.DiskUse(dctx); err == nil {
			rep.Podman = &pu
			for key, n := range pu.ByContainer {
				pid, uid, _ := strings.Cut(key, "/")
				if ps := byProject[pid]; ps != nil {
					ps.Containers += n
				}
				if u := user(uid); u != nil {
					u.Containers += n
				}
			}
		}
		cancel()
	}
	for _, uid := range subdirs(filepath.Join(data, "users")) {
		user(uid)
	}
	for uid, u := range users {
		u.Profile = size(filepath.Join(data, "users", uid))
		u.Total = u.Homes + u.Containers + u.Nested + u.Sessions + u.Profile
	}
	for _, ps := range byProject {
		ps.Total = ps.Files + ps.Worktrees + ps.Homes + ps.Containers + ps.Nested + ps.Logs
		rep.Projects = append(rep.Projects, *ps)
	}
	for _, u := range users {
		rep.Users = append(rep.Users, *u)
	}
	sort.Slice(rep.Projects, func(i, j int) bool { return rep.Projects[i].Total > rep.Projects[j].Total })
	sort.Slice(rep.Users, func(i, j int) bool { return rep.Users[i].Total > rep.Users[j].Total })
	sort.Slice(rep.Sessions, func(i, j int) bool { return rep.Sessions[i].Total > rep.Sessions[j].Total })
	if len(rep.Sessions) > maxSessionsListed {
		rep.Sessions = rep.Sessions[:maxSessionsListed]
	}

	// The data directory, folder by folder.
	if ents, err := os.ReadDir(data); err == nil {
		var other int64
		for _, e := range ents {
			n := size(filepath.Join(data, e.Name()))
			if e.IsDir() {
				rep.Data = append(rep.Data, NamedSize{e.Name(), n})
			} else {
				other += n
			}
		}
		rep.Data = append(rep.Data, NamedSize{"", other})
		sort.Slice(rep.Data, func(i, j int) bool { return rep.Data[i].Size > rep.Data[j].Size })
	}

	for _, l := range m.leftovers(knownWorktrees) {
		l.Size = size(l.Path)
		rep.Leftovers = append(rep.Leftovers, l)
	}
	sort.Slice(rep.Leftovers, func(i, j int) bool { return rep.Leftovers[i].Size > rep.Leftovers[j].Size })
	rep.Partial = sz.Partial
	rep.At, rep.Took = time.Now().UnixMilli(), time.Since(start).Milliseconds()
	return rep
}

func subdirs(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

// leftovers lists what nothing in Collie uses: folders in the owners'
// projects folders that hold no project, and Collie's data of deleted
// projects and sessions. knownWorktrees are the sessions' worktrees (nil:
// work them out).
func (m *Manager) leftovers(knownWorktrees map[string]bool) []Leftover {
	projects := m.st.Projects()
	if knownWorktrees == nil {
		knownWorktrees = map[string]bool{}
		for _, s := range m.st.Sessions() {
			if s.Worktree {
				knownWorktrees[filepath.Clean(s.Cwd)] = true
			}
		}
	}
	used := func(path string) bool {
		for _, p := range projects {
			if within(path, p.Path) || within(p.Path, path) {
				return true
			}
		}
		return false
	}
	var out []Leftover
	add := func(path, kind, owner string) {
		fi, err := os.Lstat(path)
		if err != nil {
			return
		}
		out = append(out, Leftover{Path: path, Kind: kind, Owner: owner, ModTime: fi.ModTime().UnixMilli()})
	}
	for _, base := range []string{"users", "groups"} {
		for _, owner := range subdirs(filepath.Join(m.cfg.ProjectRoot, base)) {
			root := filepath.Join(m.cfg.ProjectRoot, base, owner)
			if used(root) && !hasProjectInside(projects, root) {
				continue // the owner's folder is itself (in) a project
			}
			ents, _ := os.ReadDir(root)
			for _, e := range ents {
				if e.Name() == ownerMarker {
					continue
				}
				path := filepath.Join(root, e.Name())
				if !used(path) {
					add(path, "project", base+"/"+owner)
				}
			}
		}
	}
	known := map[string]bool{}
	for _, p := range projects {
		known[p.ID] = true
	}
	// A worktree in use is in path, or is path.
	holdsWorktree := func(path string) bool {
		for wt := range knownWorktrees {
			if within(wt, path) {
				return true
			}
		}
		return false
	}
	data := m.st.Dir()
	for _, d := range []string{"homes", "nested", "projmem", "worktrees"} {
		// Only the folders named for projects (nested/ also holds files
		// all containers share).
		for _, pid := range subdirs(filepath.Join(data, d)) {
			path := filepath.Join(data, d, pid)
			// A known project's worktree folder holds its live worktrees:
			// what else is in it is looked at below.
			if !dataIDRe.MatchString(pid) || holdsWorktree(path) && (d != "worktrees" || !known[pid]) {
				continue
			}
			if !known[pid] {
				add(path, "data", "")
				continue
			}
			if d != "worktrees" {
				continue
			}
			for _, sid := range subdirs(path) {
				if wt := filepath.Join(path, sid); dataIDRe.MatchString(sid) && !holdsWorktree(wt) {
					add(wt, "data", "")
				}
			}
			members := filepath.Join(path, sandbox.MembersDir)
			for _, uid := range subdirs(members) {
				for _, sid := range subdirs(filepath.Join(members, uid)) {
					if wt := filepath.Join(members, uid, sid); dataIDRe.MatchString(sid) && !holdsWorktree(wt) {
						add(wt, "data", "")
					}
				}
			}
		}
	}
	return out
}

// dataIDRe matches the ids Collie names folders by (model.NewID).
var dataIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

func hasProjectInside(projects []model.Project, dir string) bool {
	for _, p := range projects {
		if p.Path != dir && within(p.Path, dir) {
			return true
		}
	}
	return false
}

var errNotLeftover = errors.New("that is not a leftover folder (any more): scan again")

// DeleteLeftover deletes a folder Leftovers lists now, with everything in
// it. confirm must be its name, as typed by the admin.
func (m *Manager) DeleteLeftover(a Actor, path, confirm string) error {
	if !a.Admin {
		return ErrForbidden
	}
	// Only a folder found on the server now is deleted, by the name the
	// server found it under: the request only picks one of them.
	asked := filepath.Clean(path)
	var found Leftover
	for _, l := range m.leftovers(nil) {
		if l.Path == asked {
			found = l
			break
		}
	}
	target := found.Path
	if target == "" {
		return errNotLeftover
	}
	if strings.TrimSpace(confirm) != filepath.Base(target) {
		return fmt.Errorf("type the folder's name (%s) to delete it", filepath.Base(target))
	}
	var err error
	if m.sb != nil {
		err = m.sb.RemoveAll(target)
	} else {
		err = os.RemoveAll(target)
	}
	attrs := map[string]any{"path": target, "kind": found.Kind}
	if err != nil {
		ops.Emit(ops.Event{Kind: "storage.leftover_delete_failed", Level: ops.Warn, Actor: a.ID, Attrs: attrs,
			Text: fmt.Sprintf("Deleting the leftover folder %s failed: %v", target, err)})
		return err
	}
	if found.Kind == "data" && filepath.Base(filepath.Dir(filepath.Dir(target))) == "worktrees" {
		m.markPrune(filepath.Base(filepath.Dir(target)), target)
	} else if pdir := filepath.Dir(filepath.Dir(filepath.Dir(target))); found.Kind == "data" &&
		filepath.Base(filepath.Dir(filepath.Dir(target))) == sandbox.MembersDir && filepath.Base(filepath.Dir(pdir)) == "worktrees" {
		// A member's: git knows it by its path in the project's folder.
		m.markPrune(filepath.Base(pdir), filepath.Join(pdir, filepath.Base(target)))
	}
	ops.Emit(ops.Event{Kind: "storage.leftover_deleted", Actor: a.ID, Attrs: attrs,
		Text: fmt.Sprintf("Deleted the leftover folder %s", target)})
	m.storage.mu.Lock()
	if r := m.storage.last; r != nil {
		c := *r
		c.Leftovers = nil
		for _, l := range r.Leftovers {
			if l.Path != target {
				c.Leftovers = append(c.Leftovers, l)
			}
		}
		m.storage.last = &c
	}
	m.storage.mu.Unlock()
	return nil
}
