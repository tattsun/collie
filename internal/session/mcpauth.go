package session

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Signing a session's agent in to an MCP server that asks its user to sign
// in (Session.MCPAuth, see agent.MCPSigner). The session's owner opens the
// server's sign-in page; their browser comes back to Collie's page, which
// hands Collie what it brought (MCPReturn). A server that only takes
// localhost sends the browser to an address that doesn't load: the owner
// pastes that address into the session instead (MCPPaste). The agent keeps
// the sign-in with its other credentials, in the owner's home in the
// project's container. A connector of the owner's claude.ai account is
// signed in to on claude.ai, which keeps it and sends nothing back: the
// owner says when it is done (MCPReconnect).

// mcpSignInTTL is how long a sign-in waits for the browser to come back.
const mcpSignInTTL = 15 * time.Minute

// mcpSignIn is a sign-in waiting for the browser to come back to redirect.
type mcpSignIn struct {
	sid, server, uid string
	redirect         string
	at               time.Time
}

var (
	errMCPNoAgent  = errors.New("the agent isn't running anymore: send it a message, and sign in once it says it needs to")
	errMCPNoSignIn = errors.New("this agent can't sign in to MCP servers from Collie")
	// ErrMCPNotWaiting: the browser came back to no sign-in that waits.
	ErrMCPNotWaiting = errors.New("this sign-in isn't waiting anymore (it may have taken too long): start it again in the session")
	// ErrMCPOtherUser: the browser came back to a sign-in someone else
	// started. It is ended: such a link may be a lure.
	ErrMCPOtherUser = errors.New("someone else started this sign-in, so it was cancelled")
)

// mcpSigner returns the agent of a session a acts on, which must be
// running and able to sign in.
func (m *Manager) mcpSigner(a Actor, sid string) (agent.MCPSigner, *Runtime, error) {
	sess, err := m.ownSession(a.ID, sid)
	if err != nil {
		return nil, nil, err
	}
	if !m.sessionDrivable(sess) {
		return nil, nil, errOwnerGone
	}
	if err := m.hostCheck(a, sess); err != nil {
		return nil, nil, err
	}
	r, err := m.runtime(sid)
	if err != nil {
		return nil, nil, err
	}
	d := r.driver()
	if d == nil {
		return nil, nil, errMCPNoAgent
	}
	s, ok := d.(agent.MCPSigner)
	if !ok {
		return nil, nil, errMCPNoSignIn
	}
	return s, r, nil
}

// MCPSignIn starts signing the session's agent in to an MCP server.
// redirect is Collie's page for the browser to come back to.
func (m *Manager) MCPSignIn(a Actor, sid, server, redirect string) (agent.MCPAuth, error) {
	server = strings.TrimSpace(server)
	if server == "" {
		return agent.MCPAuth{}, errors.New("no MCP server given")
	}
	d, r, err := m.mcpSigner(a, sid)
	if err != nil {
		return agent.MCPAuth{}, err
	}
	auth, err := d.MCPSignIn(server, redirect)
	if err != nil {
		return auth, err
	}
	m.mcpMu.Lock()
	m.pruneMCPLocked()
	// The agent has one sign-in to a server going at a time: a new one
	// replaces the last.
	for st, f := range m.mcpSignIns {
		if f.sid == sid && f.server == server {
			delete(m.mcpSignIns, st)
		}
	}
	if auth.URL != "" && !auth.Local && !auth.NoCallback && auth.State != "" {
		m.mcpSignIns[auth.State] = &mcpSignIn{sid: sid, server: server, uid: a.ID, redirect: redirect, at: time.Now()}
	}
	m.mcpMu.Unlock()
	if auth.URL == "" {
		// Signed in already, elsewhere: connected again.
		r.sinkPut(mcpSignedIn(server))
	}
	return auth, nil
}

// MCPReturn finishes a sign-in with the query string the browser came back
// to Collie's page with, and returns its session and server.
func (m *Manager) MCPReturn(a Actor, query string) (sid, server string, err error) {
	q, err := url.ParseQuery(strings.TrimPrefix(query, "?"))
	if err != nil || q.Get("state") == "" {
		return "", "", errors.New("the sign-in sent nothing back")
	}
	m.mcpMu.Lock()
	m.pruneMCPLocked()
	f := m.mcpSignIns[q.Get("state")]
	if f != nil {
		// One try: the agent's sign-in takes its code once.
		delete(m.mcpSignIns, q.Get("state"))
	}
	m.mcpMu.Unlock()
	if f == nil {
		return "", "", ErrMCPNotWaiting
	}
	if f.uid != a.ID {
		return "", "", ErrMCPOtherUser
	}
	return f.sid, f.server, m.mcpFinish(a, f.sid, f.server, f.redirect+"?"+strings.TrimPrefix(query, "?"))
}

// MCPPaste finishes signing the session's agent in to server with the
// address the browser came back to, pasted by the user.
func (m *Manager) MCPPaste(a Actor, sid, server, addr string) error {
	server, addr = strings.TrimSpace(server), strings.TrimSpace(addr)
	if server == "" {
		return errors.New("no MCP server given")
	}
	err := m.mcpFinish(a, sid, server, addr)
	if err == nil {
		m.mcpMu.Lock()
		for st, f := range m.mcpSignIns {
			if f.sid == sid && f.server == server {
				delete(m.mcpSignIns, st)
			}
		}
		m.mcpMu.Unlock()
	}
	return err
}

// MCPReconnect connects the session's agent to a server after a sign-in
// that nothing comes back from (agent.MCPAuth.NoCallback): the user says
// when they are done.
func (m *Manager) MCPReconnect(a Actor, sid, server string) error {
	server = strings.TrimSpace(server)
	if server == "" {
		return errors.New("no MCP server given")
	}
	d, r, err := m.mcpSigner(a, sid)
	if err != nil {
		return err
	}
	if err := d.MCPReconnect(server); err != nil {
		return err
	}
	r.sinkPut(mcpSignedIn(server))
	return nil
}

func (m *Manager) mcpFinish(a Actor, sid, server, addr string) error {
	d, r, err := m.mcpSigner(a, sid)
	if err != nil {
		return err
	}
	if err := d.MCPFinish(server, addr); err != nil {
		return err
	}
	r.sinkPut(mcpSignedIn(server))
	return nil
}

func mcpSignedIn(server string) *model.Item {
	return &model.Item{ID: model.NewID(), Kind: model.KindNotice, Done: true,
		Text: "Signed in to " + server + ". The agent can use it now."}
}

// pruneMCPLocked forgets the sign-ins that waited too long. m.mcpMu must
// be held.
func (m *Manager) pruneMCPLocked() {
	if m.mcpSignIns == nil {
		m.mcpSignIns = map[string]*mcpSignIn{}
	}
	for st, f := range m.mcpSignIns {
		if time.Since(f.at) > mcpSignInTTL {
			delete(m.mcpSignIns, st)
		}
	}
}
