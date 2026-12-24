package session

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/workfs"
)

// Leaving a group. Someone who leaves a group, or is removed from it, no
// longer sees its paddocks. Their Home in each (its conversations, its
// workspace and the agents' memory in its container's home) stays, for the
// admins: Collie holds it (Project.Left), hidden from them for good, also
// should they join again (they get a new Home there then). Only an admin
// exports it (with a fresh passkey check), gives it back or deletes it,
// and each of those is in the audit log. What else Collie kept for them in
// the paddock goes: their variables, sign-ins, pins and choices for it,
// their copies of its secrets, their GitHub and Claude account choices
// there, their answer rules for it and the schedules their Home made there.

// heldDir holds what Collie keeps of a held Home (its workspace, in
// folder): away from the user's folders, which their containers mount.
func (m *Manager) heldDir(id string) string { return filepath.Join(m.st.Dir(), "held", id) }

// GitHubLeavers is what package github's choices also do for those who
// left a group: who has choices in a paddock, and forgetting them.
type GitHubLeavers interface {
	PaddockUsers(paddock string, projects []string) []string
	ForgetPaddock(uid, paddock string, projects []string) int
}

// SettleLeavers holds, in each group's paddock, what is left of those no
// longer in the group, and says for how many of them. EnforceAccess runs
// it after each change of users or groups and when Collie starts; the
// removal of a member does too, to be done by its answer.
func (m *Manager) SettleLeavers() int {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	n := 0
	for _, pd := range m.st.Paddocks() {
		// The paddocks of a group that was deleted go with it, Homes and
		// all (GroupGone): none of its members left it.
		if pd.OwnerGroup == "" || m.acc == nil || m.groupGone(pd.OwnerGroup) {
			continue
		}
		for _, h := range m.paddockHomes(pd.ID) {
			if h.Left != nil {
				m.keepHeld(h) // (one left in their folder before)
			}
		}
		for _, uid := range m.paddockPeople(pd) {
			if m.role(pd.OwnerGroup, uid) == "" && !m.groupGone(pd.OwnerGroup) {
				m.leavePaddock(uid, pd)
				n++
			}
		}
	}
	return n
}

// groupsKnown is an Access that knows which groups there are (the auth
// store's).
type groupsKnown interface{ GroupExists(id string) bool }

// groupGone says whether the group was deleted, as far as Access tells.
func (m *Manager) groupGone(gid string) bool {
	g, ok := m.acc.(groupsKnown)
	return ok && !g.GroupExists(gid)
}

// DeleteGroup deletes the group (del, in the users' store) and its
// paddocks with their Homes, in one go: settling leavers meanwhile, which
// the change of groups starts, would see its members out of it and keep
// their Homes instead.
func (m *Manager) DeleteGroup(gid string, del func() error) error {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	if err := del(); err != nil {
		return err
	}
	m.groupGoneLocked(gid)
	return nil
}

// paddockPeople are those Collie keeps anything for in the paddock: a
// Home (not one held), their folder for it, copies of its secrets, GitHub
// and Claude account choices, answer rules or schedules their Home made
// there.
func (m *Manager) paddockPeople(pd model.Paddock) []string {
	var out []string
	add := func(uid string) {
		if uid != "" && !slices.Contains(out, uid) {
			out = append(out, uid)
		}
	}
	for _, h := range m.paddockHomes(pd.ID) {
		if h.Left == nil {
			add(h.OwnerUser)
		}
	}
	if m.sb != nil {
		for _, uid := range m.sb.PaddockUsers(pd.ID, m.paddockProjectIDs(pd.ID)...) {
			add(uid)
		}
	}
	if g, ok := m.gh.(GitHubLeavers); ok && g != nil {
		for _, uid := range g.PaddockUsers(pd.ID, m.paddockProjectIDs(pd.ID)) {
			add(uid)
		}
	}
	for _, sc := range m.st.Schedules() {
		if sc.FromHome && sc.Paddock == pd.ID {
			add(sc.Owner)
		}
	}
	files, _ := filepath.Glob(filepath.Join(m.st.Dir(), "users", "*", "home-answers.json"))
	for _, f := range files {
		uid := filepath.Base(filepath.Dir(f))
		if slices.ContainsFunc(m.ownAnswerRules(uid), func(r AnswerRule) bool { return r.Paddock == pd.ID }) {
			add(uid)
		}
	}
	sort.Strings(out)
	return out
}

