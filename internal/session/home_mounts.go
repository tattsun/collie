package session

import (
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/tattsun/collie/internal/model"
)

// A Home container reads the user's projects, mounted read-only at their
// paths. A running container gets no new mounts, and Home conversations
// run long, so it mounts the folders new projects are made in whole: the
// user's own (<root>/users/<name>) and each of their groups'
// (<root>/groups/<name>). A project made there while Home runs is
// readable at once. Other projects (folders an admin added from elsewhere)
// are mounted one by one, and one added later only once the container
// restarts (see pending.go).
//
// A folder is mounted whole only while everything in it is the user's to
// see. It must be marked as the owner's (ownerMarker: Collie marks the
// folders it makes for an owner, and adopts older ones holding nothing but
// the owner's projects), so a folder left behind by a deleted user or
// group is never shown to whoever gets the name next; no project the user
// can't see may lie in it (an admin can add any folder as a project); and
// a group's folder may hold nothing but projects (see homeFolderOK).
// EnforceAccess drops a Home container that mounts a folder that no longer
// passes (see homeReadsLost).
//
// Paddocks (paddocks.go): a Home mounts only the projects of its paddock.
// The default paddock's Home mounts an owner's folder whole only while no
// project of another paddock lies in it, nor the folder of one deleted
// while it was in another paddock (its files stay); a Home in any other
// paddock never mounts one whole, as new projects are made there, in the
// default paddock: it mounts its projects one by one, and one that moves
// in once the container restarts.

// ownerMarker names, inside an owner's folder, the file that says whose
// folder it is: "user:<id>" or "group:<id>".
const ownerMarker = ".collie-owner"

// ownerFolder is the folder an owner's new projects are made in.
type ownerFolder struct {
	path  string
	owner string // what its marker says
}

// ownerFolders lists the folders new projects of the user and of their
// groups are made in.
func (m *Manager) ownerFolders(uid string) []ownerFolder {
	if m.acc == nil || m.cfg.ProjectRoot == "" {
		return nil
	}
	var out []ownerFolder
	if dir, err := m.OwnerRoot(Actor{ID: uid, Name: m.acc.UserName(uid)}, ""); err == nil {
		out = append(out, ownerFolder{dir, "user:" + uid})
	}
	for _, gid := range slices.Sorted(maps.Keys(m.acc.GroupsOf(uid))) {
		if dir, err := m.OwnerRoot(Actor{ID: uid}, gid); err == nil {
			out = append(out, ownerFolder{dir, "group:" + gid})
		}
	}
	return out
}

// homeFolderOK reports whether the user's Home in paddock may mount the
// folder whole (see above). With claim, a missing folder is made (and
// marked), and an older one that passes is marked.
func (m *Manager) homeFolderOK(uid, paddock string, f ownerFolder, claim bool) bool {
	data := m.st.Dir()
	if paddock != "" || within(data, f.path) || within(f.path, data) {
		return false
	}
	projects := map[string]model.Project{}
	for _, p := range m.st.Projects() {
		if (within(p.Path, f.path) || within(f.path, p.Path)) && (p.Home || !m.ProjectVisible(uid, p) || m.PaddockOf(p) != paddock) {
			return false // someone else's project in it (or around it), or another paddock's
		}
		projects[p.Path] = p
	}
	if len(m.walledIn(f.path)) > 0 {
		return false // what a project of another paddock left
	}
	fi, err := os.Lstat(f.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Made now, so that a project made in it later shows at once.
		if !claim || os.MkdirAll(f.path, 0o755) != nil {
			return false
		}
		return markOwner(f) == nil
	case err != nil || !fi.IsDir(): // podman would follow a symlink
		return false
	}
	owner, marked := readOwner(f.path)
	if marked && owner != f.owner {
		return false
	}
	// A folder from before the markers must hold nothing but projects the
	// user sees, and so must a group's always: a deleted project's files
	// stay behind, and whoever joins the group later is not to read them.
	// (What the user's own folder holds is theirs.)
	if !marked || strings.HasPrefix(f.owner, "group:") {
		entries, err := os.ReadDir(f.path)
		if err != nil {
			return false
		}
		for _, e := range entries {
			if e.Name() == ownerMarker {
				continue
			}
			p, ok := projects[filepath.Join(f.path, e.Name())]
			if !ok || p.Home || !m.ProjectVisible(uid, p) || m.PaddockOf(p) != paddock {
				return false
			}
		}
	}
	if !marked && claim {
		_ = markOwner(f)
	}
	return true
}

