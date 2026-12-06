package session

import (
	"errors"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// CodexLoginConfig prepares a `codex app-server` in the user's Home
// container for signing Codex in from Account (server/codexlogin.go).
// There, ~/.codex/auth.json links to the login all of the user's
// containers share, and Codex writes through the link; the config Codex
// reads is the user's effective one, as an agent's (an admin's settings
// for signing in apply). It runs without the user's environment files:
// signing in needs none of their tokens.
func (m *Manager) CodexLoginConfig(a Actor, execID string) (agent.Config, error) {
	if m.sb == nil || !m.sb.Available() {
		return agent.Config{}, errors.New("signing in from here needs podman on the server — run `codex login --device-auth` in a terminal on the server instead")
	}
	home, err := m.EnsureHome(a)
	if err != nil {
		return agent.Config{}, err
	}
	if err := m.EnsureContainer(home, a.ID); err != nil {
		return agent.Config{}, err
	}
	if err := m.sb.PrepareCodex(home.ID, a.ID); err != nil {
		return agent.Config{}, err
	}
	sb, pid, uid := m.sb, home.ID, a.ID
	return agent.Config{
		Bin: "codex",
		Cwd: home.Path,
		Wrap: func(argv []string, dir string) ([]string, func(string)) {
			return sb.ExecBare(pid, uid, dir, execID, argv)
		},
	}, nil
}

// The notices for a Codex agent in a container that OpenAI turned away:
// without any login of the user's to refuse, and with one they have
// replaced since the agent started.
const (
	noticeCodexNotSignedIn = "Codex isn't signed in. Sign in under Account → Agent accounts → Codex; it is kept for all of your projects."
	noticeCodexChanged     = "OpenAI refused the Codex sign-in this agent started with, and yours has changed since. Send your message again to use the one you have now."
)

// codexLoginAt is when uid's Codex login was written (ms), or 0.
func (m *Manager) codexLoginAt(uid string) int64 {
	if m.sb == nil {
		return 0
	}
	l, _ := m.sb.CodexLoginOf(uid)
	return l.At
}

// codexRefused is told that OpenAI refused the credentials of a Codex
// agent of uid's in a container, which started with the login written at
// (ms; 0: none). It notes the refusal against that login while it is
// theirs, and says what to do ("": the agent's own notice does).
func (m *Manager) codexRefused(uid string, at int64) string {
	if m.sb == nil {
		return ""
	}
	l, ok := m.sb.CodexLoginOf(uid)
	switch {
	case l.At != at:
		// Codex keeps the login it read; the next message starts it
		// again (Runtime.renewForCodex).
		return noticeCodexChanged
	case !ok && m.sb.CodexElsewise(uid):
		return "" // (a key of their own, say)
	case !ok:
		return noticeCodexNotSignedIn
	case m.sb.CodexElsewise(uid):
		// Which of the two OpenAI refused can't be told: the login stays
		// as it is.
		return ""
	}
	if m.sb.MarkCodexRefused(uid, at) && m.CodexChanged != nil {
		m.CodexChanged(uid)
	}
	return ""
}

// renewForCodex says whether the session's Codex agent is to start again
// before its next message: the owner's Codex login changed since it
// started (signed in again or out, or renewed by another of their
// agents), and Codex keeps the one it read. Not while it works.
func (r *Runtime) renewForCodex() bool {
	r.mu.Lock()
	own, at := r.codexOwn, r.codexAt
	r.mu.Unlock()
	if !own {
		return false
	}
	sess, ok := r.m.st.Session(r.id)
	if !ok || len(sess.Tasks) > 0 || sess.Status == model.StatusRunning || sess.Status == model.StatusWaiting {
		return false
	}
	return r.m.codexLoginAt(sess.Owner) != at
}
