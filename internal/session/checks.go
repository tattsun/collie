package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Checks: the project's check command (its tests, say), run on a
// session's committed work in a new container (sandbox.RunCheck), when
// the session's owner asks. It shows whether the work passes from a clean
// clone, without what the agent installed or left in its container, its
// accounts or the project's secrets. A session keeps its latest few runs
// and what they printed.

const (
	maxChecks       = 3
	checkTimeout    = 30 * time.Minute
	maxCheckCommand = 2000
	// What a check's log keeps of what the command printed: the start, up
	// to checkLogMax, and then the end, up to checkLogTail.
	checkLogMax  = 4 << 20
	checkLogTail = 256 << 10
	// What CheckLog shows of it: the end.
	checkLogShown = 64 << 10
)

var (
	errNoCheckCommand = errors.New("this project has no check command; its managers set one in the project's settings")
	errCheckRunning   = errors.New("a check of this session is running already")
	errCheckNoGit     = errors.New("checks are for projects in a Git repository")
	errCheckNoPodman  = errors.New("checks run in a container, and podman is not installed on the server")
	errCheckNoBranch  = errors.New("this session's worktree has no branch to check")
	errNoCheck        = fmt.Errorf("%w: no such check", ErrNotFound)
)

// Why a check ended without a result (Check.Error).
const (
	checkTimedOut    = "it took longer than 30 minutes"
	checkStopped     = "stopped"
	checkInterrupted = "Collie restarted while it ran"
)

func (m *Manager) checksDir(sid string) string { return filepath.Join(m.st.Dir(), "checks", sid) }

var checkIDRe = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

func (m *Manager) checkLogPath(sid, cid string) (string, error) {
	if !checkIDRe.MatchString(cid) {
		return "", errNoCheck
	}
	return filepath.Join(m.checksDir(sid), cid+".log"), nil
}

