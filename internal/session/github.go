package session

import (
	"errors"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/github"
)

var errNoGitHub = errors.New("GitHub isn't available on this server")

// GitHubChoices records which of a user's GitHub connections their agents
// use in a project (package github).
type GitHubChoices interface {
	// CheckChoice tells whether id is one of the user's connections,
	// github.None, or "" (their default).
	CheckChoice(uid, id string) error
	SetProject(uid, projectID, id string) error
}

// SetGitHub tells the manager where GitHub choices are kept.
func (m *Manager) SetGitHub(g GitHubChoices) { m.gh = g }

// GitHubChoices is where GitHub choices are kept (nil until set).
func (m *Manager) GitHubChoices() GitHubChoices { return m.gh }

// checkGitHub checks a GitHub connection chosen with a request ("" =
// none chosen: the user's default applies).
func (m *Manager) checkGitHub(uid, id string) error {
	if id == "" {
		return nil
	}
	if m.gh == nil {
		return errNoGitHub
	}
	return m.gh.CheckChoice(uid, id)
}

// chooseGitHub records the GitHub connection the user chose for a project
// with a request (nothing for "").
func (m *Manager) chooseGitHub(uid, projectID, id string) error {
	if id == "" {
		return nil
	}
	if m.gh == nil {
		return errNoGitHub
	}
	return m.gh.SetProject(uid, projectID, id)
}

// SetGitHubProject picks the user's GitHub connection for a project they
// can see: a connection's id, github.None, or "" (their default; in a
// paddock, the paddock's). A Home has none of its own: it uses its
// paddock's.
func (m *Manager) SetGitHubProject(uid, projectID, id string) error {
	_, err := m.ChooseGitHubProject(Actor{ID: uid}, projectID, id, false)
	return err
}

// ErrFreshPaddock: a GitHub connection for a project in a paddock widens
// what leaves it, so it takes a fresh passkey check.
var ErrFreshPaddock = errors.New("the project is in a paddock: choosing a GitHub connection there takes a fresh passkey check")

// ChooseGitHubProject is SetGitHubProject, recorded in the audit log for a
// project in a paddock; it says how the connection now used there fits the
// paddock (zero for one not in a paddock). fresh: the server checked a
// fresh passkey, which a connection (anything but none) for a project in a
// paddock takes. Checked with the project's paddock held still: a choice
// made as it moves in doesn't come after the move dropped the others.
func (m *Manager) ChooseGitHubProject(a Actor, projectID, id string, fresh bool) (PaddockGitHub, error) {
	if m.gh == nil {
		return PaddockGitHub{}, errNoGitHub
	}
	m.paddockMu.Lock()
	defer m.paddockMu.Unlock()
	p, ok := m.st.Project(projectID)
	if !ok || !m.ProjectVisible(a.ID, p) {
		return PaddockGitHub{}, ErrNotFound
	}
	if p.Home {
		return PaddockGitHub{}, errHomeGitHub
	}
	if id != github.None && m.PaddockOf(p) != "" && !fresh {
		return PaddockGitHub{}, ErrFreshPaddock
	}
	if err := m.gh.SetProject(a.ID, projectID, id); err != nil {
		return PaddockGitHub{}, err
	}
	pd := m.PaddockOf(p)
	g, ok := m.ghPaddocks()
	if pd == "" || !ok {
		return PaddockGitHub{}, nil
	}
	pad, _ := m.st.Paddock(pd)
	used := g.UsedIn(a.ID, projectID)
	f := m.fitNow(g, a.ID, pad, used, false)
	d := map[string]any{"conn": id, "paddock": pd, "state": f.State}
	if c, ok := connStatus(g, a.ID, used); ok {
		d["login"] = c.Login
	}
	// The user's own: a group's owners see only whether members'
	// connections fit its paddocks, never which they are.
	m.record(a, audit.Entry{Action: audit.ProjectGitHub, Scope: audit.ScopePersonal, User: a.ID, Target: "project:" + p.ID, Detail: d})
	return f, nil
}

// PaddockProject: the project is in a paddock other than the default one
// (one the user can see), for the server's passkey checks.
func (m *Manager) PaddockProject(uid, projectID string) bool {
	p, ok := m.st.Project(projectID)
	return ok && m.ProjectVisible(uid, p) && m.PaddockOf(p) != ""
}