// paddockProjectIDs are the ids of the paddock's projects (not Homes).
func (m *Manager) paddockProjectIDs(id string) []string {
	var out []string
	for _, p := range m.st.Projects() {
		if !p.Home && p.Paddock == id {
			out = append(out, p.ID)
		}
	}
	return out
}

// leavePaddock holds the user's Home in the paddock and removes what else
// Collie kept for them there. paddockMu is held.
func (m *Manager) leavePaddock(uid string, pd model.Paddock) {
	projects := m.paddockProjectIDs(pd.ID)
	held := ""
	if h, ok := m.homeOf(uid, pd.ID); ok {
		if hp, ok := m.holdHome(Actor{}, h, pd); ok {
			held = hp.ID
			projects = append(projects, hp.ID)
		}
	}
	m.deleteSchedulesWhere(func(sc model.Schedule) bool {
		return sc.Owner == uid && (sc.FromHome && sc.Paddock == pd.ID || held != "" && sc.ProjectID == held)
	})
	m.dropPaddockRules(uid, pd.ID)
	if g, ok := m.gh.(GitHubLeavers); ok && g != nil {
		g.ForgetPaddock(uid, pd.ID, projects)
	} else if g, ok := m.ghPaddocks(); ok {
		_ = g.SetPaddock(uid, pd.ID, "")
	}
	if m.sb != nil {
		// Their containers there stop first: an agent still at work
		// could write a sign-in again once it is removed.
		m.stopContainersOf(uid, projects)
		if n := m.sb.DropPaddockUser(uid, pd.ID, projects); n > 0 {
			e := ops.Event{Kind: "paddock.sign_ins_left", Level: ops.Warn, Alert: true,
				Attrs: map[string]any{"user_id": uid, "user": uid, "paddock": pd.ID, "paddockName": pd.Name, "files": n},
				Text:  fmt.Sprintf("Collie couldn't remove %d sign-in file(s) of %s from their container homes in paddock %s after they left the group: see the server's log", n, uid, pd.Name)}
			if m.acc != nil {
				e.Attrs["user"] = m.acc.UserName(uid)
			}
			ops.Emit(e)
		}
	}
	// (Not back with the paddock, should they join again.)
	m.dropUsage(uid, UsageKey("codex", pd.ID))
	m.homeMu.Lock()
	if ln, ok := m.toolLn[toolScope{uid: uid, paddock: pd.ID}.key()]; ok {
		_ = ln.Close()
		delete(m.toolLn, toolScope{uid: uid, paddock: pd.ID}.key())
	}
	m.homeMu.Unlock()
	_ = os.RemoveAll(m.toolDir(toolScope{uid: uid, paddock: pd.ID}))
}

// stopContainersOf stops the user's agents and containers in the projects
// (those of a paddock they left). Those podman lists as running stop; when
// it can't list them, each project's is stopped by its name. paddockMu is
// held.
func (m *Manager) stopContainersOf(uid string, projects []string) {
	for _, pid := range projects {
		m.stopAgents(pid, uid, whyAccess, "")
	}
	if m.sb == nil || !m.sb.Available() {
		return
	}
	running, err := m.sb.RunningList()
	if err != nil {
		log.Printf("stop %s's containers in a paddock they left: %v (each stopped by name)", uid, err)
	}
	for _, pid := range projects {
		if err == nil && !slices.ContainsFunc(running, func(c sandbox.ContainerInfo) bool { return c.UserID == uid && c.ProjectID == pid }) {
			continue
		}
		if p, ok := m.st.Project(pid); ok {
			m.dropContainer(p, uid)
		}
	}
}

