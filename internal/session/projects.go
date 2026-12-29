package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/egress"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

type CreateProjectReq struct {
	Kind    string `json:"kind"` // empty | clone | existing
	Name    string `json:"name"`
	URL     string `json:"url"`
	Path    string `json:"path"`
	Git     *bool  `json:"git"`     // for "empty": run git init (default true)
	Runtime string `json:"runtime"` // container | host ("" = container when available)
	Group   string `json:"group"`   // owning group id ("" = personal)
	// GitHub is the creator's GitHub connection for the project (and its
	// clone): a connection's id, "none", or "" for their default.
	GitHub string `json:"github"`
	// Paddock is the paddock it goes into: one of its owner's (a group's,
	// for a group's project), "" the default one.
	Paddock string `json:"paddock"`
	// Fresh: the server checked the passkey for this request (moveCheck),
	// which a clone into a paddock from a host its allowlist hasn't needs
	// (the host goes on the project's allowlist: ErrFreshWiden).
	Fresh bool `json:"-"`
}

// errNotInOwnerRoot: new folders are only ever created inside the owner's.
var errNotInOwnerRoot = errors.New("new projects go inside their owner's folder")

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func (m *Manager) expand(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") || p == "~" {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(m.cfg.ProjectRoot, p)
	}
	return filepath.Clean(p)
}

// ownerNameRe matches the user and group names that name owners' folders:
// one folder name, which can't step out of (or alias) the folder it's in.
var ownerNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)

