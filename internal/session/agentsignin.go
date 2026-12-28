package session

import (
	"errors"
	"log"
	"os"
	"strconv"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Antigravity's and OpenCode's sign-ins, kept for all of a user's
// projects in a paddock (sandbox/antigravity.go, sandbox/opencode.go,
// sandbox/signins.go) and managed under Settings → Agent accounts for the
// default paddock, and on its page for another (server/agentsignin.go).

// What an Antigravity or OpenCode agent in a container says when it isn't
// signed in, or has no model it can use; "In" ones, in a paddock.
const (
	signInAntigravity   = "Antigravity isn't signed in. Sign in under Settings → Agent accounts → Antigravity, with Google or a Gemini API key: it is kept for all of your projects. Then send your message again."
	signInOpenCode      = "OpenCode has no model provider it can use, or the provider refused its key. Add or replace it under Settings → Agent accounts → OpenCode (an API key), or run `opencode auth login` in a terminal: either is kept for all of your projects. Then send your message again."
	signInAntigravityIn = "Antigravity isn't signed in for this paddock: each paddock has its own sign-ins. Sign in on the paddock's page (Settings → Paddocks), under Agent sign-ins, with Google or a Gemini API key. Then send your message again."
	signInOpenCodeIn    = "OpenCode has no model provider it can use in this paddock, or the provider refused its key: each paddock has its own sign-ins. Add or replace it on the paddock's page (Settings → Paddocks), under Agent sign-ins, or run `opencode auth login` in a terminal of a project there. Then send your message again."
)

// acpSignIn is how an ACP agent in a container is to start for its owner.
type acpSignIn struct {
	envFiles []string // after the owner's own (sandbox.ExecWith)
	method   string   // the ACP sign-in method to ask for
	hint     string   // what it says when it isn't signed in
	// fp tells the sign-in it starts with from a later one (see
	// renewForSignIn).
	fp string
	// err: it mustn't start (it would use a sign-in the owner removed).
	err error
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
		var stale *sandbox.StaleOpenCodeError
		if err := m.syncOpenCode(projectID, uid); errors.As(err, &stale) {
			return acpSignIn{err: err}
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

// syncOpenCode readies OpenCode's sign-ins in the user's container for the
// project (sandbox.SyncOpenCode), and tells their pages when a sign-in made
// in OpenCode there became theirs.
func (m *Manager) syncOpenCode(projectID, uid string) error {
	changed, err := m.sb.SyncOpenCode(projectID, uid)
	if err != nil {
		log.Printf("opencode sign-ins of %s in %s: %v", uid, projectID, err)
	}
	if changed && m.AgentAccountsChanged != nil {
		m.AgentAccountsChanged(uid)
	}
	return err
}

// SyncOpenCodeAsync is syncOpenCode for a terminal in the user's container
// for the project: an OpenCode started there has their providers, and (once
// the terminal closes: until) one they signed in to there is theirs in all
// of their projects.
func (m *Manager) SyncOpenCodeAsync(p model.Project, uid string, until <-chan struct{}) {
	if m.sb == nil || !p.Isolated() {
		return
	}
	go func() {
		if until != nil {
			<-until
		}
		m.goBg(func() {
			if m.sb.Running(p.ID, uid) {
				_ = m.syncOpenCode(p.ID, uid)
			}
		})
	}()
}

// OpenCodeChanged brings a change of the user's OpenCode providers to
// their running containers (an OpenCode started in a terminal uses them
// too). Their sessions' agents get it as they start.
func (m *Manager) OpenCodeChanged(s sandbox.SignIns) {
	if m.sb != nil {
		m.goBg(func() { m.sb.SyncOpenCodeRunning(s) })
		m.tellOpenCodeModels(s.User, "") // (of all their projects)
	}
}

// shareOpenCodeTokens passes on the sign-ins that OpenCode renews while it
// runs (a provider may take the old token only once): those renewed in this
// session's container to the owner's other projects, when its turn ends,
// and those renewed elsewhere to it, before its next.
func (r *Runtime) shareOpenCodeTokens(turnEnded bool) {
	sess, ok := r.m.st.Session(r.id)
	if !ok || sess.Agent != "opencode" || r.m.sb == nil {
		return
	}
	in := r.m.signInsOf(sess)
	now := r.m.sb.OpenCodeTokens(in)
	r.mu.Lock()
	own, had := r.signInOwn, r.openCodeTokens
	r.mu.Unlock()
	if !own || now == "" || !turnEnded && now == had {
		return
	}
	_ = r.m.syncOpenCode(sess.ProjectID, sess.Owner)
	now = r.m.sb.OpenCodeTokens(in)
	r.mu.Lock()
	r.openCodeTokens = now
	r.mu.Unlock()
}

// openCodeLeft is how many conversations the session's OpenCode 2 still has
// to take over from OpenCode 1 (agent.Config.ToTakeOver).
func (m *Manager) openCodeLeft(p model.Project, owner, bin string, env []string) func() (int, error) {
	if p.Isolated() {
		return func() (int, error) { return m.sb.OpenCodeLeft(p.ID, owner) }
	}
	return func() (int, error) { return sandbox.HostOpenCodeLeft(bin, append(os.Environ(), env...)) }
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
	return agent.Config{
		Bin: antigravityBin,
		Cwd: sandbox.Home,
		Wrap: func(argv []string, dir string) ([]string, func(string)) {
			return sb.ExecBare(pid, uid, dir, execID, argv)
		},
	}, home.ID, nil
}