// holdHome stops the Home and keeps it for the admins: its workspace goes
// to heldDir, and it is marked Left (from then on nobody sees it but in
// Admin). paddockMu is held.
func (m *Manager) holdHome(by Actor, h model.Project, pd model.Paddock) (model.Project, bool) {
	m.stopHome(h, pd)
	left := &model.HomeLeft{At: model.NowMs(), Group: pd.OwnerGroup, PaddockName: pd.Name}
	np, ok := m.st.UpdateProject(h.ID, func(x *model.Project) {
		if x.Left == nil {
			x.Left = left
		}
	})
	if !ok {
		return model.Project{}, false
	}
	np = m.keepHeld(np)
	m.pushProject(np)
	var d map[string]any
	if !m.kept(np) {
		// Still in the user's folder for the paddock: they can't open a
		// new Home there until Collie moves it (it tries again each time
		// it settles leavers), and the admins are told.
		d = map[string]any{"workspaceNotMoved": true}
		e := ops.Event{Kind: "home.hold_incomplete", Level: ops.Warn, Alert: true,
			Attrs: map[string]any{"home": h.ID, "user_id": h.OwnerUser, "user": h.OwnerUser, "paddock": pd.ID, "paddockName": pd.Name},
			Text:  fmt.Sprintf("Collie couldn't move the workspace of %s's Home in paddock %s away from their folder after they left the group: see the server's log", h.OwnerUser, pd.Name)}
		if m.acc != nil {
			e.Attrs["user"] = m.acc.UserName(h.OwnerUser)
		}
		ops.Emit(e)
	}
	m.recordHeld(by, h, pd, d)
	return np, true
}

// stopHome stops a Home's agents and its container.
func (m *Manager) stopHome(h model.Project, pd model.Paddock) {
	uid := h.OwnerUser
	m.stopAgents(h.ID, uid, whyAccess, "")
	if m.sb != nil && m.sb.Available() {
		if err := m.sb.Stop(h.ID, uid, true); err != nil {
			log.Printf("hold %s's Home in paddock %s: stop: %v", uid, pd.ID, err)
		}
		m.forgetContainer(h.ID, uid)
	}
}

// recordHeld notes in the audit log that Collie holds the Home.
func (m *Manager) recordHeld(by Actor, h model.Project, pd model.Paddock, d map[string]any) {
	if d == nil {
		d = map[string]any{}
	}
	d["home"] = h.ID
	uid := h.OwnerUser
	e := audit.Entry{Action: audit.HomeHeld, Scope: audit.ScopeUsers, User: uid, Group: pd.OwnerGroup,
		Target: "paddock:" + pd.ID, TargetName: pd.Name, Detail: d}
	if m.acc != nil {
		e.UserName, e.GroupName = m.acc.UserName(uid), m.acc.GroupName(pd.OwnerGroup)
	}
	m.record(by, e)
}

// keepHeld has a held Home's workspace in heldDir (it may still be in the
// user's folder for the paddock: the move failed before, or it was held by
// a Collie that did not move it), and returns the Home as it is now.
func (m *Manager) keepHeld(h model.Project) model.Project {
	dst := filepath.Join(m.heldDir(h.ID), "folder")
	if h.Path == dst {
		return h
	}
	if err := os.MkdirAll(m.heldDir(h.ID), 0o700); err != nil {
		log.Printf("hold Home %s: %v", h.ID, err)
		return h
	}
	src := m.paddockHomeDir(h.OwnerUser, h.Paddock)
	err := moveDir(src, dst)
	if errors.Is(err, os.ErrNotExist) {
		err = os.Mkdir(dst, 0o700) // (nothing there: none was made)
	}
	if errors.Is(err, os.ErrExist) {
		// Moved meanwhile (another keepHeld), unless it is still there:
		// something is in dst already (ENOTEMPTY is an ErrExist too).
		if _, e := os.Lstat(src); e == nil {
			log.Printf("hold Home %s: %v", h.ID, err)
			return h
		}
		err = nil
	}
	if err != nil {
		log.Printf("hold Home %s: %v", h.ID, err)
		return h
	}
	np, ok := m.st.UpdateProject(h.ID, func(x *model.Project) { x.Path = dst })
	if !ok {
		_ = fsutil.RemoveAll(m.heldDir(h.ID)) // (deleted meanwhile)
		return h
	}
	return np
}

// kept says whether a held Home's workspace is where Collie keeps it
// (keepHeld), away from the user's folder.
func (m *Manager) kept(h model.Project) bool {
	return h.Path == filepath.Join(m.heldDir(h.ID), "folder")
}

// moveDir renames the folder src to dst, first making it writable: moving
// a folder to another one changes its "..", which takes write permission
// on it, and an agent may have taken that away from the Home's workspace
// (chmod 0500) to keep it where its user would find it again.
func moveDir(src, dst string) error {
	if fi, err := os.Lstat(src); err == nil && fi.IsDir() && fi.Mode().Perm()&0o700 != 0o700 {
		_ = os.Chmod(src, fi.Mode().Perm()|0o700)
	}
	return os.Rename(src, dst)
}

