package session

import (
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// A sealed session's agent (CreateSessionReq.Seal) runs in a view of its
// container of its own (sandbox.SealPrefix, package seal), with a tools
// socket of its own: the one the container's other agents share would let
// it name another session of its owner's, and get that one's issue tools.
// Its own serves only it, and it gets no issue tools at all.

// errSealOld: the container lacks what sealing the agent off needs.
var errSealOld = errors.New("this project's container is from before Collie could seal an agent off; it is made again once nothing in it is at work")

// sealedSockName is a sealed session's own tools socket, in its scope's
// folder (CollieRunDir in the container).
func sealedSockName(sid string) string { return "s-" + sid }

// sealPrefix is the command line that runs a command (which follows it)
// in the view s's agent has, in its container; it starts the session's
// tools socket.
func (m *Manager) sealPrefix(p model.Project, s model.Session) ([]string, error) {
	if !p.Isolated() || m.sb == nil {
		return nil, errors.New("a session is sealed off only in a container")
	}
	if m.sb.ToolsMissing(p.ID, s.Owner) {
		return nil, errSealOld
	}
	sock, err := m.sealedToolSocket(s)
	if err != nil {
		return nil, err
	}
	// The owner's other sessions' folders the container has besides the
	// project folder and the worktrees (sandbox.Spec.SessionDirs).
	var hide []string
	for _, o := range m.st.Sessions() {
		if o.ProjectID == p.ID && o.Owner == s.Owner && o.ID != s.ID {
			hide = append(hide, o.Cwd)
		}
	}
	return m.sb.SealPrefix(p, s.Owner, sandbox.SealArgs{Session: s.ID, Agent: s.Agent, Worktree: s.Cwd, OwnRepo: s.OwnRepo,
		Socket: sock, Hide: hide})
}

// sealedToolSocket starts a sealed session's own tools socket (once per
// process) and returns its name.
func (m *Manager) sealedToolSocket(s model.Session) (string, error) {
	sc := toolScope{uid: s.Owner, project: s.ProjectID}
	// The folder the container has at CollieRunDir.
	dir, err := m.toolSocket(sc)
	if err != nil {
		return "", err
	}
	name := sealedSockName(s.ID)
	m.homeMu.Lock()
	defer m.homeMu.Unlock()
	key := sc.key() + "/" + name
	if m.toolLn[key] != nil {
		return name, nil
	}
	sock := filepath.Join(dir, name)
	_ = os.Remove(sock) // left over from an earlier run
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return "", err
	}
	_ = os.Chmod(sock, 0o600)
	m.toolLn[key] = ln
	sid := s.ID
	go m.acceptTools(ln, func() *toolConn { return &toolConn{scope: sc, session: sid, sealed: true} })
	return name, nil
}

// dropSealed stops a sealed session's tools socket and deletes the home
// and temporary files it had in the container: once its worktree is gone
// (or it is deleted). If it goes on later, its agent starts a new
// conversation.
func (m *Manager) dropSealed(p model.Project, s model.Session) {
	if !s.Sealed {
		return
	}
	sc := toolScope{uid: s.Owner, project: s.ProjectID}
	name := sealedSockName(s.ID)
	m.homeMu.Lock()
	if ln := m.toolLn[sc.key()+"/"+name]; ln != nil {
		_ = ln.Close()
		delete(m.toolLn, sc.key()+"/"+name)
		_ = os.Remove(filepath.Join(m.toolDir(sc), name))
	}
	m.homeMu.Unlock()
	if m.sb == nil || !p.Isolated() {
		return
	}
	if err := m.sb.RemoveSealed(p.ID, s.Owner, s.ID); err != nil {
		log.Printf("session %s: remove its sealed home: %v", s.ID, err)
	}
}
