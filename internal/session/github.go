package session

import "errors"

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
// can see: a connection's id, github.None, or "" (their default).
func (m *Manager) SetGitHubProject(uid, projectID, id string) error {
	if m.gh == nil {
		return errNoGitHub
	}
	p, ok := m.st.Project(projectID)
	if !ok || !m.ProjectVisible(uid, p) {
		return ErrNotFound
	}
	return m.gh.SetProject(uid, projectID, id)
}