// heldIn is a held Home of the user's in the paddock whose workspace is
// still in their folder for it, if there is one: a new Home there must not
// get it.
func (m *Manager) heldIn(uid, paddock string) (model.Project, bool) {
	for _, h := range m.paddockHomes(paddock) {
		if h.Left != nil && h.OwnerUser == uid && !m.kept(h) {
			return h, true
		}
	}
	return model.Project{}, false
}

// dropPaddockRules deletes the user's answer rules for the paddock.
func (m *Manager) dropPaddockRules(uid, paddock string) {
	path := m.answerRulesPath(uid)
	if path == "" {
		return
	}
	prefsMu.Lock()
	defer prefsMu.Unlock()
	all := m.ownAnswerRules(uid)
	keep := slices.DeleteFunc(slices.Clone(all), func(r AnswerRule) bool { return r.Paddock == paddock })
	if len(keep) == len(all) {
		return
	}
	b, err := json.Marshal(map[string]any{"rules": keep})
	if err == nil {
		err = fsutil.WriteFile(path, b, 0o600)
	}
	if err != nil {
		log.Printf("home answer rules of %s: %v", uid, err)
		return
	}
	m.hub.BroadcastWhere(map[string]any{"t": "homeAnswers", "rules": keep}, func(id string) bool { return id == uid })
}

// ---- for the admins ----

// HeldHome is a Home Collie holds for the admins since its user left the
// group whose paddock it is in.
type HeldHome struct {
	ID          string `json:"id"`
	User        string `json:"user"`
	UserName    string `json:"userName,omitempty"`
	Paddock     string `json:"paddock"`
	PaddockName string `json:"paddockName"`
	PaddockGone bool   `json:"paddockGone,omitempty"`
	Group       string `json:"group,omitempty"`
	GroupName   string `json:"groupName,omitempty"`
	LeftAt      int64  `json:"leftAt"`
	Sessions    int    `json:"sessions"`
	// Member: the user is in the group again (it can be given back);
	// HasHome: they have a new Home there, which giving this one back
	// holds in its place.
	Member  bool `json:"member,omitempty"`
	HasHome bool `json:"hasHome,omitempty"`
	// NotMoved: its workspace is still in the user's folder for the
	// paddock, as Collie couldn't move it away (see the server's log).
	NotMoved bool `json:"notMoved,omitempty"`
}

var errAdminsOnly = fmt.Errorf("%w: only admins can", ErrForbidden)

// HeldHomes lists the Homes Collie holds, for an admin.
func (m *Manager) HeldHomes(a Actor) ([]HeldHome, error) {
	if !m.isAdmin(a.ID) {
		return nil, errAdminsOnly
	}
	out := []HeldHome{}
	for _, p := range m.st.Projects() {
		if p.Home && p.Left != nil {
			out = append(out, m.heldView(p))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LeftAt > out[j].LeftAt })
	return out, nil
}

func (m *Manager) heldView(p model.Project) HeldHome {
	v := HeldHome{ID: p.ID, User: p.OwnerUser, Paddock: p.Paddock, PaddockName: p.Left.PaddockName,
		Group: p.Left.Group, LeftAt: p.Left.At}
	if m.acc != nil {
		v.UserName, v.GroupName = m.acc.UserName(p.OwnerUser), m.acc.GroupName(p.Left.Group)
	}
	if pd, ok := m.st.Paddock(p.Paddock); ok {
		v.PaddockName = pd.Name
		v.Member = m.PaddockVisible(p.OwnerUser, pd)
	} else {
		v.PaddockGone = true
	}
	_, v.HasHome = m.homeOf(p.OwnerUser, p.Paddock)
	v.NotMoved = !m.kept(p)
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID {
			v.Sessions++
		}
	}
	return v
}

// heldHome is a held Home, for an admin.
func (m *Manager) heldHome(a Actor, id string) (model.Project, error) {
	if !m.isAdmin(a.ID) {
		return model.Project{}, errAdminsOnly
	}
	p, ok := m.st.Project(id)
	if !ok || !p.Home || p.Left == nil {
		return model.Project{}, ErrNotFound
	}
	return p, nil
}

