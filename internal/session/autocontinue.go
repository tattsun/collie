package session

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Going on after a usage limit. A turn that hits the plan's usage limit
// ends there, and the agents don't take it up again themselves (Claude
// Code does only in its own terminal UI, not run with -p as here). The
// owner can have Collie do it: for one session, when it has stopped
// (AutoContinue), or for all of theirs with a setting
// (SessionPrefs.AutoContinue). Collie then sends the agent a message to go
// on with (autosend.go), a little after the limit resets.
//
//   - It takes a reset time: without one nothing is offered or booked.
//   - By itself (the setting, or another try) Collie only waits for a
//     limit that resets within autoWithin and isn't known to be a long one,
//     such as the weekly: over days, what the work was about may be over.
//     The owner may still ask for that, session by session.
//   - What is booked is kept with the session (Session.AutoContinue), so
//     it outlasts a restart. It ends when someone writes to the session,
//     stops or archives it, when the agent goes on or ends otherwise
//     (continueOver), and when the account behind it is no longer the one
//     that hit the limit (checked every continueTick, and before sending).
//   - A user's sessions go on one after the other, continueGap apart.
//   - Still at the limit then, Collie books the next reset, if it is told
//     one: each try counts towards maxAutoSent.
//   - Due while Collie wasn't running: it is sent once Collie is back, in
//     turn, unless that is more than continueLate later.
//
// The setting leaves out Home conversations (Home would go on telling
// sessions what to do that go on by themselves too), sessions run by code
// that looks after them (Session.Quiet), and a schedule's session when the
// schedule's next run comes first (that one does the work anew).

const (
	continueMargin = time.Minute
	continueGap    = 30 * time.Second
	continueTick   = 15 * time.Second
	autoWithin     = 6 * time.Hour
	continueLate   = 24 * time.Hour
)

const continueText = "[Sent by Collie on its own, not typed by the user] The plan's usage limit that stopped your last turn has reset. " +
	"Go on with that work from where it stopped, in the language of this conversation. " +
	"If it was finished already, or needs a decision of the user's first, say so and stop."

// Why Collie dropped what was booked, on the session's timeline.
const (
	noticeContinueAccount  = "Collie didn't continue this automatically: the account or sign-in its agent uses has changed. Send a message to go on."
	noticeContinueLate     = "Collie didn't continue this automatically: it wasn't running then, and that is over a day ago. Send a message to go on."
	noticeContinueSchedule = "Collie didn't continue this automatically: its schedule runs anew instead."
	noticeContinueFailed   = "Collie couldn't continue this automatically: "
)

var (
	errNotAtLimit    = errors.New("the session isn't stopped at a usage limit any more")
	errNoReset       = errors.New("when the limit resets isn't known, or it has reset already: send a message to go on")
	errLimitAccount  = errors.New("the account this session uses has changed since it hit the limit: send a message to go on")
	errLimitQuestion = errors.New("the session waits for your answer first")
)

// atLimit: the session is as a usage limit left it.
func atLimit(s *model.Session) bool {
	return (s.Status == model.StatusIdle || s.Status == model.StatusStopped) && s.Failed == "limit"
}

// continueOver says whether the session is no longer one to go on with
// after its usage limit: archived, waiting for an answer, or its agent
// ended otherwise. (While it runs that is still open: background work that
// ends has the agent take a turn, which hits the limit again.)
func continueOver(s *model.Session) bool {
	switch s.Status {
	case model.StatusStarting, model.StatusRunning:
		return s.Archived
	}
	return s.Archived || !atLimit(s)
}

// AutoContinue books going on by itself for a session of the user's that
// a usage limit stopped, once that resets.
func (m *Manager) AutoContinue(a Actor, sid string) (model.Session, error) {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return s, err
	}
	if !m.sessionDrivable(s) {
		return s, errOwnerGone
	}
	if err := m.hostCheck(a, s); err != nil {
		return s, err
	}
	switch {
	case s.Archived || !atLimit(&s):
		return s, errNotAtLimit
	case s.DoneAsk > 0:
		return s, errLimitQuestion
	case s.ResetsAt <= m.now().UnixMilli():
		return s, errNoReset
	case !m.sameLimitAccount(s):
		return s, errLimitAccount
	}
	c := &model.AutoContinue{At: s.ResetsAt + continueMargin.Milliseconds(), Account: m.limitAccount(s)}
	err = errNotAtLimit
	s, _ = m.updateSession(sid, func(x *model.Session) {
		if !x.Archived && atLimit(x) && x.ResetsAt == s.ResetsAt {
			// Their word for it, as a message would be.
			x.AutoContinue, x.AutoSent, x.AutoOff = c, 0, false
			err = nil
		}
	})
	return s, err
}