// StartCheck runs the project's check command on the session's committed
// work: its worktree's branch, or what the project folder has checked out.
// Only the session's owner starts one, one at a time.
func (m *Manager) StartCheck(a Actor, sid string) (model.Check, error) {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return model.Check{}, err
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok {
		return model.Check{}, ErrNotFound
	}
	cmd := strings.TrimSpace(p.CheckCommand)
	switch {
	case !p.Git:
		return model.Check{}, errCheckNoGit
	case cmd == "":
		return model.Check{}, errNoCheckCommand
	case m.checkRunner == nil && (m.sb == nil || !m.sb.Available()):
		return model.Check{}, errCheckNoPodman
	case s.Worktree && s.Branch == "":
		return model.Check{}, errCheckNoBranch
	}
	if err := m.diskFull(); err != nil {
		return model.Check{}, err
	}
	c := model.Check{ID: model.NewID(), Status: model.CheckRunning, Command: cmd, StartedAt: model.NowMs()}
	var busy bool
	var dropped []string
	ns, ok := m.updateSession(sid, func(x *model.Session) {
		for _, o := range x.Checks {
			if o.Status == model.CheckRunning {
				busy = true
				return
			}
		}
		list := append([]model.Check{c}, x.Checks...)
		for _, o := range list[min(len(list), maxChecks):] {
			dropped = append(dropped, o.ID)
		}
		x.Checks = list[:min(len(list), maxChecks)]
	})
	switch {
	case !ok:
		return model.Check{}, ErrNotFound
	case busy:
		return model.Check{}, errCheckRunning
	}
	for _, id := range dropped {
		if path, err := m.checkLogPath(sid, id); err == nil {
			_ = os.Remove(path)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.checkMu.Lock()
	if m.checkStop == nil {
		m.checkStop = map[string]context.CancelFunc{}
	}
	m.checkStop[c.ID] = cancel
	m.checkMu.Unlock()
	m.goBg(func() {
		defer func() {
			m.checkMu.Lock()
			delete(m.checkStop, c.ID)
			m.checkMu.Unlock()
			cancel()
		}()
		m.runCheck(ctx, p, ns, c)
	})
	return c, nil
}

// StopCheck ends a check of the session's that is running.
func (m *Manager) StopCheck(a Actor, sid, cid string) error {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return err
	}
	for _, c := range s.Checks {
		if c.ID != cid {
			continue
		}
		m.checkMu.Lock()
		stop := m.checkStop[cid]
		m.checkMu.Unlock()
		if stop != nil {
			stop()
		}
		return nil
	}
	return errNoCheck
}

// stopChecks ends the session's running checks (it is being deleted).
func (m *Manager) stopChecks(s model.Session) {
	m.checkMu.Lock()
	defer m.checkMu.Unlock()
	for _, c := range s.Checks {
		if stop := m.checkStop[c.ID]; stop != nil {
			stop()
		}
	}
}

func (m *Manager) runCheck(ctx context.Context, p model.Project, s model.Session, c model.Check) {
	stop := m.bg.stopped()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var closing atomic.Bool
	go func() {
		select {
		case <-stop:
			closing.Store(true)
			cancel()
		case <-ctx.Done():
		}
	}()
	res, err := m.checkIn(ctx, p, s, c)
	switch {
	case err == nil:
	case ctx.Err() != nil && (closing.Load() || m.shutdown.Load()):
		err = errors.New(checkInterrupted)
	case ctx.Err() != nil:
		err = errors.New(checkStopped)
	case errors.Is(err, context.DeadlineExceeded):
		err = errors.New(checkTimedOut)
	}
	why := ""
	if err != nil {
		// It can end with what the run printed (the clone failing): masked
		// like the log, as everyone who sees the session reads it.
		why = m.redactorFor(s).text(err.Error())
	}
	_, ok := m.updateSession(s.ID, func(x *model.Session) {
		list := make([]model.Check, len(x.Checks))
		copy(list, x.Checks)
		for i := range list {
			if list[i].ID != c.ID {
				continue
			}
			d := &list[i]
			d.Commit, d.Exit, d.EndedAt = res.Commit, res.Exit, model.NowMs()
			switch {
			case err != nil:
				d.Status, d.Error = model.CheckError, why
			case res.Exit == 0:
				d.Status = model.CheckPassed
			default:
				d.Status = model.CheckFailed
			}
		}
		x.Checks = list
	})
	if !ok { // deleted meanwhile
		_ = os.RemoveAll(m.checksDir(s.ID))
	}
}

// checkIn waits for the project's image and runs the check, its output
// going to the check's log.
func (m *Manager) checkIn(ctx context.Context, p model.Project, s model.Session, c model.Check) (sandbox.CheckResult, error) {
	cs := sandbox.CheckSpec{Project: p, Command: c.Command, Timeout: checkTimeout}
	if s.Worktree {
		cs.Rev = s.Branch
		if s.OwnRepo && m.sb != nil {
			cs.OwnRepo = m.sb.OwnRepoOnServer(p.ID, s.Owner)
		}
	}
	path, err := m.checkLogPath(s.ID, c.ID)
	if err != nil {
		return sandbox.CheckResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return sandbox.CheckResult{}, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return sandbox.CheckResult{}, err
	}
	lw := &checkLog{w: f, max: checkLogMax, tail: checkLogTail}
	defer func() {
		lw.finish()
		if err := f.Close(); err != nil {
			log.Printf("session %s: check log: %v", s.ID, err)
		}
	}()
	cs.Log = lw
	if m.checkRunner != nil {
		return m.checkRunner(ctx, cs)
	}
	if cs.Image, err = m.sb.WaitImage(p.Image, checkTimeout, nil); err != nil {
		return sandbox.CheckResult{}, err
	}
	return m.sb.RunCheck(ctx, cs)
}

// endInterruptedChecks: the checks that were running when Collie stopped
// ended with it.
func (m *Manager) endInterruptedChecks() {
	now := model.NowMs()
	for _, s := range m.st.Sessions() {
		running := false
		for _, c := range s.Checks {
			running = running || c.Status == model.CheckRunning
		}
		if !running {
			continue
		}
		m.st.UpdateSession(s.ID, func(x *model.Session) {
			list := make([]model.Check, len(x.Checks))
			copy(list, x.Checks)
			for i := range list {
				if list[i].Status == model.CheckRunning {
					list[i].Status, list[i].Error, list[i].EndedAt = model.CheckError, checkInterrupted, now
				}
			}
			x.Checks = list
		})
	}
}

// sweepChecks deletes the logs of sessions that are gone.
func (m *Manager) sweepChecks() {
	dir := filepath.Join(m.st.Dir(), "checks")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if _, ok := m.st.Session(e.Name()); !ok && e.IsDir() {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// CheckLog is the end of what a check printed so far.
func (m *Manager) CheckLog(a Actor, sid, cid string) (TaskOutput, error) {
	s, path, err := m.checkLogOf(a, sid, cid)
	if err != nil {
		return TaskOutput{}, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return TaskOutput{Text: ""}, nil
	}
	if err != nil {
		return TaskOutput{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return TaskOutput{}, err
	}
	more := fi.Size() > checkLogShown
	if more {
		if _, err := f.Seek(fi.Size()-checkLogShown, io.SeekStart); err != nil {
			return TaskOutput{}, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, checkLogShown))
	if err != nil {
		return TaskOutput{}, err
	}
	return TaskOutput{Text: m.redactorFor(s).text(terminalText(data, more)), More: more}, nil
}

// CheckLogFile is all a check's log keeps, to download.
func (m *Manager) CheckLogFile(a Actor, sid, cid string) (string, error) {
	s, path, err := m.checkLogOf(a, sid, cid)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return m.redactorFor(s).text(terminalText(data, false)), nil
}

// checkLogOf finds the log of a check of a session the user sees.
func (m *Manager) checkLogOf(a Actor, sid, cid string) (model.Session, string, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return s, "", err
	}
	for _, c := range s.Checks {
		if c.ID == cid {
			path, err := m.checkLogPath(sid, cid)
			return s, path, err
		}
	}
	return s, "", errNoCheck
}

// checkLog writes what a check printed to its file: the start, up to max
// bytes, and then, once it ends (finish), the last tail bytes. It never
// fails a write, so that the command isn't stopped by a full disk.
type checkLog struct {
	mu   sync.Mutex
	w    io.Writer
	max  int
	n    int
	tail int
	// ring holds the last tail bytes past max: from at on, then from its
	// start (once full); past counts all of them.
	ring []byte
	at   int
	past int64
	err  error
}

func (l *checkLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	in := len(p)
	if room := l.max - l.n; room > 0 {
		k := min(room, len(p))
		if l.err == nil {
			_, l.err = l.w.Write(p[:k])
		}
		l.n += k
		p = p[k:]
	}
	l.past += int64(len(p))
	if len(p) > l.tail {
		p = p[len(p)-l.tail:]
	}
	for len(p) > 0 {
		if len(l.ring) < l.tail {
			k := min(l.tail-len(l.ring), len(p))
			l.ring = append(l.ring, p[:k]...)
			p = p[k:]
			continue
		}
		k := copy(l.ring[l.at:], p)
		l.at = (l.at + k) % l.tail
		p = p[k:]
	}
	return in, nil
}

func (l *checkLog) finish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil || l.past == 0 {
		return
	}
	if left := l.past - int64(len(l.ring)); left > 0 {
		_, _ = fmt.Fprintf(l.w, "\n\n[… %d bytes left out …]\n\n", left)
	}
	_, _ = l.w.Write(l.ring[l.at:])
	_, _ = l.w.Write(l.ring[:l.at])
}