func (m *Manager) heldEntry(p model.Project, action string, d map[string]any) audit.Entry {
	e := audit.Entry{Action: action, Scope: audit.ScopeUsers, User: p.OwnerUser, Group: p.Left.Group,
		Target: "paddock:" + p.Paddock, TargetName: p.Left.PaddockName, Detail: d}
	if pd, ok := m.st.Paddock(p.Paddock); ok {
		e.TargetName = pd.Name
	}
	if m.acc != nil {
		e.UserName, e.GroupName = m.acc.UserName(p.OwnerUser), m.acc.GroupName(p.Left.Group)
	}
	d["home"] = p.ID
	return e
}

// errNotMember: a Home goes back only to someone in the group again.
var errNotMember = errors.New("they aren't in the paddock's group (any more): add them to it first")

// GiveBackHome gives a held Home back to its user, who is in the group
// again: they see it as before. A Home they have there now is held in its
// place. When that can't be done, nothing changes: the Home they have
// stays theirs. The server checks the admin's passkey first.
func (m *Manager) GiveBackHome(a Actor, id string) (model.Project, error) {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	p, err := m.heldHome(a, id)
	if err != nil {
		return p, err
	}
	pd, ok := m.st.Paddock(p.Paddock)
	if !ok {
		return p, errors.New("its paddock was deleted: download it instead")
	}
	uid := p.OwnerUser
	if !m.PaddockVisible(uid, pd) {
		return p, errNotMember
	}
	p = m.keepHeld(p)
	if !m.kept(p) {
		return p, errors.New("its workspace isn't where Collie keeps it: see the server's log")
	}
	// From here, no new Home of theirs there (ensureHome refuses), and
	// the one they have now is held: nothing starts in it any more.
	key := uid + "/" + pd.ID
	m.homeMu.Lock()
	if m.givingBack == nil {
		m.givingBack = map[string]bool{}
	}
	m.givingBack[key] = true
	now, swap := m.homeOf(uid, pd.ID)
	if swap {
		left := &model.HomeLeft{At: model.NowMs(), Group: pd.OwnerGroup, PaddockName: pd.Name}
		now, swap = m.st.UpdateProject(now.ID, func(x *model.Project) { x.Left = left })
	}
	m.homeMu.Unlock()
	defer func() {
		m.homeMu.Lock()
		delete(m.givingBack, key)
		m.homeMu.Unlock()
	}()
	if swap {
		m.stopHome(now, pd)
	}
	m.homeMu.Lock()
	np, now, err := m.swapHomes(p, now, swap)
	m.homeMu.Unlock()
	if swap && now.Left != nil {
		// Held in its place (or, when giving back failed, because it
		// couldn't be made theirs again: see the log).
		if m.sb != nil {
			m.sb.DropSignIns(now.ID) // (none kept with a held Home)
		}
		m.pushProject(now)
		m.recordHeld(a, now, pd, map[string]any{"for": p.ID})
	}
	if err != nil {
		return p, err
	}
	_ = fsutil.RemoveAll(m.heldDir(p.ID))
	m.pushProject(np)
	d := map[string]any{}
	if swap {
		d["replaced"] = now.ID
	}
	m.record(a, m.heldEntry(p, audit.HomeRestore, d))
	return np, nil
}

// swapHomes moves the held Home p's workspace back into its user's folder
// for its paddock, and now's (when swap, the Home they had there, held a
// moment ago) away into heldDir. On an error, now is theirs again, as it
// was. homeMu is held, and so is paddockMu.
func (m *Manager) swapHomes(p, now model.Project, swap bool) (model.Project, model.Project, error) {
	undo := func() {
		if swap {
			now = m.giveBackHeld(now)
		}
	}
	if swap {
		now = m.keepHeld(now)
		if !m.kept(now) {
			undo()
			return p, now, errors.New("couldn't move away the Home they have there now: see the server's log")
		}
	}
	from, dst := p.Path, m.paddockHomeDir(p.OwnerUser, p.Paddock)
	if _, err := os.Lstat(dst); err == nil {
		undo()
		return p, now, errors.New("there is a folder where its workspace goes back: see the server's log")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		undo()
		return p, now, err
	}
	if err := moveDir(from, dst); err != nil {
		undo()
		return p, now, err
	}
	np, ok := m.st.UpdateProject(p.ID, func(x *model.Project) { x.Left, x.Path = nil, dst })
	if !ok {
		_ = moveDir(dst, from)
		undo()
		return p, now, ErrNotFound
	}
	return np, now, nil
}