// CancelAutoContinue takes back what is booked, by the owner or by their
// setting, which then books no other for the session until they write.
func (m *Manager) CancelAutoContinue(a Actor, sid string) (model.Session, error) {
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return s, err
	}
	s, _ = m.updateSession(sid, func(x *model.Session) {
		if x.AutoContinue != nil {
			x.AutoContinue, x.AutoOff = nil, true
		}
	})
	return s, nil
}

// dropContinue forgets what is booked for the session: its agent is being
// stopped.
func (m *Manager) dropContinue(sid string) {
	m.updateSession(sid, func(x *model.Session) { x.AutoContinue = nil })
}

// dropContinues is dropContinue for a project's sessions (only uid's with
// uid).
func (m *Manager) dropContinues(projectID, uid string) {
	for _, s := range m.booked() {
		if s.ProjectID == projectID && (uid == "" || s.Owner == uid) {
			m.dropContinue(s.ID)
		}
	}
}

// booked are the sessions Collie is to go on with, the earliest first.
func (m *Manager) booked() []model.Session {
	var out []model.Session
	m.st.EachSession(func(x *model.Session) {
		if x.AutoContinue != nil {
			out = append(out, *x)
		}
	})
	slices.SortStableFunc(out, func(a, b model.Session) int {
		return cmp.Or(cmp.Compare(a.AutoContinue.At, b.AutoContinue.At), cmp.Compare(a.UpdatedAt, b.UpdatedAt))
	})
	return out
}

// ---- a turn ends at the limit ----

// continueAfter is what is to be booked for a session whose turn ends at
// the usage limit, as f says (nil: nothing).
func (m *Manager) continueAfter(s model.Session, f turnFail) *model.AutoContinue {
	now := m.now().UnixMilli()
	if f.resetsAt <= now || !m.sameLimitAccount(s) {
		return nil
	}
	c := &model.AutoContinue{At: f.resetsAt + continueMargin.Milliseconds()}
	was := s.AutoContinue
	if was != nil && max(was.At-c.At, c.At-was.At) < time.Minute.Milliseconds() {
		return was // the agent took a turn meanwhile: it's the same limit
	}
	if f.resetsAt-now > autoWithin.Milliseconds() || m.longLimit(s, f.resetsAt) {
		return nil
	}
	switch {
	case was != nil:
		c.BySetting = was.BySetting
	case f.again:
		// Its owner asked for it, and it got no further.
	case m.continuesBySetting(s, c.At):
		c.BySetting = true
	default:
		return nil
	}
	c.Account = m.limitAccount(s)
	return c
}

// continuesBySetting says whether the owner's setting has Collie go on
// with the session at the time given.
func (m *Manager) continuesBySetting(s model.Session, at int64) bool {
	if s.Quiet || !m.SessionPrefs(s.Owner).AutoContinue {
		return false
	}
	if p, ok := m.st.Project(s.ProjectID); !ok || p.Home {
		return false
	}
	return !m.scheduleTakesOver(s, at)
}

// scheduleTakesOver says whether the schedule that started the session has
// run again since, or will by the time given.
func (m *Manager) scheduleTakesOver(s model.Session, at int64) bool {
	if s.Schedule == "" {
		return false
	}
	sc, ok := m.st.Schedule(s.Schedule)
	if !ok {
		return false
	}
	if !sc.Paused && sc.NextAt != 0 && sc.NextAt <= at {
		return true
	}
	for _, r := range sc.Runs { // newest first
		if r.SessionID != "" {
			return r.SessionID != s.ID
		}
	}
	return false
}

// triedInVain says whether the turn that ends the items is one Collie
// started as someone asked it to (not their setting), after a usage limit,
// and the agent did nothing in it.
func triedInVain(items []*model.Item) bool {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		switch it.Kind {
		case model.KindUser:
			return it.Via == "collie" && it.Code == autoLimit && it.By != ""
		case model.KindResult, model.KindError, model.KindNotice:
		case model.KindText:
			if !agent.IsUsageLimit(it.Text) {
				return false
			}
		default:
			return false
		}
	}
	return false
}

// limitWindows are the windows of the plan usage the session's agent
// reports.
func (m *Manager) limitWindows(s model.Session) []model.UsageWindow {
	m.umu.Lock()
	defer m.umu.Unlock()
	return slices.Clone(m.usageLocked(s.Owner)[cmp.Or(s.UsageKey, s.Agent)].Windows)
}

// limitResets is when the usage limit the session hit resets, by its plan
// usage, for an agent that doesn't say with the error (Codex): the last of
// the windows used up (0: not known).
func (m *Manager) limitResets(s model.Session) int64 {
	now := m.now().UnixMilli()
	var at, other int64
	for _, w := range m.limitWindows(s) {
		switch {
		case w.Pct < 100 || w.ResetsAt <= now:
		case strings.Contains(w.ID, ":"): // a limit of its own, for some model
			other = max(other, w.ResetsAt)
		default:
			at = max(at, w.ResetsAt)
		}
	}
	return cmp.Or(at, other)
}