// markOwner writes the folder's marker, unless it has one.
func markOwner(f ownerFolder) error {
	fh, err := os.OpenFile(filepath.Join(f.path, ownerMarker), os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return err
	}
	_, err = fh.WriteString(f.owner + "\n")
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	return err
}

// readOwner reads the folder's marker; ok is false if it has none (or one
// that can't be read: then it is no one's).
func readOwner(dir string) (owner string, ok bool) {
	fh, err := os.OpenFile(filepath.Join(dir, ownerMarker), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	if err != nil {
		return "", true
	}
	defer fh.Close()
	if fi, err := fh.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", true
	}
	b, _ := io.ReadAll(io.LimitReader(fh, 256))
	return strings.TrimSpace(string(b)), true
}

// homeMounts lists the folders a user's Home in paddock sees (read-only):
// the owner folders it may mount whole, and the user's other projects of
// the paddock one by one. Folders holding Collie's data (or inside it) are
// left out: they would expose other users' secrets. So is a project's
// folder that holds a project the Home may not see, or what a project of
// another paddock left. With claim, owner folders are made or marked as
// needed (see homeFolderOK).
func (m *Manager) homeMounts(uid, paddock string, claim bool) []string {
	data := m.st.Dir()
	var roots []string
	for _, f := range m.ownerFolders(uid) {
		if m.homeFolderOK(uid, paddock, f, claim) {
			roots = append(roots, f.path)
		}
	}
	out := slices.Clone(roots)
	seen := map[string]bool{}
	all := m.st.Projects()
	for _, p := range m.VisibleProjects(uid) {
		if p.Home || m.PaddockOf(p) != paddock || seen[p.Path] || within(data, p.Path) || within(p.Path, data) {
			continue
		}
		if slices.ContainsFunc(all, func(o model.Project) bool {
			return o.Path != p.Path && within(o.Path, p.Path) && (o.Home || !m.ProjectVisible(uid, o) || m.PaddockOf(o) != paddock)
		}) || len(m.walledIn(p.Path)) > 0 {
			continue // holds what this Home may not read
		}
		if slices.ContainsFunc(roots, func(r string) bool { return within(p.Path, r) }) {
			continue
		}
		if fi, err := os.Stat(p.Path); err != nil || !fi.IsDir() {
			continue
		}
		seen[p.Path] = true
		out = append(out, p.Path)
	}
	sort.Strings(out)
	return out
}

// homeSees tells which folders the user's Home container in paddock reads
// now, by its mounts; nil when it can't tell, or Home runs on the server
// itself (and reads them all).
func (m *Manager) homeSees(uid, paddock string) func(path string) bool {
	h, ok := m.homeOf(uid, paddock)
	if !ok || !h.Isolated() {
		return nil
	}
	have, err := m.readOnlyMounts(h.ID, uid)
	if err != nil {
		return nil
	}
	return func(path string) bool {
		return slices.ContainsFunc(have, func(d string) bool { return within(path, d) })
	}
}

// readOnlyMounts lists where the user's container for the project has
// read-only mounts.
func (m *Manager) readOnlyMounts(projectID, uid string) ([]string, error) {
	if m.roMounts != nil {
		return m.roMounts(projectID, uid)
	}
	if m.sb == nil || !m.sb.Available() {
		return nil, errors.New("no containers here")
	}
	return m.sb.ReadOnlyMounts(projectID, uid)
}

// homeMountsChanged looks at the Home containers of those who see p, which
// was just added: one that doesn't read its folder yet gets a new
// container once nothing is at work in it (see applyPending).
func (m *Manager) homeMountsChanged(p model.Project) {
	if m.sb == nil || !m.sb.Available() {
		return
	}
	for _, h := range m.st.Projects() {
		if h.Home && h.Isolated() && h.Paddock == m.PaddockOf(p) && m.ProjectVisible(h.OwnerUser, p) {
			m.applyPendingIn(h.ID)
		}
	}
}