// OwnerRoot is where new projects of a user / group are created. Users and
// groups live in separate subtrees so a name can never alias another
// owner's folder.
func (m *Manager) OwnerRoot(a Actor, groupID string) (string, error) {
	base, name := filepath.Join(m.cfg.ProjectRoot, "users"), a.Name
	if groupID != "" && m.acc != nil {
		base, name = filepath.Join(m.cfg.ProjectRoot, "groups"), m.acc.GroupName(groupID)
	}
	if !ownerNameRe.MatchString(name) {
		return "", fmt.Errorf("%q can't name a folder", name)
	}
	return filepath.Join(base, name), nil
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// DefaultRuntime is the runtime of a new project that doesn't choose one:
// isolated where podman is available, the host otherwise.
func (m *Manager) DefaultRuntime() string {
	if m.sb != nil && m.sb.Available() {
		return "container"
	}
	return "host"
}

// RuntimeFor is the runtime a project created with req gets.
func (m *Manager) RuntimeFor(a Actor, req CreateProjectReq) string {
	switch {
	case !a.Admin:
		return "container"
	case req.Runtime == "":
		return m.DefaultRuntime()
	}
	return req.Runtime
}

// remoteURL checks that an admin's clone URL names a remote repository:
// https://, http://, ssh:// or git://, or scp-like user@host:path. Git
// would take anything else as a path on the server (relative ones too,
// such as another user's project), or run a transport helper (ext::).
func remoteURL(raw string) bool {
	for _, c := range raw {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	if scpURLRe.MatchString(raw) {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "https", "http", "ssh", "git":
	default:
		return false
	}
	host := u.Hostname()
	return host != "" && !strings.HasPrefix(host, "-") && !strings.HasPrefix(u.User.Username(), "-") && u.Opaque == ""
}

// scpURLRe is git's scp-like syntax with a user: user@host:path.
var scpURLRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^:]+$`)

func (m *Manager) CreateProject(a Actor, req CreateProjectReq) (model.Project, error) {
	if req.Group != "" && m.role(req.Group, a.ID) == "" {
		return model.Project{}, ErrNotFound
	}
	if !a.Admin {
		// Members only get isolated projects inside their own folder.
		if req.Kind == "existing" {
			return model.Project{}, errors.New("only admins can add existing folders")
		}
		if req.Runtime == "host" {
			return model.Project{}, errors.New("only admins can run agents directly on the server")
		}
	}
	if err := m.checkGitHub(a.ID, req.GitHub); err != nil {
		return model.Project{}, err
	}
	// Decided first, so that every check below (and the caller's passkey
	// check) sees the runtime the project really gets.
	req.Runtime = m.RuntimeFor(a, req)
	root, err := m.OwnerRoot(a, req.Group)
	if err != nil {
		return model.Project{}, err
	}
	// Also where there is no podman: then a group project can't be made.
	if req.Group != "" && req.Runtime == "host" {
		return model.Project{}, errors.New("group projects always run isolated")
	}
	name := strings.TrimSpace(req.Name)
	pd, err := m.newProjectPaddock(a, req)
	if err != nil {
		return model.Project{}, err
	}
	if pd.ID != "" && req.Runtime != "container" {
		return model.Project{}, errPaddockHostRun
	}
	var path string
	switch req.Kind {
	case "existing":
		if strings.TrimSpace(req.Path) == "" {
			return model.Project{}, errors.New("path is required")
		}
		path = m.expand(req.Path)
		st, err := os.Stat(path)
		if err != nil || !st.IsDir() {
			return model.Project{}, fmt.Errorf("%s is not a directory", path)
		}
		if name == "" {
			name = filepath.Base(path)
		}
	case "clone":
		if err := m.diskFull(); err != nil {
			return model.Project{}, err
		}
		url := strings.TrimSpace(req.URL)
		if err := checkCloneURL(url, req.Runtime != "host"); err != nil {
			return model.Project{}, err
		}
		if !a.Admin && (m.sb == nil || !m.sb.Available()) {
			return model.Project{}, errors.New("cloning needs the isolated runtime (podman) on the server")
		}
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(strings.TrimRight(url, "/")), ".git")
			if i := strings.LastIndex(name, ":"); i >= 0 {
				name = name[i+1:]
			}
		}
		if !nameRe.MatchString(name) {
			return model.Project{}, errors.New("invalid project name (letters, digits, . _ -)")
		}
		path = filepath.Join(root, name)
		if err := m.checkFree(path); err != nil {
			return model.Project{}, err
		}
	default:
		if !nameRe.MatchString(name) {
			return model.Project{}, errors.New("invalid project name (letters, digits, . _ -)")
		}
		path = filepath.Join(root, name)
		if err := m.checkFree(path); err != nil {
			return model.Project{}, err
		}
	}
	// A project must not contain, or sit inside, another project: its
	// containers would expose the other project's files.
	for _, p := range m.st.Projects() {
		if within(path, p.Path) || within(p.Path, path) {
			return model.Project{}, fmt.Errorf("%s overlaps an existing project", path)
		}
	}
	if within(m.cfg.ProjectRoot, path) || path == filepath.Join(m.cfg.ProjectRoot, "groups") || path == filepath.Join(m.cfg.ProjectRoot, "users") {
		return model.Project{}, errors.New("that folder holds other people's projects")
	}
	// As it will be, for the build's policy: before anything is made.
	want := model.Project{Name: name, Path: path, OwnerUser: a.ID, Runtime: req.Runtime, Paddock: pd.ID}
	if pd.ID != "" {
		// In a paddock it starts on the paddock's allowlist.
		cloneURL := ""
		if req.Kind == "clone" {
			cloneURL = req.URL
		}
		want.Network, want.NetAllow = model.NetAllowlist, paddockNet(pd, cloneURL)
		// The host it is cloned from goes on its list: letting more out
		// than the paddock's hosts, as adding one later does. In a
		// group's paddock only its owners let more out (as only they
		// change the paddock's hosts and its projects' networks): a
		// member clones from a host the paddock lists, and gets nothing
		// it doesn't list (no api.github.com unless it does).
		if slices.ContainsFunc(want.NetAllow, func(h string) bool { return !slices.Contains(pd.NetAllow, h) }) {
			if pd.OwnerGroup != "" && !m.PaddockManageable(a.ID, pd) {
				if entry, host, port, ok := cloneHost(cloneURL); ok && !egress.Allowed(pd.NetAllow, host, port) {
					return model.Project{}, errCloneHostOwners(pd, entry)
				}
				want.NetAllow = slices.Clone(pd.NetAllow)
			} else if !req.Fresh {
				return model.Project{}, ErrFreshWiden
			}
		}
	}
	if req.Group != "" {
		want.OwnerUser, want.OwnerGroup = "", req.Group
	}
	if err := m.policy(a, PaddockChange{Op: "new", Paddock: pd, Project: want, To: pd.ID}); err != nil {
		return model.Project{}, err
	}
	_, err = os.Lstat(root)
	fresh := errors.Is(err, fs.ErrNotExist)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return model.Project{}, err
	}
	if fresh {
		// Made for this owner: their Home may mount it whole.
		owner := "user:" + a.ID
		if req.Group != "" {
			owner = "group:" + req.Group
		}
		_ = markOwner(ownerFolder{root, owner})
	}
	p := model.Project{ID: model.NewID(), Name: name, Path: path, CreatedAt: model.NowMs(), CreatedBy: a.ID}
	if req.Group != "" {
		p.OwnerGroup = req.Group
	} else {
		p.OwnerUser = a.ID
	}
	if pd.ID != "" {
		p.Paddock, p.PaddockAt = pd.ID, p.CreatedAt
		p.Network, p.NetAllow = want.Network, want.NetAllow
	}
	switch req.Runtime {
	case "host":
		p.Runtime = "host"
	case "container":
		if m.sb == nil || !m.sb.Available() {
			return model.Project{}, errors.New("isolated projects need podman on the server")
		}
		p.Runtime = "container"
	default:
		return model.Project{}, fmt.Errorf("unknown runtime %q", req.Runtime)
	}
	// Before the clone, which runs with it.
	if err := m.chooseGitHub(a.ID, p.ID, req.GitHub); err != nil {
		return model.Project{}, err
	}
	switch req.Kind {
	case "existing":
		p.Git = isRepo(p)
	case "clone":
		// Into an empty folder made here: an isolated project's container
		// mounts it, and it stays when the clone fails.
		if !strings.HasPrefix(path, root+string(filepath.Separator)) {
			return model.Project{}, errNotInOwnerRoot
		}
		if err := cloneFolder(path); err != nil {
			return model.Project{}, err
		}
		p.Status, p.CloneURL = model.ProjectCloning, redactURL(strings.TrimSpace(req.URL))
	default:
		if !strings.HasPrefix(path, root+string(filepath.Separator)) {
			return model.Project{}, errNotInOwnerRoot
		}
		if err := os.MkdirAll(path, 0o755); err != nil {
			return model.Project{}, err
		}
		if req.Git == nil || *req.Git {
			if err := gitutil.Init(path); err != nil {
				return model.Project{}, err
			}
			p.Git = true
		}
	}
	m.st.PutProject(p)
	m.pushProject(p)
	if p.Paddock != "" {
		m.noteProjectOwners(p.ID, a.ID)
		// Its folder may lie in one a Home of another paddock mounts
		// whole (its owner's): that Home stops before anything is cloned
		// or written into it.
		m.enforceHomes()
	}
	if req.Kind == "existing" {
		// It may lie in a folder some Home mounts whole, for people who
		// don't see it (see homeFolderOK).
		m.goBg(m.EnforceAccess)
	}
	m.goBg(func() { m.homeMountsChanged(p) })
	if req.Kind == "clone" {
		// Started once the project is stored, which records the outcome.
		m.startClone(p.ID, a.ID, strings.TrimSpace(req.URL))
	}
	kind := req.Kind
	if kind == "" {
		kind = "empty"
	}
	d := map[string]any{"kind": kind, "runtime": p.Runtime}
	if p.Paddock != "" {
		d["paddock"], d["paddockName"] = p.Paddock, pd.Name
		d["network"], d["hosts"] = p.Network, p.NetAllow
	}
	m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectCreate, Detail: d}))
	if p.Paddock != "" && req.GitHub != "" {
		m.record(a, audit.Entry{Action: audit.ProjectGitHub, Scope: audit.ScopePersonal, User: a.ID, Target: "project:" + p.ID,
			Detail: map[string]any{"conn": req.GitHub, "paddock": p.Paddock}})
	}
	return p, nil
}

// newProjectPaddock is the paddock a new project goes into (zero for the
// default one): one of its owner's, where paddocks hold. Whoever may make
// the project may put it behind a wall; moving it later is for those who
// manage it.
func (m *Manager) newProjectPaddock(a Actor, req CreateProjectReq) (model.Paddock, error) {
	id := strings.TrimSpace(req.Paddock)
	if id == "" {
		return model.Paddock{}, nil
	}
	pd, err := m.visiblePaddock(a.ID, id)
	if err != nil {
		return pd, fmt.Errorf("no paddock %q", id)
	}
	if pd.OwnerUser != "" && (req.Group != "" || pd.OwnerUser != a.ID) || pd.OwnerGroup != "" && pd.OwnerGroup != req.Group {
		return pd, errPaddockOwner
	}
	if err := m.paddocksReady(); err != nil {
		return pd, err
	}
	if m.hostHome(req.Group, a.ID) {
		return pd, errors.New(errHostHome)
	}
	return pd, nil
}

// checkFree refuses a new project's folder that exists. One no project
// uses is most likely what a deleted project left: an admin can delete it.
func (m *Manager) checkFree(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return nil
	}
	for _, p := range m.st.Projects() {
		if within(path, p.Path) || within(p.Path, path) {
			return fmt.Errorf("%s already exists", path)
		}
	}
	return fmt.Errorf("%s already exists: the files of a deleted project stay on the server. Pick another name, or ask an admin to delete the folder (Settings → Containers and storage → What takes the space)", path)
}

// DeleteProject unregisters the project and deletes its sessions. Files on
// disk are left untouched (except collie-created worktrees).
func (m *Manager) DeleteProject(a Actor, id string) error {
	p, err := m.visibleProject(a.ID, id)
	if err != nil {
		return err
	}
	if p.Home {
		return errHomeFixed
	}
	if !m.ProjectManageable(a.ID, p) {
		return ErrForbidden
	}
	m.deleteProject(id)
	m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectDelete}))
	return nil
}

func (m *Manager) deleteProject(id string) {
	p, had := m.st.Project(id)
	if had {
		m.noteWalled(p) // its files stay: keep them from the default Home
	}
	defer func() {
		if had && !p.Home && p.Paddock != "" {
			m.noteOwners(p.Paddock, nil)
		}
	}()
	_ = m.stopProject(id, "", true, "", "")
	for _, s := range m.st.Sessions() {
		if s.ProjectID == id {
			_ = m.deleteSession(s.ID, true)
		}
	}
	if m.sb != nil {
		m.sb.Remove(id)
		// Only what is empty: the members' folders of worktrees, then
		// the project's.
		members := filepath.Join(m.sb.WorktreeRoot(id), sandbox.MembersDir)
		for _, u := range subdirs(members) {
			_ = os.Remove(filepath.Join(members, u))
		}
		_ = os.Remove(members)
		_ = os.Remove(m.sb.WorktreeRoot(id))
	}
	m.closeToolSockets(id)
	m.deleteSchedulesWhere(func(sc model.Schedule) bool { return sc.ProjectID == id })
	m.forgetProjectIssues(id)
	if m.issuesElsewhere != nil {
		m.issuesElsewhere.ProjectGone(id)
	}
	m.st.DeleteProject(id)
	if had && p.Home {
		// A held Home's workspace (paddock_leave.go). Not by p.Left: a
		// hold may have set it since p was read.
		_ = fsutil.RemoveAll(m.heldDir(id))
	}
	m.pushProjectDeleted(id)
}

func (m *Manager) ProjectChanges(a Actor, id string) (*gitutil.Changes, error) {
	p, err := m.visibleProject(a.ID, id)
	if err != nil {
		return nil, err
	}
	ch, err := m.git(p, a.ID, true).Diff(p.Path, gitutil.DiffOpts{})
	if err == nil && ch.Repo != p.Git {
		np, _ := m.st.UpdateProject(id, func(x *model.Project) { x.Git = ch.Repo })
		m.pushProject(np)
	}
	return ch, err
}

// SuggestDirs lists directories under the project root that are not yet
// registered as projects (admins only: members cannot add folders).
func (m *Manager) SuggestDirs(a Actor) []string {
	out := []string{}
	if !a.Admin {
		return out
	}
	entries, err := os.ReadDir(m.cfg.ProjectRoot)
	if err != nil {
		return out
	}
	known := map[string]bool{}
	for _, p := range m.st.Projects() {
		known[p.Path] = true
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "groups" || e.Name() == "users" {
			continue
		}
		full := filepath.Join(m.cfg.ProjectRoot, e.Name())
		if !known[full] {
			out = append(out, full)
		}
	}
	sort.Strings(out)
	return out
}

type PatchProjectReq struct {
	Name    *string `json:"name"`
	Runtime *string `json:"runtime"`
	Memory  *string `json:"memory"`
	CPUs    *string `json:"cpus"`
	Pids    *int    `json:"pids"`
	Nested  *bool   `json:"nested"` // allow Podman inside the containers
	GPU     *string `json:"gpu"`    // a CDI device of the server's for the containers ("" none)
	// What the containers can connect to (the project's managers decide):
	// "" the internet, "allowlist" only NetAllow's hosts.
	Network  *string   `json:"network"`
	NetAllow *[]string `json:"netAllow"`
	Image    *string   `json:"image"` // agent image (the project's managers pick it)
	// CheckCommand checks sessions' committed work (checks.go); the
	// project's managers set it.
	CheckCommand *string `json:"checkCommand"`
	// Was is what the page had when the user began to change it, of what
	// the request changes: anything else there now was saved meanwhile, on
	// another device or by another owner (ErrProjectChanged).
	Was *ProjectWas `json:"was"`
	// Fresh: the server checked the passkey for this request (moveCheck),
	// which letting more out of a project in a paddock needs (its
	// network on the whole internet, a host its allowlist hadn't:
	// ErrFreshWiden).
	Fresh bool `json:"-"`
}

// ProjectWas is some of a project's settings as a page had them (see
// PatchProjectReq.Was).
type ProjectWas struct {
	Runtime      *string   `json:"runtime"`
	Memory       *string   `json:"memory"`
	CPUs         *string   `json:"cpus"`
	Pids         *int      `json:"pids"`
	Nested       *bool     `json:"nested"`
	GPU          *string   `json:"gpu"`
	Network      *string   `json:"network"`
	NetAllow     *[]string `json:"netAllow"`
	Image        *string   `json:"image"`
	CheckCommand *string   `json:"checkCommand"`
}

// ErrProjectChanged: what the user changed isn't any more what they changed
// it from. Nothing is saved.
var ErrProjectChanged = errors.New("this was changed on another device meanwhile")

// overwrites reports whether the request would take the place of something
// in p that its page hadn't seen. What is there already as it is to be is
// no loss.
func (req PatchProjectReq) overwrites(p model.Project) bool {
	w := req.Was
	if w == nil {
		return false
	}
	place := func(isolated bool) string {
		if isolated {
			return "container"
		}
		return "host"
	}
	text := func(was, to *string, now string) bool {
		return was != nil && strings.TrimSpace(*was) != now && !(to != nil && strings.TrimSpace(*to) == now)
	}
	return text(w.Runtime, req.Runtime, place(p.Isolated())) ||
		text(w.Memory, req.Memory, p.Memory) ||
		text(w.CPUs, req.CPUs, p.CPUs) ||
		text(w.GPU, req.GPU, p.GPU) ||
		text(w.Network, req.Network, p.Network) ||
		text(w.Image, req.Image, p.Image) ||
		text(w.CheckCommand, req.CheckCommand, p.CheckCommand) ||
		w.Pids != nil && *w.Pids != p.Pids && !(req.Pids != nil && *req.Pids == p.Pids) ||
		w.Nested != nil && *w.Nested != p.Nested && !(req.Nested != nil && *req.Nested == p.Nested) ||
		w.NetAllow != nil && !slices.Equal(*w.NetAllow, p.NetAllow) && !(req.NetAllow != nil && slices.Equal(*req.NetAllow, p.NetAllow))
}

var limitRe = regexp.MustCompile(`^(|[0-9]+(\.[0-9]+)?[kmgKMG]?)$`)

// PatchProject changes a project's settings. Where and with which limits
// agents run is an admin decision. Moving the project or changing its
// network stops its agents (they resume in the new environment on the
// next message); its limits, image and containers inside apply to each
// container once nothing is at work in it. Of a Home, only its limits and
// its GPU change here, its user's own.
func (m *Manager) PatchProject(a Actor, id string, req PatchProjectReq) (model.Project, error) {
	if req.Runtime != nil && *req.Runtime != "container" || req.Network != nil || req.NetAllow != nil {
		// Not while it moves into a paddock, where it mustn't run on the
		// server, and where what its network lets out is checked as of
		// the paddock it is in (MoveToPaddock holds paddockMu and sets its
		// network).
		m.paddockMu.Lock()
		defer m.paddockMu.Unlock()
	}
	p, err := m.visibleProject(a.ID, id)
	if err != nil {
		return p, err
	}
	if p.Home && (req.Name != nil || req.Runtime != nil || req.Nested != nil || req.Network != nil || req.NetAllow != nil || req.Image != nil) {
		return p, errHomeFixed
	}
	if p.Home && req.CheckCommand != nil {
		return p, errors.New("Home has no checks")
	}
	if !m.ProjectManageable(a.ID, p) {
		return p, ErrForbidden
	}
	// A Home is only its user's to see, so what an admin gave their own Home
	// is theirs to take away also once they are no admin any more: nobody
	// else could.
	homeGPUOff := p.Home && req.GPU != nil && strings.TrimSpace(*req.GPU) == ""
	envReq := req.Runtime != nil || req.Memory != nil || req.CPUs != nil || req.Pids != nil || req.Nested != nil || req.GPU != nil && !homeGPUOff
	if envReq && !a.Admin {
		return p, errors.New("only admins can change where agents run and their limits")
	}
	if req.overwrites(p) {
		return p, ErrProjectChanged
	}
	runtime, nested := p.Runtime, p.Nested
	if req.Runtime != nil {
		runtime = *req.Runtime
	}
	if runtime != "container" && runtime != p.Runtime && m.PaddockOf(p) != "" {
		return p, errPaddockHostRun
	}
	if req.Nested != nil {
		nested = *req.Nested
	} else if runtime != "container" {
		nested = false // moving to the host drops it
	}
	if nested && runtime != "container" {
		return p, errors.New("containers inside are only for isolated projects")
	}
	gpu := p.GPU
	if req.GPU != nil {
		gpu = strings.TrimSpace(*req.GPU)
		if gpu != "" && gpu != p.GPU && !sandbox.HasGPU(gpu) {
			return p, fmt.Errorf("no GPU %q on this server", gpu)
		}
	} else if runtime != "container" {
		gpu = "" // moving to the host drops it
	}
	if gpu != "" && runtime != "container" {
		return p, errors.New("GPUs are for isolated projects")
	}
	network, netAllow := p.Network, p.NetAllow
	if req.Network != nil {
		network = *req.Network
	} else if runtime != "container" {
		network = "" // a host-run agent has the server's network
	}
	if network != "" && network != model.NetAllowlist {
		return p, fmt.Errorf("unknown network setting %q", network)
	}
	if network != "" && runtime != "container" {
		return p, errors.New("a network allowlist is only for isolated projects")
	}
	if req.NetAllow != nil {
		list, err := egress.NormalizeList(*req.NetAllow)
		if err != nil {
			return p, err
		}
		netAllow = list
	}
	if req.Runtime != nil && *req.Runtime != "host" && *req.Runtime != "container" {
		return p, fmt.Errorf("unknown runtime %q", *req.Runtime)
	}
	if pd := m.PaddockOf(p); pd != "" && (network != p.Network || !slices.Equal(netAllow, p.NetAllow)) {
		// What a paddock's project can reach is the paddock's matter, as
		// its Homes' is: letting more out takes a passkey check made for
		// it, and a build's policy sees every change.
		if netWidens(p, network, netAllow) && !req.Fresh {
			return p, ErrFreshWiden
		}
		next := p
		next.Network, next.NetAllow = network, netAllow
		var changed []string
		if network != p.Network {
			changed = append(changed, "network")
		}
		if !slices.Equal(netAllow, p.NetAllow) {
			changed = append(changed, "netAllow")
		}
		was, _ := m.st.Paddock(pd)
		if err := m.policy(a, PaddockChange{Op: "network", Paddock: was, Was: was, Project: next, WasProject: p, Changed: changed, From: pd, To: pd}); err != nil {
			return p, err
		}
	}
	if req.Runtime != nil && *req.Runtime == "host" && p.OwnerGroup != "" {
		return p, errors.New("group projects always run isolated")
	}
	if req.Runtime != nil && *req.Runtime == "container" && (m.sb == nil || !m.sb.Available()) {
		return p, errors.New("isolated projects need podman on the server")
	}
	for _, v := range []*string{req.Memory, req.CPUs} {
		if v != nil && !limitRe.MatchString(strings.TrimSpace(*v)) {
			return p, fmt.Errorf("invalid limit %q", *v)
		}
	}
	if req.Pids != nil && *req.Pids < 0 {
		return p, errors.New("invalid process limit")
	}
	if c := req.CheckCommand; c != nil && (len(*c) > maxCheckCommand || strings.ContainsRune(*c, 0)) {
		return p, fmt.Errorf("the check command is longer than %d characters", maxCheckCommand)
	}
	image := p.Image
	if req.Image != nil {
		image = *req.Image
		if image != p.Image && (runtime != "container" || m.sb == nil || !m.sb.ValidImage(image)) {
			if runtime != "container" {
				return p, errors.New("agent images are for isolated projects")
			}
			return p, sandbox.ErrNoImage
		}
	}
	// Moving the project, or changing what its containers can reach, can't
	// wait: its agents stop now (and resume in the new place, or with the
	// new network, on their next message). Other changes reach a container
	// once nothing is at work in it (see pending.go).
	moved := req.Runtime != nil && *req.Runtime != p.Runtime
	restart := moved || network != p.Network
	apply := (req.Memory != nil && strings.TrimSpace(*req.Memory) != p.Memory) ||
		(req.CPUs != nil && strings.TrimSpace(*req.CPUs) != p.CPUs) ||
		(req.Pids != nil && *req.Pids != p.Pids) ||
		nested != p.Nested || gpu != p.GPU || image != p.Image
	// A move stops what runs before it is written (what runs on the
	// server, or in a container, has to stop there). A new network is
	// written first, as a move between paddocks does: a container that
	// starts meanwhile then comes up with it, or is stopped below.
	if moved {
		if err := m.stopProject(id, "", false, whyRuntime, a.ID); err != nil {
			log.Printf("stop project %s: %v", id, err)
		}
	}
	// Moving to the host pauses the project's schedules first, so that none
	// starts there in between.
	if req.Runtime != nil && p.Isolated() && *req.Runtime != "container" {
		m.pauseProjectSchedules(id)
	}
	late := false
	np, _ := m.st.UpdateProject(id, func(x *model.Project) {
		// (Saved by somebody else since the check above.)
		if late = req.overwrites(*x); late {
			return
		}
		if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
			x.Name = strings.TrimSpace(*req.Name)
		}
		if req.Runtime != nil {
			x.Runtime = *req.Runtime
		}
		if req.Memory != nil {
			x.Memory = strings.TrimSpace(*req.Memory)
		}
		if req.CPUs != nil {
			x.CPUs = strings.TrimSpace(*req.CPUs)
		}
		if req.Pids != nil {
			x.Pids = *req.Pids
		}
		// Only what the request changes (or a move to the host drops):
		// what was read before may be old by now, a move into a paddock
		// having set the network meanwhile, say (that change holds
		// paddockMu, which only a change of the network takes here).
		toHost := runtime != "container"
		if req.Nested != nil || toHost {
			x.Nested = nested
		}
		if req.GPU != nil || toHost {
			x.GPU = gpu
		}
		// The list applies at once: the proxy looks it up for every
		// connection, and ends open ones it no longer allows (below).
		if req.Network != nil || req.NetAllow != nil || toHost {
			x.Network, x.NetAllow = network, netAllow
		}
		if req.Image != nil {
			x.Image = image
		}
		if req.CheckCommand != nil {
			x.CheckCommand = strings.TrimSpace(*req.CheckCommand)
		}
	})
	if late {
		return np, ErrProjectChanged
	}
	if restart && !moved {
		if err := m.stopProject(id, "", false, whyNetwork, a.ID); err != nil {
			// What doesn't stop keeps the old network: killed, as a move
			// does.
			log.Printf("stop project %s: %v", id, err)
			if m.sb != nil {
				_ = m.sb.Stop(id, "", true)
			}
		}
	}
	if m.sb != nil && (req.NetAllow != nil || req.Network != nil) {
		m.sb.Egress().Recheck(id)
	}
	m.pushProject(np)
	if apply && !restart && np.Isolated() {
		m.goBg(func() { m.applyPendingIn(id) })
	}
	m.recordProjectPatch(a, p, np, req)
	return np, nil
}

// netWidens reports whether network and netAllow let p's containers reach
// more than they do: the whole internet, or a host p's allowlist hadn't.
func netWidens(p model.Project, network string, netAllow []string) bool {
	if network == "" {
		return p.Network != ""
	}
	if p.Network == "" {
		return false
	}
	for _, h := range netAllow {
		if !slices.Contains(p.NetAllow, h) {
			return true
		}
	}
	return false
}

// recordProjectPatch puts what a project's settings change did in the
// audit log: where its agents run, what they can reach, and the rest.
func (m *Manager) recordProjectPatch(a Actor, was, p model.Project, req PatchProjectReq) {
	if was.Runtime != p.Runtime {
		m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectRuntime, Detail: map[string]any{"runtime": p.Runtime, "was": was.Runtime}}))
	}
	if was.Network != p.Network || !slices.Equal(was.NetAllow, p.NetAllow) {
		mode := p.Network
		if mode == "" {
			mode = "internet"
		}
		d := map[string]any{"mode": mode, "hosts": p.NetAllow}
		if pd := m.PaddockOf(p); pd != "" {
			d["paddock"] = pd
		}
		m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectNetwork, Detail: d}))
	}
	var changed []string
	for _, c := range []struct {
		name string
		diff bool
	}{
		{"name", req.Name != nil && was.Name != p.Name}, {"memory", was.Memory != p.Memory}, {"cpus", was.CPUs != p.CPUs},
		{"pids", was.Pids != p.Pids}, {"nested", was.Nested != p.Nested}, {"image", was.Image != p.Image},
		{"checkCommand", was.CheckCommand != p.CheckCommand}, {"gpu", was.GPU != p.GPU},
	} {
		if c.diff {
			changed = append(changed, c.name)
		}
	}
	if len(changed) > 0 {
		d := map[string]any{"changed": changed}
		if was.Image != p.Image {
			d["image"] = p.Image
		}
		if was.Nested != p.Nested {
			d["nested"] = p.Nested
		}
		if was.GPU != p.GPU {
			d["gpu"] = p.GPU
		}
		if was.CheckCommand != p.CheckCommand {
			d["checkCommand"] = p.CheckCommand
		}
		m.record(a, m.projectEntry(p, audit.Entry{Action: audit.ProjectSettings, Detail: d}))
	}
}

// NetworkLog lists where the project's containers tried to connect since
// Collie started, for its managers to adjust the allowlist.
func (m *Manager) NetworkLog(a Actor, id string) ([]egress.Entry, error) {
	p, err := m.visibleProject(a.ID, id)
	if err != nil {
		return nil, err
	}
	if !m.ProjectManageable(a.ID, p) {
		return nil, ErrForbidden
	}
	if m.sb == nil {
		return []egress.Entry{}, nil
	}
	return m.sb.NetworkLog(id), nil
}

// ProjectEnv returns the project's secrets as a sees them (see
// ProjectSecrets).
func (m *Manager) ProjectEnv(a Actor, id string) (ProjectSecrets, error) {
	p, err := m.visibleProject(a.ID, id)
	if err != nil || m.sb == nil {
		return ProjectSecrets{}, ErrNotFound
	}
	var out ProjectSecrets
	out.Keys, out.Ignored = m.sb.ProjectEnvKeys(id, a.ID)
	if out.Keys == nil {
		out.Keys = []string{}
	}
	if !m.ProjectManageable(a.ID, p) {
		return out, nil // the names only: the values are the managers'
	}
	out.Manage = true
	b, err := os.ReadFile(m.sb.ProjectEnvPath(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	out.Env = string(b)
	return out, nil
}

// ProjectSecrets is a project's secrets as one member sees them: every
// member sees the names their agents get, whoever manages the project the
// values too, and the keys nobody's agents get (Ignored, see
// sandbox.ReservedProjectKey).
type ProjectSecrets struct {
	Env     string   `json:"env"`
	Keys    []string `json:"keys"`
	Ignored []string `json:"ignored,omitempty"`
	Manage  bool     `json:"manage"`
}

// SetProjectEnv replaces the project's container environment file. It
// applies to agents and shells started afterwards. Keys that would steer
// every member's agent (its account, its traffic, code it loads) are
// refused. was, if not nil, is what the user changed it from: with
// something else there by now it stays (ErrProjectChanged).
func (m *Manager) SetProjectEnv(a Actor, id, content string, was *string) error {
	p, err := m.visibleProject(a.ID, id)
	if err != nil || m.sb == nil {
		return ErrNotFound
	}
	if !m.ProjectManageable(a.ID, p) {
		return ErrForbidden
	}
	if err := validateEnv(content); err != nil {
		return err
	}
	if keys := sandbox.ReservedProjectKeys(content); len(keys) > 0 {
		return fmt.Errorf("project secrets can't set %s: they change which account an agent uses, where its traffic goes or what it runs, for every member. Each member sets those in their own account settings", strings.Join(keys, ", "))
	}
	m.projEnvMu.Lock()
	defer m.projEnvMu.Unlock()
	if was != nil {
		b, err := os.ReadFile(m.sb.ProjectEnvPath(id))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if now := string(b); now != *was && now != content {
			return ErrProjectChanged
		}
	}
	if err := writeEnvFile(m.sb.ProjectEnvPath(id), content); err != nil {
		return err
	}
	m.record(a, m.projectEntry(p, audit.Entry{Action: audit.EnvProject, Detail: map[string]any{"keys": sandbox.EnvKeys(content)}}))
	return nil
}

// DeleteImage removes a custom agent image (admins); the projects that
// picked it follow the default from now on.
func (m *Manager) DeleteImage(id string) error {
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	if err := m.sb.DeleteImage(id); err != nil {
		return err
	}
	for _, p := range m.st.Projects() {
		if p.Image == id {
			if np, ok := m.st.UpdateProject(p.ID, func(x *model.Project) { x.Image = sandbox.ImageDefault }); ok {
				m.pushProject(np)
			}
		}
	}
	return nil
}

// SharedEnv / UserEnv: the global (admin) and personal env files.
func (m *Manager) SharedEnv() (string, error) {
	if m.sb == nil {
		return "", errors.New("isolation is not available")
	}
	if err := sandbox.SeedShared(m.sb.SharedPath()); err != nil {
		return "", err
	}
	b, err := os.ReadFile(m.sb.SharedEnvPath())
	return string(b), err
}

func (m *Manager) SetSharedEnv(content string) error {
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	return writeEnvFile(m.sb.SharedEnvPath(), content)
}

func (m *Manager) UserEnv(uid string) (string, error) {
	if m.sb == nil {
		return "", errors.New("isolation is not available")
	}
	b, err := os.ReadFile(m.sb.UserEnvPath(uid))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

func (m *Manager) SetUserEnv(uid, content string) error {
	if m.sb == nil {
		return errors.New("isolation is not available")
	}
	return writeEnvFile(m.sb.UserEnvPath(uid), content)
}

func writeEnvFile(path, content string) error {
	if err := validateEnv(content); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFile(path, []byte(content), 0o600)
}

func validateEnv(content string) error {
	for i, line := range strings.Split(content, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if k, _, ok := strings.Cut(l, "="); !ok || !envKeyRe.MatchString(k) {
			return fmt.Errorf("line %d: expected KEY=VALUE", i+1)
		}
	}
	return nil
}

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// AdoptOrphans gives projects and sessions from the single-user version an
// owner (the first admin).
func (m *Manager) AdoptOrphans(ownerID string) {
	for _, p := range m.st.Projects() {
		if p.OwnerUser == "" && p.OwnerGroup == "" {
			m.st.UpdateProject(p.ID, func(x *model.Project) { x.OwnerUser = ownerID })
		}
	}
	for _, s := range m.st.Sessions() {
		if s.Owner == "" {
			m.st.UpdateSession(s.ID, func(x *model.Session) { x.Owner = ownerID })
		}
	}
}

// GroupProjects lists the projects owned by a group.
func (m *Manager) GroupProjects(groupID string) []model.Project {
	var out []model.Project
	for _, p := range m.st.Projects() {
		if p.OwnerGroup == groupID {
			out = append(out, p)
		}
	}
	return out
}

// GroupPaddocks counts the group's paddocks: they are deleted with it.
func (m *Manager) GroupPaddocks(gid string) int {
	n := 0
	for _, pd := range m.st.Paddocks() {
		if pd.OwnerGroup == gid {
			n++
		}
	}
	return n
}

// AllProjects is for admin overviews (names and owners only).
func (m *Manager) AllProjects() []model.Project { return m.st.Projects() }