// longLimit says whether the limit that resets then is known to be that
// of a window of more than a day, such as the weekly one.
func (m *Manager) longLimit(s model.Session, resetsAt int64) bool {
	long, short := false, false
	for _, w := range m.limitWindows(s) {
		if d := w.ResetsAt - resetsAt; max(d, -d) > time.Minute.Milliseconds() {
			continue
		}
		if w.Mins > 24*60 || strings.HasPrefix(w.ID, "seven_day") {
			if w.Pct >= 100 {
				return true
			}
			long = true
		} else {
			short = true
		}
	}
	return long && !short
}

// limitAccount is a fingerprint of the account the session's agent is
// signed in with as it next starts: where it runs, and whose sign-in it
// has there.
func (m *Manager) limitAccount(s model.Session) string {
	p, ok := m.st.Project(s.ProjectID)
	switch {
	case !ok || m.sb == nil:
		return ""
	case !p.Isolated():
		return m.sb.HostSignInFingerprint(s.Agent, p.ID, s.Owner)
	}
	return m.sb.SignInFingerprint(s.Agent, p.ID, s.Owner)
}

// sameLimitAccount says whether the session's agent would start with the
// account it started with last (which hit the limit), as far as its plan
// usage tells them apart.
func (m *Manager) sameLimitAccount(s model.Session) bool {
	p, ok := m.st.Project(s.ProjectID)
	return ok && (s.UsageKey == "" || m.usageKeyFor(p, s.Owner, s.Agent) == s.UsageKey)
}

// ---- going on ----

// runContinues goes on with what is booked as it comes due.
func (m *Manager) runContinues() {
	stop := m.bg.stopped()
	t := time.NewTicker(continueTick)
	defer t.Stop()
	for {
		m.continueDue(m.now())
		select {
		case <-t.C:
		case <-stop:
			return
		}
	}
}

// continueDue sends what is due at now, one session of each user's per
// continueGap, and drops what is booked in vain.
func (m *Manager) continueDue(now time.Time) {
	m.contMu.Lock()
	defer m.contMu.Unlock()
	for _, s := range m.booked() {
		if m.shutdown.Load() {
			return // the next start does
		}
		if over, why := m.continueMoot(s, now); over {
			m.unbook(s, why)
			continue
		}
		if now.UnixMilli() < s.AutoContinue.At || !atLimit(&s) || s.DoneAsk > 0 {
			continue
		}
		if now.Before(m.lastContinue[s.Owner].Add(continueGap)) {
			continue
		}
		msg := autoMessage{why: autoLimit, text: continueText}
		if !s.AutoContinue.BySetting {
			msg.by = s.Owner
		}
		err := m.autoSend(s, msg, func(x *model.Session) bool {
			if !atLimit(x) || x.AutoContinue == nil || *x.AutoContinue != *s.AutoContinue {
				return false
			}
			x.AutoContinue = nil
			return true
		})
		switch {
		case err == nil:
			if m.lastContinue == nil {
				m.lastContinue = map[string]time.Time{}
			}
			m.lastContinue[s.Owner] = now
		case !errors.Is(err, errNotReady):
			m.unbook(s, noticeContinueFailed+err.Error())
		}
	}
}

// continueMoot says whether what is booked for the session is to be
// dropped, and what to tell its owner of it, if anything.
func (m *Manager) continueMoot(s model.Session, now time.Time) (over bool, why string) {
	c := s.AutoContinue
	switch {
	case continueOver(&s), !m.sessionDrivable(s):
		return true, ""
	case c.BySetting && !m.SessionPrefs(s.Owner).AutoContinue:
		return true, "" // they turned it off
	case c.Account != m.limitAccount(s):
		return true, noticeContinueAccount
	case now.Sub(time.UnixMilli(c.At)) > continueLate:
		return true, noticeContinueLate
	case c.BySetting && m.scheduleTakesOver(s, now.UnixMilli()):
		return true, noticeContinueSchedule
	}
	return false, ""
}

// unbook drops what is booked for the session as s has it. With why, its
// timeline says so, and it is news to its owner again: they counted on it.
func (m *Manager) unbook(s model.Session, why string) {
	done := false
	m.updateSession(s.ID, func(x *model.Session) {
		if x.AutoContinue == nil || *x.AutoContinue != *s.AutoContinue {
			return
		}
		x.AutoContinue, done = nil, true
		if why != "" {
			markUnread(x)
		}
	})
	if done && why != "" {
		m.noticeIn(s.ID, why)
	}
}