// giveBackHeld makes a Home held a moment ago (by GiveBackHome) its user's
// again, as it was, and returns it as it is then: still held when its
// workspace can't go back.
func (m *Manager) giveBackHeld(h model.Project) model.Project {
	slot := m.paddockHomeDir(h.OwnerUser, h.Paddock)
	if h.Path != slot {
		if err := moveDir(h.Path, slot); err != nil {
			log.Printf("give Home %s back: %v", h.ID, err)
			return h
		}
	}
	np, ok := m.st.UpdateProject(h.ID, func(x *model.Project) { x.Left, x.Path = nil, slot })
	if !ok {
		return h
	}
	_ = fsutil.RemoveAll(m.heldDir(h.ID))
	return np
}

// DeleteHeldHome deletes a held Home: its conversations, workspace and
// the agents' memory. The server checks the admin's passkey first.
func (m *Manager) DeleteHeldHome(a Actor, id string) error {
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	p, err := m.heldHome(a, id)
	if err != nil {
		return err
	}
	// Its files first: should that fail, it stays held, and keeps its
	// user from getting them in a new Home there.
	if err := m.removeHeldFiles(p); err != nil {
		log.Printf("delete held Home %s: %v", p.ID, err)
		return errors.New("couldn't delete all of its files: see the server's log")
	}
	e := m.heldEntry(p, audit.HomeDelete, map[string]any{})
	m.deleteProject(p.ID)
	m.record(a, e)
	return nil
}

// removeHeldFiles deletes a held Home's workspace: in heldDir, or still in
// the user's folder for the paddock when Collie couldn't move it there
// (keepHeld), where a new Home of theirs would otherwise find it.
func (m *Manager) removeHeldFiles(p model.Project) error {
	// As it is now, with no Home opened there meanwhile (ensureHome may
	// move the workspace away and make a new Home in its place).
	m.homeMu.Lock()
	defer m.homeMu.Unlock()
	if np, ok := m.st.Project(p.ID); ok {
		p = np
	}
	if slot := m.paddockHomeDir(p.OwnerUser, p.Paddock); !m.kept(p) && p.Path == slot {
		// (No Home of theirs there uses it: ensureHome makes none while
		// it is there.)
		if h, ok := m.homeOf(p.OwnerUser, p.Paddock); !ok || h.Path != slot {
			if err := fsutil.RemoveAll(slot); err != nil {
				return err
			}
		}
	}
	return fsutil.RemoveAll(m.heldDir(p.ID))
}

// HeldExport is a held Home to download as a zip archive: its
// conversations as Collie keeps them (with their attachments), its
// workspace, and Claude Code's memory in its container's home. Never the
// sign-ins there, nor the agents' own transcripts. Links, FIFOs and the
// like are left out (workfs.Zip), and so are files of the memory with
// another name too (a hard link made there to a sign-in in the home).
type HeldExport struct {
	m        *Manager
	home     model.Project
	view     HeldHome
	by       Actor
	sessions []model.Session
	folder   *os.Root
	memory   *os.Root
	parts    []heldPart
}

type heldPart struct {
	prefix string
	zip    *workfs.Zip
}

// ExportHeldHome readies the export of a held Home for an admin (the
// server checks their passkey first), and notes it in the audit log.
// Close it once written.
func (m *Manager) ExportHeldHome(ctx context.Context, a Actor, id string) (*HeldExport, error) {
	x, err := m.heldExport(ctx, a, id)
	if err != nil {
		return nil, err
	}
	m.record(a, m.heldEntry(x.home, audit.HomeExport, map[string]any{"sessions": len(x.sessions)}))
	return x, nil
}

// CheckHeldExport says whether a held Home can be exported (it may be too
// large to), for the page to say why before it downloads.
func (m *Manager) CheckHeldExport(ctx context.Context, a Actor, id string) error {
	x, err := m.heldExport(ctx, a, id)
	if err == nil {
		x.Close()
	}
	return err
}

