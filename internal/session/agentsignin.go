package session

import (
	"errors"
	"log"
	"strconv"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Antigravity's and OpenCode's sign-ins, kept for all of a user's
// projects in a paddock (sandbox/antigravity.go, sandbox/opencode.go,
// sandbox/signins.go) and managed under Account → Agent accounts for the
// default paddock, and on its page for another (server/agentsignin.go).

// What an Antigravity or OpenCode agent in a container says when it isn't
// signed in, or has no model it can use; "In" ones, in a paddock.
const (
	signInAntigravity   = "Antigravity isn't signed in. Sign in under Account → Agent accounts → Antigravity, with Google or a Gemini API key: it is kept for all of your projects. Then send your message again."
	signInOpenCode      = "OpenCode has no model provider it can use. Add one under Account → Agent accounts → OpenCode (an API key), or run `opencode auth login` in a terminal: either is kept for all of your projects. Then send your message again."
	signInAntigravityIn = "Antigravity isn't signed in for this paddock: each paddock has its own sign-ins. Sign in on the paddock's page (Account → Paddocks), under Agent sign-ins, with Google or a Gemini API key. Then send your message again."
	signInOpenCodeIn    = "OpenCode has no model provider it can use in this paddock: each paddock has its own sign-ins. Add one on the paddock's page (Account → Paddocks), under Agent sign-ins, or run `opencode auth login` in a terminal of a project there. Then send your message again."
)

// acpSignIn is how an ACP agent in a container is to start for its owner.
type acpSignIn struct {
	envFiles []string // after the owner's own (sandbox.ExecWith)
	method   string   // the ACP sign-in method to ask for
	hint     string   // what it says when it isn't signed in
	// fp tells the sign-in it starts with from a later one (see
	// renewForSignIn).
	fp string
}

// prepareACPSignIn readies the user's container home for the project for
// an ACP agent: their sign-in for it.
func (m *Manager) prepareACPSignIn(agentName, projectID, uid string) acpSignIn {
	s := m.sb.SignInsOf(projectID, uid)
	switch agentName {
	case "antigravity":
		st, err := m.sb.PrepareAntigravity(projectID, uid)
		if err != nil {
			log.Printf("prepare antigravity for %s: %v", uid, err)
		}
		if st.Adopted && m.AgentAccountsChanged != nil {
			m.AgentAccountsChanged(uid) // (new to their pages)
		}
		hint := signInAntigravity
		if s.Paddock != "" {
			hint = signInAntigravityIn
		}
		return acpSignIn{envFiles: st.EnvFiles, method: st.AuthMethod, hint: hint, fp: m.acpSignInFP(agentName, s)}
	case "opencode":
		if err := m.sb.PrepareOpenCode(projectID, uid); err != nil {
			log.Printf("prepare opencode for %s: %v", uid, err)
		}
		hint := signInOpenCode
		if s.Paddock != "" {
			hint = signInOpenCodeIn
		}
		return acpSignIn{hint: hint, fp: m.acpSignInFP(agentName, s)}
	}
	return acpSignIn{}
}

// acpSignInFP is what an ACP agent of the user's started with that it
// keeps: Antigravity its sign-in, OpenCode the providers it has keys for
// (it reads sign-ins' renewed tokens as it goes).
func (m *Manager) acpSignInFP(agentName string, s sandbox.SignIns) string {
	if m.sb == nil {
		return ""
	}
	switch agentName {
	case "antigravity":
		if l, ok := m.sb.AntigravityLoginFor(s); ok {
			return l.Kind + "-" + strconv.FormatInt(l.At, 10)
		}
	case "opencode":
		return m.sb.OpenCodeAuthFingerprintFor(s)
	}
	return ""
}

// renewForSignIn says whether the session's Antigravity or OpenCode agent
// is to start again before its next message: its owner's sign-in for it
// changed since it started (signed in again or out, a provider added or
// removed), and it keeps the one it read. Not while it works.
func (r *Runtime) renewForSignIn() bool {
	r.mu.Lock()
	own, fp := r.signInOwn, r.signInFP
	r.mu.Unlock()
	if !own {
		return false
	}
	sess, ok := r.m.st.Session(r.id)
	if !ok || len(sess.Tasks) > 0 || sess.Status == model.StatusRunning || sess.Status == model.StatusWaiting {
		return false
	}
	return r.m.acpSignInFP(sess.Agent, r.m.signInsOf(sess)) != fp
}

// antigravityBin is where the image installs Antigravity: root's, so the
// Home agent can't put a program of its own there (a PATH could find
// one in the home).
const antigravityBin = "/usr/local/bin/agy"

// AntigravityLoginConfig prepares `agy acp --login` in the user's Home
// container in a paddock ("" the default one) for signing Antigravity in
// there with Google, from Account or the paddock's page
// (server/agentsignin.go); homeID is the Home project, where it writes
// the sign-in (sandbox.AdoptAntigravitySignIn takes it from there, for
// that paddock). It runs without the user's environment files: signing in
// needs none of their tokens. (It isn't an agent at work: what keeps
// Antigravity out of a paddock's Home, its web search from Google's
// servers, isn't part of signing in.)
func (m *Manager) AntigravityLoginConfig(a Actor, paddock, execID string) (cfg agent.Config, homeID string, err error) {
	if m.sb == nil || !m.sb.Available() {
		return agent.Config{}, "", errors.New("signing in from here needs podman on the server — run `agy acp --login` in a terminal on the server instead")
	}
	if !m.paddockSeen(a.ID, paddock) {
		return agent.Config{}, "", ErrNotFound
	}
	home, err := m.EnsureHomeIn(a, paddock)
	if err != nil {
		return agent.Config{}, "", err
	}
	if err := m.EnsureContainer(home, a.ID); err != nil {
		return agent.Config{}, "", err
	}
	// (Ended by sandbox.AdoptAntigravitySignIn or EndAntigravityLogin.)
	if err := m.sb.ReadyAntigravityLogin(home.ID, a.ID); err != nil {
		return agent.Config{}, "", err
	}
	sb, pid, uid := m.sb, home.ID, a.ID
	// On an allowlist, the container reaches Google's sign-in only while
	// Antigravity signs in there (sandbox.googleHosts).
	sb.GoogleForSignIn(pid, uid)
	return agent.Config{
		Bin: antigravityBin,
		Cwd: sandbox.Home,
		Wrap: func(argv []string, dir string) ([]string, func(string)) {
			return sb.ExecBare(pid, uid, dir, execID, argv)
		},
	}, home.ID, nil
}
