package session

import "github.com/tattsun/collie/internal/sandbox"

// OldMemory is what the members of a group project shared as Claude's
// memory before each got their own (see sandbox.OldMemory). Only those who
// manage the project read it, to move what is still useful into the
// repository's CLAUDE.md: what one member's agent noted there may be about
// that member, which is why it isn't shared any more.
func (m *Manager) OldMemory(a Actor, id string) (sandbox.OldMemory, error) {
	if err := m.mayManageOldMemory(a, id); err != nil {
		return sandbox.OldMemory{}, err
	}
	return m.sb.OldMemory(id)
}

// EmptyOldMemory deletes it.
func (m *Manager) EmptyOldMemory(a Actor, id string) error {
	if err := m.mayManageOldMemory(a, id); err != nil {
		return err
	}
	return m.sb.EmptyOldMemory(id)
}

func (m *Manager) mayManageOldMemory(a Actor, id string) error {
	p, err := m.visibleProject(a.ID, id)
	if err != nil || m.sb == nil {
		return ErrNotFound
	}
	if !m.ProjectManageable(a.ID, p) {
		return ErrForbidden
	}
	return nil
}