func (m *Manager) heldExport(ctx context.Context, a Actor, id string) (*HeldExport, error) {
	p, err := m.heldHome(a, id)
	if err != nil {
		return nil, err
	}
	x := &HeldExport{m: m, home: p, view: m.heldView(p), by: a}
	for _, s := range m.st.Sessions() {
		if s.ProjectID == p.ID {
			x.sessions = append(x.sessions, s)
		}
	}
	sort.Slice(x.sessions, func(i, j int) bool { return x.sessions[i].CreatedAt < x.sessions[j].CreatedAt })
	fail := func(err error) (*HeldExport, error) { x.Close(); return nil, err }
	if r, err := os.OpenRoot(p.Path); err == nil {
		// Files with other names stay in the workspace: it is a mount of
		// its own in the container, which no hard link crosses (to a
		// sign-in in the container's home, say).
		x.folder = r
		z, err := workfs.NewZip(ctx, r, ".")
		if err != nil {
			return fail(err)
		}
		x.parts = append(x.parts, heldPart{"folder", z})
	}
	if m.sb != nil {
		if r, err := os.OpenRoot(m.sb.HomeDir(p.ID, p.OwnerUser)); err == nil {
			x.memory = r
			ents, _ := rootDirs(r, ".claude/projects")
			for _, e := range ents {
				dir := ".claude/projects/" + e
				if fi, err := r.Lstat(dir + "/memory"); err != nil || !fi.IsDir() {
					continue
				}
				z, err := workfs.NewZipOneName(ctx, r, dir+"/memory")
				if err != nil {
					return fail(err)
				}
				x.parts = append(x.parts, heldPart{"memory/" + e, z})
			}
		}
	}
	return x, nil
}

// rootDirs names the folders in dir of root (not links).
func rootDirs(root *os.Root, dir string) ([]string, error) {
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ents, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && workfs.ValidName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// Name is the archive's file name.
func (x *HeldExport) Name() string {
	name := x.view.UserName
	if name == "" {
		name = x.home.OwnerUser
	}
	return archiveName("home-" + name + "-" + x.view.PaddockName + ".zip")
}

// Close closes what the export opened.
func (x *HeldExport) Close() {
	if x.folder != nil {
		x.folder.Close()
	}
	if x.memory != nil {
		x.memory.Close()
	}
}

// Write writes the archive.
func (x *HeldExport) Write(ctx context.Context, w io.Writer) error {
	zw := zip.NewWriter(w)
	put := func(name string, v any) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	if err := put("home.json", map[string]any{"home": x.view, "exportedAt": model.NowMs(), "exportedBy": x.by.ID}); err != nil {
		return err
	}
	for _, s := range x.sessions {
		if err := ctx.Err(); err != nil {
			return err
		}
		items, _, err := x.m.st.LoadItems(s.ID)
		if err != nil {
			return fmt.Errorf("conversation %s: %w", s.ID, err)
		}
		// Masked as Collie shows them (Runtime.ensureLoaded): also with
		// the secrets there are now.
		red := x.m.redactorFor(s)
		shown := make([]*model.Item, len(items))
		for i, it := range items {
			shown[i] = it.Clone()
			red.item(shown[i])
		}
		if err := put("conversations/"+s.ID+".json", map[string]any{"session": s, "items": shown}); err != nil {
			return err
		}
		for i, at := range x.m.attachmentsIn(s, items, func(*model.Item) string { return "user" }) {
			if err := addFile(zw, "conversations/"+s.ID+"/"+strconv.Itoa(i+1)+"-"+archiveName(at.Name), at.path); err != nil {
				return err
			}
		}
	}
	for _, p := range x.parts {
		if err := p.zip.AddTo(ctx, zw, p.prefix); err != nil {
			return err
		}
	}
	return zw.Close()
}

// archiveName is a name to keep a file under in the archive: no folders.
func archiveName(s string) string {
	s = strings.NewReplacer("/", "_", `\`, "_").Replace(path.Base(s))
	if !workfs.ValidName(s) {
		return "file"
	}
	return s
}

// addFile adds a regular file (never through a link) to the archive.
func addFile(zw *zip.Writer, name, file string) error {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil // (gone since)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	h, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	h.Name, h.Method = name, zip.Deflate
	w, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.LimitReader(f, fi.Size()))
	return err
}
