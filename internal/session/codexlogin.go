package session

import (
	"errors"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// CodexLoginConfig prepares a `codex app-server` in the user's Home
// container in a paddock ("" the default one) for signing Codex in there,
// from Account or the paddock's page (server/codexlogin.go). There,
// ~/.codex/auth.json links to the login all of the user's containers in
// that paddock share, and Codex writes through the link; the config Codex
// reads is the one an agent there gets (an admin's settings for signing
// in apply). It runs without the user's environment files: signing in
// needs none of their tokens.
func (m *Manager) CodexLoginConfig(a Actor, paddock, execID string) (agent.Config, error) {
	if m.sb == nil || !m.sb.Available() {
		return agent.Config{}, errors.New("signing in from here needs podman on the server — run `codex login --device-auth` in a terminal on the server instead")
	}
	if !m.paddockSeen(a.ID, paddock) {
		return agent.Config{}, ErrNotFound
	}
	home, err := m.EnsureHomeIn(a, paddock)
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
// replaced since the agent started. In a paddock, its own login is the
// one (sandbox/signins.go), and the notices say so: "In" ones.
const (
	noticeCodexNotSignedIn   = "Codex isn't signed in. Sign in under Settings → Agent accounts → Codex; it is kept for all of your projects."
	noticeCodexChanged       = "OpenAI refused the Codex sign-in this agent started with, and yours has changed since. Send your message again to use the one you have now."
	noticeCodexNotSignedInIn = "Codex isn't signed in for this paddock: each paddock has its own sign-ins. Sign in on the paddock's page (Settings → Paddocks), under Agent sign-ins."
	noticeCodexRefusedIn     = "OpenAI refused your Codex sign-in for this paddock: it may have ended or been signed out, or the API key may be wrong. Sign in again on the paddock's page (Settings → Paddocks), under Agent sign-ins."
)

// codexLoginAt is when the Codex login of the sign-ins was written (ms), or
// 0.
func (m *Manager) codexLoginAt(s sandbox.SignIns) int64 {
	if m.sb == nil {
		return 0
	}
	l, _ := m.sb.CodexLoginFor(s)
	return l.At
}

// codexRefused is told that OpenAI refused the credentials of a Codex
// agent of the user's in a container, which started with the login of the
// sign-ins written at (ms; 0: none). It notes the refusal against that
// login while it is theirs, and says what to do ("": the agent's own
// notice does, which is about the default paddock's login).
func (m *Manager) codexRefused(s sandbox.SignIns, at int64) string {
	if m.sb == nil {
		return ""
	}
	refusedIn := ""
	if s.Paddock != "" {
		refusedIn = noticeCodexRefusedIn
	}
	l, ok := m.sb.CodexLoginFor(s)
	switch {
	case l.At != at:
		// Codex keeps the login it read; the next message starts it
		// again (Runtime.renewForCodex).
		return noticeCodexChanged
	case !ok && m.sb.CodexElsewiseFor(s):
		return refusedIn // (a key of their own, say)
	case !ok && s.Paddock != "":
		return noticeCodexNotSignedInIn
	case !ok:
		return noticeCodexNotSignedIn
	case m.sb.CodexElsewiseFor(s):
		// Which of the two OpenAI refused can't be told: the login stays
		// as it is.
		return refusedIn
	}
	if m.sb.MarkCodexRefusedFor(s, at) && m.CodexChanged != nil {
		m.CodexChanged(s.User)
	}
	return refusedIn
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
	return r.m.codexLoginAt(r.m.signInsOf(sess)) != at
}

// signInsOf are the agent sign-ins the session's agent uses: its owner's,
// in its project's paddock (sandbox/signins.go).
func (m *Manager) signInsOf(sess model.Session) sandbox.SignIns {
	if m.sb == nil {
		return sandbox.SignIns{User: sess.Owner}
	}
	return m.sb.SignInsOf(sess.ProjectID, sess.Owner)
}
