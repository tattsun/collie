package session

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/gitutil"
	"github.com/tattsun/collie/internal/model"
)

// Following work through: the Home agent can stop and archive the sessions
// it coordinates, read what they changed, and watch them. When a session a
// Home conversation watches finishes its turn, starts waiting for the user
// or fails, Collie tells that conversation in a message that wakes its
// agent — after its current turn. When Home started that turn, Collie
// doesn't also notify the user on their devices (see homeTells): Home
// tells them. Home conversations are never watched themselves, so a
// notification cannot set off another one. A turn that ends with work
// still running in the background is held back until that work is over
// (see holdBackground).

// Pacing of the notifications to one Home conversation (variables for the
// tests).
var (
	noteSettle = 5 * time.Second  // changes within this time go out together
	noteGap    = 30 * time.Second // at least this long between two notifications
	// After this many notifications about one session, Collie stops
	// watching it, so that a back-and-forth cannot go on unnoticed.
	noteCap = 30
	// A turn end held back for background work is told bgGrace after that
	// work ends without the agent taking it up, or once bgStall after the
	// turn ended if the work runs on (a dev server). The Home instructions
	// and watch_session's description say 10 minutes.
	bgGrace = time.Minute
	bgStall = 10 * time.Minute
)

const maxWatching = 20 // sessions one Home conversation watches at most

// noteBox holds what is to be told to one Home conversation.
type noteBox struct {
	order  []string          // watched sessions that changed, first change first
	events map[string]string // ...and their latest change (see noteEvent)
	timer  *time.Timer
	last   time.Time      // when the last notification went out
	sent   map[string]int // notifications per watched session
	// far are the notifications about sessions on another server, as
	// that server made them (see NotesFromElsewhere).
	far map[string]model.Note
	// A message with schedules' reports is on its way to the agent, and
	// those that it couldn't be given (see schedule_reports.go).
	sending bool
	failed  map[string]bool
}

// box must be called with m.noteMu held.
func (m *Manager) box(home string) *noteBox {
	if m.notes == nil {
		m.notes = map[string]*noteBox{}
	}
	b := m.notes[home]
	if b == nil {
		b = &noteBox{events: map[string]string{}, sent: map[string]int{}}
		m.notes[home] = b
	}
	return b
}

// noteEvent names a status change worth telling a watcher about.
func noteEvent(prev, cur string) string {
	switch cur {
	case model.StatusIdle:
		if prev == model.StatusRunning || prev == model.StatusWaiting {
			return "done"
		}
	case model.StatusWaiting:
		return "waiting"
	case model.StatusError:
		return "error"
	}
	return ""
}

// settled: a Home conversation in this status is not in a turn, so a
// notification may start one.
func settled(status string) bool {
	return status == model.StatusIdle || status == model.StatusStopped || status == model.StatusError
}

// noteChange is called on every session update (under m.bmu, so in order;
// it only takes notes and sets timers).
func (m *Manager) noteChange(before, s model.Session) {
	moved := before.Status != s.Status
	if !moved && (len(before.Tasks) == 0 || len(s.Tasks) > 0) {
		return // nothing to tell, and no background work ended
	}
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	// A Home conversation's turn ended: deliver what was held for it.
	if b := m.notes[s.ID]; moved && b != nil {
		if len(b.order) > 0 && b.timer == nil && settled(s.Status) {
			m.scheduleNote(s.ID, b)
		}
		if s.Status == model.StatusIdle {
			b.failed = nil // its agent works (again)
		}
	}
	var ev string
	if moved {
		ev = noteEvent(before.Status, s.Status)
	}
	if ev == "" && m.held[s.ID] == nil {
		return
	}
	if p, ok := m.st.Project(s.ProjectID); !ok || p.Home {
		return
	}
	m.holdBackground(s, moved, ev)
	if ev != "" {
		m.queueNote(s.ID, ev)
	}
}

// queueNote notes a watched session's change for the Home conversations
// that watch it. A held turn end coming due ("background") does not
// replace a change still to be told, which is read as it stands when it
// is told anyway. m.noteMu must be held.
func (m *Manager) queueNote(sid, ev string) {
	var boxes []string
	for _, h := range m.st.Sessions() {
		if slices.Contains(h.Watching, sid) {
			boxes = append(boxes, h.ID)
		}
	}
	// Users whose Home elsewhere watches it (home_watch_elsewhere.go).
	if s, ok := m.st.Session(sid); ok && m.notesFar != nil {
		for _, uid := range s.WatchedElsewhere {
			boxes = append(boxes, elsewherePrefix+uid)
		}
	}
	for _, home := range boxes {
		b := m.box(home)
		if _, ok := b.events[sid]; !ok {
			b.order = append(b.order, sid)
		} else if ev == "background" {
			continue
		}
		b.events[sid] = mergeNoteEvent(b.events[sid], ev)
		if b.timer == nil {
			m.scheduleNote(home, b)
		}
	}
}

// ---- background work ----
//
// A session's turn often ends while work it started goes on in the
// background (Session.Tasks): CI it watches, a build, a sub-agent's
// review. When that work ends, its agent starts a turn of its own to deal
// with it. Telling Home about the first turn end would cost it a turn to
// hear "waiting for CI", so Collie holds that turn end back until
//   - the session moves on (it works, waits for the user or fails): that
//     is told as usual, a turn end once nothing is left running;
//   - the work ends but the agent takes nothing up within bgGrace, or the
//     session is stopped (and its work with it): the turn end is told;
//   - bgStall has passed and the work still runs (a dev server): Collie
//     tells, once, that the session finished its turn with work running.
// A turn that ended in an error is told at once all the same (noteFor).

// heldTurn is a watched session's turn end held back.
type heldTurn struct{ timer *time.Timer }

// holdBackground keeps a session's held turn end in step with its change
// (moved: its status changed; ev: what noteChange tells of it). m.noteMu
// must be held.
func (m *Manager) holdBackground(s model.Session, moved bool, ev string) {
	switch {
	case ev == "done" && len(s.Tasks) > 0:
		m.hold(s.ID, bgStall)
	case moved:
		held := m.held[s.ID] != nil
		m.unhold(s.ID)
		if held && s.Status == model.StatusStopped {
			m.queueNote(s.ID, "background")
		}
	case m.held[s.ID] != nil: // its background work ended
		m.hold(s.ID, bgGrace)
	}
}

// hold (re)starts holding a session's turn end: it is told after d unless
// the session moves on first. m.noteMu must be held.
func (m *Manager) hold(sid string, d time.Duration) {
	m.unhold(sid)
	if m.held == nil {
		m.held = map[string]*heldTurn{}
	}
	h := &heldTurn{}
	h.timer = time.AfterFunc(d, func() {
		m.runBg(func() {
			m.noteMu.Lock()
			defer m.noteMu.Unlock()
			if m.held[sid] == h {
				delete(m.held, sid)
				m.queueNote(sid, "background")
			}
		})
	})
	m.held[sid] = h
}

// unhold must be called with m.noteMu held.
func (m *Manager) unhold(sid string) {
	if h := m.held[sid]; h != nil {
		h.timer.Stop()
		delete(m.held, sid)
	}
}

func (m *Manager) holding(sid string) bool {
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	return m.held[sid] != nil
}

// scheduleNote must be called with m.noteMu held.
func (m *Manager) scheduleNote(home string, b *noteBox) {
	d := noteSettle
	if wait := noteGap - time.Since(b.last); wait > d {
		d = wait
	}
	b.timer = time.AfterFunc(d, func() { m.runBg(func() { m.flushNotes(home) }) })
}

// flushNotes tells the Home conversation what changed, unless it is in a
// turn: then it waits for noteChange to see the turn end.
func (m *Manager) flushNotes(home string) {
	if uid, ok := elsewhereUser(home); ok {
		m.flushFar(home, uid)
		return
	}
	m.noteMu.Lock()
	b := m.notes[home]
	if b != nil {
		b.timer = nil
	}
	m.noteMu.Unlock()
	if b == nil {
		return
	}
	h, ok := m.st.Session(home)
	if !ok || h.Archived {
		// Gone, or put away by the user: nothing to wake.
		m.noteMu.Lock()
		delete(m.notes, home)
		m.noteMu.Unlock()
		return
	}
	if !settled(h.Status) {
		return
	}
	// How its schedules' runs went goes along (schedule_reports.go).
	runs := m.takeReports(h, b)
	if runs.again != nil {
		if err := m.resend(h, runs, func(err error) { m.reportsSent(h.ID, runs, err) }); err != nil {
			log.Printf("home %s: notify again: %v", home, err)
		}
		return // the rest once that turn is over
	}
	m.noteMu.Lock()
	order, events, far := b.order, b.events, b.far
	b.order, b.events, b.far = nil, map[string]string{}, nil
	m.noteMu.Unlock()

	var notes []model.Note
	for _, sid := range order {
		if !slices.Contains(h.Watching, sid) {
			continue // unwatched in the meantime
		}
		if n, ok := far[sid]; ok {
			notes = append(notes, n) // counted where it was made
			continue
		}
		if n, ok := m.noteFor(m.homeActor(h), sid, events[sid]); ok && !m.reportedAnyway(h.ID, n, runs.notes) {
			notes = append(notes, n)
		}
	}
	if len(notes)+len(runs.notes) == 0 {
		return
	}
	var capped, farDone []string
	m.noteMu.Lock()
	b.last = time.Now()
	for _, n := range notes {
		if _, ok := far[n.Session]; ok {
			if n.Event == "unwatched" {
				farDone = append(farDone, n.Session)
			}
			continue
		}
		if b.sent[n.Session]++; b.sent[n.Session] >= noteCap {
			delete(b.sent, n.Session)
			capped = append(capped, n.Session)
		}
	}
	m.noteMu.Unlock()
	if len(farDone) > 0 {
		m.unwatch(home, func(id string) bool { return slices.Contains(farDone, id) })
	}
	if len(capped) > 0 {
		m.unwatch(home, func(id string) bool { return slices.Contains(capped, id) })
		for _, n := range slices.Clone(notes) {
			if slices.Contains(capped, n.Session) {
				notes = append(notes, model.Note{Session: n.Session, Title: n.Title, Project: n.Project, Event: "unwatched"})
			}
		}
	}
	var sent func(error)
	if len(runs.notes) > 0 {
		sent = func(err error) { m.reportsSent(home, runs, err) }
	}
	if err := m.deliverNotes(h, append(notes, runs.notes...), sent); err != nil {
		log.Printf("home %s: notify: %v", home, err)
	}
}

// noteFor describes a watched session's change as it stands now, or
// reports false when there is nothing to tell (yet): the session moved on
// (its next change will be told), its turn end is held back for its
// background work, or the user can no longer see it.
func (m *Manager) noteFor(a Actor, sid, ev string) (model.Note, bool) {
	ev, issue := splitNoteEvent(ev)
	n, ok := m.sessionNote(a, sid, ev)
	if issue == "" {
		return n, ok
	}
	s, err := m.visibleSession(a.ID, sid)
	if err != nil || !m.reachesSession(a, s) {
		return model.Note{}, false
	}
	t := m.issueNote(a, issue)
	if t == "" {
		return n, ok
	}
	if !ok {
		p, _ := m.st.Project(s.ProjectID)
		n = model.Note{Session: s.ID, Title: s.Title, Project: p.Name, Event: "issue"}
	}
	n.Issue = t
	return n, true
}

// An issue of a session done ("issue:<id>", see noteIssueDone) is told
// along with the session's own change, if one is still to be told.
func splitNoteEvent(ev string) (base, issue string) {
	if i := strings.Index(ev, "issue:"); i >= 0 {
		return strings.TrimSpace(ev[:i]), ev[i+len("issue:"):]
	}
	return ev, ""
}

func mergeNoteEvent(old, ev string) string {
	oldBase, oldIssue := splitNoteEvent(old)
	base, issue := splitNoteEvent(ev)
	base, issue = cmp.Or(base, oldBase), cmp.Or(issue, oldIssue)
	if issue == "" {
		return base
	}
	return strings.TrimSpace(base + " issue:" + issue)
}

func (m *Manager) sessionNote(a Actor, sid, ev string) (model.Note, bool) {
	uid := a.ID
	s, err := m.visibleSession(uid, sid)
	if err != nil || !m.reachesSession(a, s) {
		return model.Note{}, false
	}
	p, _ := m.st.Project(s.ProjectID)
	n := model.Note{Session: s.ID, Title: s.Title, Project: p.Name}
	r, err := m.runtime(sid)
	if err != nil {
		return model.Note{}, false
	}
	items, _ := r.page(0, 60)
	switch s.Status {
	case model.StatusWaiting:
		if s.Owner != uid {
			return model.Note{}, false // for the member who started it to answer
		}
		n.Event, n.Detail = pendingAsk(items)
		if n.Event == "question" {
			n.Rules, n.Until = m.noteRules(s)
		}
	case model.StatusError:
		n.Event, n.Detail = "error", lastError(items)
	case model.StatusIdle, model.StatusStopped:
		if ev != "done" && ev != "background" {
			return model.Note{}, false // e.g. it waited, then the user stopped it
		}
		n.Event, n.Detail = turnOutcome(items)
		switch {
		case n.Event != "done":
			if ev == "background" {
				return model.Note{}, false // told when the turn ended
			}
			if c := s.AutoContinue; c != nil {
				at := time.UnixMilli(c.At).In(zone(m.defaultTZ(uid))).Format("Jan 2 15:04")
				n.Detail = strings.TrimSpace(n.Detail + " (Collie has it go on by itself around " + at + ": no need to send it a message for that)")
			}
		case m.holding(sid):
			return model.Note{}, false // its background work goes on (see holdBackground)
		case s.Status == model.StatusIdle && len(s.Tasks) > 0:
			n.Event = "background"
			for _, t := range s.Tasks {
				n.Background = append(n.Background, cmp.Or(t.Title, t.Kind)+" (started "+ago(t.Started)+")")
			}
		}
	default:
		return model.Note{}, false
	}
	return n, true
}

func pendingAsk(items []*model.Item) (event, detail string) {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Ask == nil || it.Ask.State != "pending" {
			continue
		}
		if it.Kind == model.KindQuestion {
			if len(it.Ask.Questions) > 0 {
				return "question", clip(it.Ask.Questions[0].Question, 300)
			}
			return "question", ""
		}
		what := it.Ask.Tool
		switch {
		case it.Ask.Title != "" && what != "":
			what += ": " + it.Ask.Title
		case it.Ask.Title != "":
			what = it.Ask.Title
		case len(it.Ask.Input) > 0:
			what += " " + string(it.Ask.Input)
		}
		return "waiting", clip(what, 300)
	}
	return "waiting", ""
}

func lastError(items []*model.Item) string {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == model.KindError {
			return clip(items[i].Text, 300)
		}
	}
	return ""
}

// turnOutcome reads how the last turn ended: its result, and the agent's
// last words. (The agent may have taken turns of its own since the last
// message to it, when its background work ended: only the latest counts.)
func turnOutcome(items []*model.Item) (event, detail string) {
	var said string
	ended := false
	for i := len(items) - 1; i >= 0 && items[i].Kind != model.KindUser; i-- {
		it := items[i]
		switch {
		case it.Kind == model.KindResult && it.Result != nil && !ended:
			ended = true
			st := it.Result.Status
			interrupted := st == "interrupted" || st == "error_during_execution"
			if !interrupted && (it.Result.IsError || (st != "" && st != "success" && st != "completed")) {
				return "failed", clip(cmp.Or(it.Text, st), 300)
			}
		case it.Kind == model.KindText && it.Parent == "" && said == "":
			said = strings.TrimSpace(it.Text)
		}
	}
	return "done", clip(said, 500)
}

// deliverNotes puts the notification on the Home conversation's timeline
// and hands it to its agent, like a message from the user (which wakes the
// agent if it was stopped). sent, if any, is told once the agent has it, or
// why it doesn't; not when Collie stops first.
func (m *Manager) deliverNotes(h model.Session, notes []model.Note, sent func(error)) (err error) {
	defer func() {
		if err != nil && sent != nil {
			sent(err)
		}
	}()
	if err := m.wakeable(h); err != nil {
		return err
	}
	r, err := m.runtime(h.ID)
	if err != nil {
		return err
	}
	text := noteText(notes)
	it := &model.Item{ID: "u-" + model.NewID(), Kind: model.KindUser, Text: text, Done: true, Via: "collie", Notes: notes}
	r.mu.Lock()
	r.ensureLoaded()
	r.put(it)
	r.mu.Unlock()
	m.updateSession(h.ID, func(s *model.Session) { s.UpdatedAt = model.NowMs() })
	r.enqueueThen(agent.Input{ItemID: it.ID, Text: text}, nil, sent)
	return nil
}

// resend gives the agent a notification that is on the conversation's
// timeline, but that it didn't get, and tells sent how that went.
func (m *Manager) resend(h model.Session, out outgoing, sent func(error)) error {
	r, err := m.runtime(h.ID)
	if err != nil {
		sent(err)
		return err
	}
	r.enqueueThen(agent.Input{ItemID: out.again.ID, Text: out.again.Text}, nil, sent)
	return nil
}

// wakeable reports why a notification can't wake a Home conversation's
// agent, if it can't.
func (m *Manager) wakeable(h model.Session) error {
	if !m.sessionDrivable(h) {
		return errOwnerGone
	}
	return m.hostCheck(Actor{ID: h.Owner, Admin: m.isAdmin(h.Owner)}, h)
}

// homeFollows reports whether one of the session owner's Home
// conversations watches it and is told what it does: one that is there,
// not archived (see flushNotes), and whose agent a notification can wake.
// Other members' Homes watching it don't count: they don't tell the owner.
func (m *Manager) homeFollows(s model.Session) bool {
	pd, ok := m.SessionPaddock(s)
	if !ok {
		return false
	}
	if pd == "" && m.followsFar(s) {
		return true
	}
	for _, h := range m.st.Sessions() {
		if h.Owner != s.Owner || h.Archived || !slices.Contains(h.Watching, s.ID) {
			continue
		}
		// Only the Home of the session's paddock is told (see flushNotes).
		if p, ok := m.st.Project(h.ProjectID); ok && p.Home && p.Paddock == pd && m.wakeable(h) == nil {
			return true
		}
	}
	return false
}

// noteText is the notification as the Home agent reads it.
func noteText(notes []model.Note) string {
	var b strings.Builder
	var runs []model.Note
	what := "Update on sessions you watch"
	for _, n := range notes {
		if n.Schedule != "" {
			runs = append(runs, n)
		}
	}
	switch len(runs) {
	case 0:
	case len(notes):
		what = "How runs of schedules that report to this conversation went"
	default:
		what = "Update on sessions you watch, and on schedules that report to this conversation"
	}
	b.WriteString("[Collie] " + what + " (an automatic notification, not a message from the user):\n")
	for _, n := range notes {
		if n.Schedule != "" {
			continue // below
		}
		fmt.Fprintf(&b, "- %q (session %s, project %s) ", n.Title, n.Session, n.Project)
		switch n.Event {
		case "done":
			b.WriteString("finished its turn.")
			if n.Detail != "" {
				fmt.Fprintf(&b, " Its last message: %q", n.Detail)
			}
		case "background":
			fmt.Fprintf(&b, "finished its turn a while ago, but work it started is still running in the background: %s. Collie tells you again when it ends another turn.", strings.Join(n.Background, "; "))
			if n.Detail != "" {
				fmt.Fprintf(&b, " Its last message: %q", n.Detail)
			}
		case "failed":
			fmt.Fprintf(&b, "ended its turn with an error: %q", n.Detail)
		case "waiting":
			fmt.Fprintf(&b, "is waiting for the user to approve: %s", n.Detail)
		case "question":
			fmt.Fprintf(&b, "has a question for the user: %q", n.Detail)
			b.WriteString(noteRulesText(n))
		case "error":
			fmt.Fprintf(&b, "stopped with an error: %q", n.Detail)
		case "unwatched":
			fmt.Fprintf(&b, "is no longer watched: Collie stops after %d notifications about one session. Use watch_session if you still need to follow it.", noteCap)
		case "issue":
			fmt.Fprintf(&b, "has nothing new itself, but %s.", n.Issue)
		}
		if n.Issue != "" && n.Event != "issue" {
			fmt.Fprintf(&b, " Also, %s.", n.Issue)
		}
		b.WriteString("\n")
	}
	for _, n := range runs {
		b.WriteString(reportLine(n) + "\n")
	}
	b.WriteString("Follow up as needed (read_session, read_diff), then tell the user briefly. Approvals are for the user to answer in that session, and so are questions, unless a rule of theirs covers one (answer_question).")
	if len(runs) > 0 {
		b.WriteString(" When the user no longer wants to hear of a schedule here, stop it with report_schedule (`on: false`).")
	}
	return b.String()
}

// ---- watch lists ----

// watch adds a session to what a Home conversation watches (and starts its
// notification count afresh).
func (m *Manager) watch(home, sid string) error {
	h, ok := m.st.Session(home)
	if !ok {
		return errSessionGone
	}
	// Make room by dropping sessions that are gone or archived (those on
	// another server stay: their server says when it stops watching).
	dead := map[string]bool{}
	far := m.remoteWatch() != nil
	for _, id := range h.Watching {
		if s, ok := m.st.Session(id); ok && s.Archived || !ok && !far {
			dead[id] = true
		}
	}
	full := false
	m.updateSession(home, func(s *model.Session) {
		if slices.Contains(s.Watching, sid) {
			return
		}
		list := slices.DeleteFunc(slices.Clone(s.Watching), func(id string) bool { return dead[id] })
		if len(list) >= maxWatching {
			full = true
			s.Watching = list
			return
		}
		s.Watching = append(list, sid)
	})
	if full {
		return fmt.Errorf("you already watch %d sessions, the most Collie allows; unwatch some first", maxWatching)
	}
	m.noteMu.Lock()
	if b := m.notes[home]; b != nil {
		delete(b.sent, sid)
	}
	m.noteMu.Unlock()
	return nil
}

// unwatch removes the sessions drop matches from a Home conversation's
// watch list, with anything still to be told about them.
func (m *Manager) unwatch(home string, drop func(string) bool) {
	var dropped []string
	h, _ := m.updateSession(home, func(s *model.Session) {
		if slices.ContainsFunc(s.Watching, drop) {
			dropped = slices.DeleteFunc(slices.Clone(s.Watching), func(id string) bool { return !drop(id) })
			s.Watching = slices.DeleteFunc(slices.Clone(s.Watching), drop)
			if len(s.Watching) == 0 {
				s.Watching = nil
			}
		}
	})
	m.unwatchFar(h.Owner, dropped)
	m.noteMu.Lock()
	if b := m.notes[home]; b != nil {
		b.order = slices.DeleteFunc(b.order, drop)
		for id := range b.events {
			if drop(id) {
				delete(b.events, id)
			}
		}
	}
	m.noteMu.Unlock()
}

// Unwatch stops a Home conversation's agent from being told about a
// session: the user's way to do it, next to the agent's unwatch_session.
func (m *Manager) Unwatch(a Actor, home, sid string) error {
	h, err := m.ownSession(a.ID, home)
	if err != nil {
		return err
	}
	m.unwatch(h.ID, func(id string) bool { return id == sid })
	return nil
}

// ---- tools ----

// homeFollowTool reports whether a Home tool is served here, with the
// conversation calling it (start_session, which watches what it starts,
// is callTool's).
func homeFollowTool(name string) bool {
	switch name {
	case "stop_session", "archive_session", "read_diff", "watch_session", "unwatch_session":
		return true
	}
	return false
}

var homeFollowToolDefs = []map[string]any{
	{
		"name": "read_diff",
		"description": "Read what a session changed, as its Changes tab shows it: everything since the session began, committed or not. For a session on its own branch (worktree), since the branch was made; " +
			"otherwise since the commit the project folder was at when the session started (other sessions working in that folder change it too, so check the commits listed). " +
			"What the remote's default branch (origin/main) already has is left out: the comparison then starts where the branch meets it, as a pull request's would, and the answer says so first (not for work on that default branch itself, where such commits may be the session's own pushes). New untracked files are included. " +
			"`base` compares with another commit instead; `commits` shows only what some commits changed. Long diffs are cut short, and the answer says what was left out: narrow it with `files`.",
		"inputSchema": obj(map[string]any{
			"session":    prop("string", "Session id"),
			"files":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these files: paths, folders (web/src/) or glob patterns (*.go, internal/**/*_test.go)"},
			"base":       prop("string", `Compare with this commit instead of where the session began: a commit id or revision (main, origin/main, HEAD~3…). Shows the commits from it to HEAD and the uncommitted work; "HEAD" shows the uncommitted work only`),
			"commits":    prop("string", "Only what these commits changed, uncommitted work left out: a range (a1b2c3d..HEAD, main..HEAD) or one commit id"),
			"max_tokens": prop("integer", "About how many tokens the answer may take (default 10000, at most 20000: Claude Code refuses tool results over 25,000). Code takes 2 to 3 characters a token"),
		}, "session"),
	},
	{
		"name": "watch_session",
		"description": "Follow a session: when it finishes its turn, starts waiting for the user (an approval or a question) or fails, Collie tells you in this conversation, after your current turn. " +
			"A turn that ends while its work goes on in the background (CI, a build, a sub-agent) is not told: the session picks up when that work ends, and you hear of the turn after that (or once, if the work is still running 10 minutes later). " +
			"Sessions you start are watched already. Each notification costs you a turn: unwatch sessions you no longer need to follow. Without `session`, lists the sessions you watch. " +
			"For a session another member started, you are not told when it waits: that is theirs to answer.",
		"inputSchema": obj(map[string]any{
			"session": prop("string", "Session id; omit to list what you watch"),
		}),
	},
	{
		"name":        "unwatch_session",
		"description": "Stop Collie's notifications about a session, or about all of them.",
		"inputSchema": obj(map[string]any{
			"session": prop("string", "Session id"),
			"all":     prop("boolean", "Stop watching every session"),
		}),
	},
	{
		"name": "stop_session",
		"description": "Stop a session's agent: this cuts off its current turn, cancels its pending approvals and ends work it left running in the background. " +
			"The conversation is kept and a later message resumes it; its worktree and branch stay as they are. Only for sessions the user started (others' are view-only).",
		"inputSchema": obj(map[string]any{
			"session": prop("string", "Session id"),
		}, "session"),
	},
	{
		"name": "archive_session",
		"description": "Archive a session whose work is done, so it leaves the user's session list (nothing is deleted: the conversation, worktree and branch stay), or bring it back with archived=false. " +
			"Give `sessions` to archive several in one call (list_sessions with finished=true finds the finished ones); each is archived if it can be, and the answer says which weren't and why. " +
			"Archiving does not stop a running agent (stop_session does). Only for sessions the user started (others' are view-only). " +
			"It also archives (or brings back) the user's other Home conversations, but not the one you are in.",
		"inputSchema": obj(map[string]any{
			"session":  prop("string", "Session id"),
			"sessions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": fmt.Sprintf("Several session ids, instead of `session` (at most %d)", maxHomeArchive)},
			"archived": prop("boolean", "false to unarchive (default true)"),
		}),
	},
}

// stringList is a JSON string array that also takes a single string.
type stringList []string

func (l *stringList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*l = []string{one}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(l))
}

func (m *Manager) callFollowTool(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	a := m.scopeActor(tc.scope)
	var p struct {
		Session   string     `json:"session"`
		Sessions  stringList `json:"sessions"`
		All       bool       `json:"all"`
		Archived  *bool      `json:"archived"`
		Files     stringList `json:"files"`
		MaxTokens int        `json:"max_tokens"`
		Base      string     `json:"base"`
		Commits   string     `json:"commits"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	switch name {
	case "read_diff":
		return m.toolReadDiff(a, p.Session, diffReq{Files: p.Files, MaxTokens: p.MaxTokens, Base: p.Base, Commits: p.Commits})
	case "stop_session":
		return m.toolStopSession(a, p.Session)
	case "archive_session":
		return m.toolArchiveSessions(a, tc.session, append([]string{p.Session}, p.Sessions...), p.Archived == nil || *p.Archived)
	}
	// Watching is per Home conversation: the one calling.
	if tc.session == "" {
		return "", errors.New("Collie cannot tell which Home conversation this is; restart it to watch sessions")
	}
	switch name {
	case "watch_session":
		return m.toolWatch(a, tc.session, p.Session)
	case "unwatch_session":
		return m.toolUnwatch(a, tc.session, p.Session, p.All)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

// usersOwn: Home instructs, stops and archives only the user's own
// sessions. Other people's run with their accounts, and are view-only.
func usersOwn(a Actor, s model.Session) error {
	if s.Owner != a.ID {
		return errors.New("that session was started by someone else, so it is view-only: Home can read, watch and diff it, but only instructs, stops or archives the user's own sessions. The user can continue it as their own session in Collie")
	}
	return nil
}

func (m *Manager) toolStopSession(a Actor, sid string) (string, error) {
	s, p, err := m.workSession(a, sid)
	if err != nil {
		return "", err
	}
	if err := usersOwn(a, s); err != nil {
		return "", err
	}
	if s.Status == model.StatusStopped || s.Status == model.StatusError {
		return fmt.Sprintf("%q in %s is not running.", s.Title, p.Name), nil
	}
	if err := m.Stop(a, s.ID); err != nil {
		return "", err
	}
	// Stop returns at once; give the agent a moment to exit.
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if cur, ok := m.st.Session(s.ID); !ok || cur.Status == model.StatusStopped || cur.Status == model.StatusError {
			return fmt.Sprintf("Stopped %q in %s. A message to it resumes the conversation.", s.Title, p.Name), nil
		}
	}
	return fmt.Sprintf("Stopping %q in %s: its agent is still shutting down.", s.Title, p.Name), nil
}

// maxHomeArchive bounds the sessions one archive_session call takes.
const maxHomeArchive = 100

// toolArchiveSessions archives each of the sessions as toolArchiveSession
// does, and says which it did and which it couldn't, and why. One session
// gets toolArchiveSession's own answer.
func (m *Manager) toolArchiveSessions(a Actor, home string, ids []string, archived bool) (string, error) {
	ids = uniqueIDs(ids)
	switch {
	case len(ids) == 0:
		return "", errors.New("give `session`, or several ids in `sessions`")
	case len(ids) == 1:
		return m.toolArchiveSession(a, home, ids[0], archived)
	case len(ids) > maxHomeArchive:
		return "", fmt.Errorf("at most %d sessions in one call", maxHomeArchive)
	}
	var done, failed []string
	working := 0
	for _, id := range ids {
		s, p, err := m.viewSession(a, id)
		if err == nil {
			_, err = m.toolArchiveSession(a, home, id, archived)
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf("- %s: %v", id, err))
			continue
		}
		name := p.Name
		if p.Home {
			name = "Home"
		}
		line := fmt.Sprintf("- %s %q (%s)", id, s.Title, name)
		switch cur, _ := m.st.Session(id); cur.Status {
		case model.StatusStarting, model.StatusRunning, model.StatusWaiting:
			if archived {
				line += ": still working"
				working++
			}
		}
		done = append(done, line)
	}
	verb, past := "Archived", "archived"
	if !archived {
		verb, past = "Brought back", "brought back"
	}
	var b strings.Builder
	if len(done) > 0 {
		fmt.Fprintf(&b, "%s %d of %d sessions:\n%s\n", verb, len(done), len(ids), strings.Join(done, "\n"))
		if archived {
			b.WriteString("They are out of the session list; conversations, worktrees and branches are kept.")
			if working > 0 {
				b.WriteString(" Those still working go on (stop_session stops them).")
			}
			b.WriteString("\n")
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(&b, "Not %s:\n%s\n", past, strings.Join(failed, "\n"))
	}
	if len(done) == 0 {
		return "", errors.New(strings.TrimSpace(b.String()))
	}
	return strings.TrimSpace(b.String()), nil
}

// toolArchiveSession archives a session, or one of the user's Home
// conversations other than home, the one calling.
func (m *Manager) toolArchiveSession(a Actor, home, sid string, archived bool) (string, error) {
	s, p, err := m.viewSession(a, sid)
	if err != nil {
		return "", err
	}
	if err := usersOwn(a, s); err != nil {
		return "", err
	}
	if p.Home {
		return m.archiveHomeConversation(a, home, s, archived)
	}
	if s.Archived != archived {
		if _, err := m.Patch(a, s.ID, PatchSessionReq{Archived: &archived}); err != nil {
			return "", err
		}
	}
	if !archived {
		return fmt.Sprintf("%q in %s is back in the session list.", s.Title, p.Name), nil
	}
	// Archived work is done: stop following it.
	if home != "" {
		m.unwatch(home, func(id string) bool { return id == s.ID })
	}
	msg := fmt.Sprintf("Archived %q in %s: it is out of the session list; the conversation", s.Title, p.Name)
	if s.Worktree {
		msg += ", worktree and branch " + s.Branch
	}
	msg += " are kept."
	switch cur, _ := m.st.Session(s.ID); cur.Status {
	case model.StatusStarting, model.StatusRunning, model.StatusWaiting:
		msg += " It is still working (stop_session stops it)."
	}
	return msg, nil
}

func (m *Manager) archiveHomeConversation(a Actor, home string, s model.Session, archived bool) (string, error) {
	if archived {
		switch {
		case s.ID == home:
			return "", errors.New("that is this Home conversation, the one you are in; Home does not archive it (the user can, in Collie)")
		case home == "":
			return "", errors.New("Collie cannot tell which Home conversation this is, so it does not archive Home conversations from here (it could be this one); restart it, or the user can archive them in Collie")
		}
	}
	if s.Archived != archived {
		if _, err := m.Patch(a, s.ID, PatchSessionReq{Archived: &archived}); err != nil {
			return "", err
		}
	}
	if !archived {
		return fmt.Sprintf("The Home conversation %q is back in the user's list in Home.", s.Title), nil
	}
	msg := fmt.Sprintf("Archived the Home conversation %q: it is out of the user's list in Home; the conversation is kept.", s.Title)
	if len(s.Watching) > 0 {
		msg += " While it is archived, Collie does not tell it about the sessions it watches."
	}
	switch cur, _ := m.st.Session(s.ID); cur.Status {
	case model.StatusStarting, model.StatusRunning, model.StatusWaiting:
		msg += " Its agent is still working (only the user can stop it, in Collie)."
	}
	return msg, nil
}

func (m *Manager) toolWatch(a Actor, home, sid string) (string, error) {
	if strings.TrimSpace(sid) == "" {
		return m.watchList(a, home), nil
	}
	s, p, err := m.workSession(a, sid)
	if _, here := m.st.Session(sid); err != nil && !here {
		// Perhaps on another server (whose projects are in the default
		// paddock: only that paddock's Home looks there).
		if rw := m.remoteWatch(); rw != nil && m.reachesFar(a) {
			found, ferr := m.watchRemote(a, home, strings.TrimSpace(sid), rw)
			switch {
			case found && ferr != nil:
				return "", ferr
			case found:
				return fmt.Sprintf("Watching %s on another server: Collie will tell you when it finishes its turn, needs the user, or fails.", strings.TrimSpace(sid)), nil
			}
		}
	}
	if err != nil {
		return "", err
	}
	if err := m.watch(home, s.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Watching %q in %s (now %s): Collie will tell you when it finishes its turn, needs the user, or fails.", s.Title, p.Name, s.Status), nil
}

func (m *Manager) toolUnwatch(a Actor, home, sid string, all bool) (string, error) {
	h, ok := m.st.Session(home)
	if !ok {
		return "", errSessionGone
	}
	if all {
		m.unwatch(home, func(string) bool { return true })
		return fmt.Sprintf("Stopped watching %d session(s).", len(h.Watching)), nil
	}
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return "", errors.New("name a session, or pass all: true")
	}
	if !slices.Contains(h.Watching, sid) {
		return fmt.Sprintf("You were not watching %s.", sid), nil
	}
	m.unwatch(home, func(id string) bool { return id == sid })
	return fmt.Sprintf("Stopped watching %s.", sid), nil
}

func (m *Manager) watchList(a Actor, home string) string {
	h, _ := m.st.Session(home)
	var b strings.Builder
	for _, id := range h.Watching {
		if _, here := m.st.Session(id); !here && m.remoteWatch() != nil {
			b.WriteString(farWatchLine(id))
			continue
		}
		s, ok := m.st.Session(id)
		if !ok || !m.reachesSession(a, s) {
			continue
		}
		p, _ := m.st.Project(s.ProjectID)
		fmt.Fprintf(&b, "- %q (%s) in %s: %s, updated %s\n", s.Title, s.ID, p.Name, s.Status, ago(s.UpdatedAt))
	}
	list := "You watch no sessions."
	if b.Len() > 0 {
		list = "You watch:\n" + b.String()
	}
	b.Reset()
	for _, sc := range m.homeSchedules(a) {
		if sc.Tell == home {
			fmt.Fprintf(&b, "- %q (%s)\n", scheduleName(sc), sc.ID)
		}
	}
	if rt, ok := m.remote.(RemoteTools); ok && m.reachesFar(a) {
		for _, l := range m.schedulesFar(rt, a, nil, home) {
			var items []struct{ ID, Title, ReportsTo string }
			_ = json.Unmarshal([]byte(l.Text), &items)
			for _, it := range items {
				if it.ReportsTo == reportsToThis {
					fmt.Fprintf(&b, "- %q (%s, on %s)\n", it.Title, it.ID, l.Where)
				}
			}
		}
	}
	if b.Len() > 0 {
		list = strings.TrimSuffix(list, "\n") + "\nThese schedules report to this conversation (report_schedule stops that):\n" + b.String()
	}
	return list
}

// ---- read_diff ----

// diffReq is what read_diff was asked for.
type diffReq struct {
	Files     []string
	MaxTokens int
	Base      string // a revision to compare with
	Commits   string // a range, or one commit
}

// opts turns base and commits into what gitutil.Diff takes (zero: the
// session's own changes).
func (r diffReq) opts() (gitutil.DiffOpts, error) {
	base, commits := strings.TrimSpace(r.Base), strings.TrimSpace(r.Commits)
	switch {
	case base != "" && commits != "":
		return gitutil.DiffOpts{}, errors.New("give base or commits, not both")
	case base != "":
		return gitutil.DiffOpts{Base: base}, nil
	case commits == "":
		return gitutil.DiffOpts{}, nil
	case strings.Contains(commits, "..."):
		return gitutil.DiffOpts{}, errors.New("commits takes a range with two dots (a..b), or one commit")
	}
	from, to, isRange := strings.Cut(commits, "..")
	if !isRange {
		return gitutil.DiffOpts{To: commits}, nil
	}
	if from == "" {
		return gitutil.DiffOpts{}, errors.New("say where the range starts: a..b, or a.. for up to HEAD")
	}
	return gitutil.DiffOpts{Base: from, To: cmp.Or(to, "HEAD")}, nil
}

func (m *Manager) toolReadDiff(a Actor, sid string, req diffReq) (string, error) {
	s, p, err := m.workSession(a, sid)
	if err != nil {
		return "", err
	}
	o, err := req.opts()
	if err != nil {
		return "", err
	}
	ch, err := m.sessionChanges(a, s, p, o)
	if errors.Is(err, gitutil.ErrUnknownCommit) {
		return "", fmt.Errorf("%v: git does not know it in the folder of %q (see the commits read_diff lists)", err, s.Title)
	}
	if err != nil {
		return "", err
	}
	return formatDiff(s, p.Name, ch, req), nil
}

const (
	diffDefault = 10000         // about how many tokens an answer takes (see maxToolTokens)
	diffMax     = maxToolTokens // and at most
	diffFiles   = 200           // files listed at most
	diffCommits = 30            // commits listed at most
)

func short(id string) string { return id[:min(len(id), 10)] }

// formatDiff writes a session's changes for the Home agent: what they are
// against, the commits, the files with their size, then the diffs within
// about req.MaxTokens, saying what did not fit.
func formatDiff(s model.Session, project string, ch *gitutil.Changes, req diffReq) string {
	files, maxTokens := req.Files, req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = diffDefault
	}
	maxTokens = min(max(maxTokens, 1000), diffMax)
	var b strings.Builder
	if !ch.Repo {
		return fmt.Sprintf("%q works in %s, which is not a git repository: there is no diff to show.", s.Title, project)
	}
	where := fmt.Sprintf("the folder of %s (branch %s), where %q (%s) works", project, cmp.Or(ch.Branch, "none"), s.Title, s.ID)
	if s.Worktree {
		where = fmt.Sprintf("the branch %s of %q (%s) in %s", cmp.Or(ch.Branch, s.Branch), s.Title, s.ID, project)
	}
	null := ch.Base == gitutil.NullCommit
	if ch.MovedFrom != "" {
		began := "the branch was made from " + short(ch.MovedFrom)
		if ch.Since == "start" {
			began = "the session started at " + short(ch.MovedFrom)
		}
		if ch.MovedFrom == gitutil.NullCommit {
			began = "the session started before the first commit"
		}
		fmt.Fprintf(&b, "Compared from where this branch meets %s (%s), as a pull request would be: %s, and the commits between are already on %s, so they are left out (pass `base` to see them).\n",
			ch.Upstream, short(ch.Base), began, ch.Upstream)
	}
	switch {
	case ch.MovedFrom != "":
		fmt.Fprintf(&b, "Changes in %s since then: its commits and uncommitted work.", where)
		if !s.Worktree {
			b.WriteString(" Other sessions working in that folder (not on their own branch) change it too: the commits say whose work is whose.")
		}
		b.WriteString("\n")
	case ch.To != "" && null:
		fmt.Fprintf(&b, "What the first commit %s changed in %s. Uncommitted work is left out.\n", short(ch.To), where)
	case ch.To != "":
		fmt.Fprintf(&b, "What the commits %s..%s changed in %s. Uncommitted work is left out.\n", short(ch.Base), short(ch.To), where)
	case strings.TrimSpace(req.Base) != "" && null:
		fmt.Fprintf(&b, "Changes in %s, since before its first commit: all commits and the uncommitted work.\n", where)
	case strings.TrimSpace(req.Base) != "":
		fmt.Fprintf(&b, "Changes in %s, since %s (%s): commits since then and the uncommitted work.\n", where, strings.TrimSpace(req.Base), short(ch.Base))
	case ch.Since == "branch":
		fmt.Fprintf(&b, "Changes of %q (%s) in %s, on its branch %s since it was made from %s: its commits and uncommitted work.\n",
			s.Title, s.ID, project, ch.Branch, short(ch.Base))
	case ch.Since == "start" && null:
		fmt.Fprintf(&b, "Changes in %s, since the session started, when the repository had no commits yet: all commits and the uncommitted work.\n", where)
	case ch.Since == "start":
		fmt.Fprintf(&b, "Changes in %s, since the session started at commit %s: commits made since then and the uncommitted work. "+
			"Other sessions working in that folder (not on their own branch) change it too: the commits say whose work is whose.\n", where, short(ch.Base))
	default:
		fmt.Fprintf(&b, "Uncommitted changes in %s.", where)
		if !s.Worktree {
			b.WriteString(" Other sessions working in that folder (not on their own branch) change it too.")
		}
		b.WriteString("\n")
		switch rec := cmp.Or(s.Base, s.StartCommit); {
		case rec != "":
			fmt.Fprintf(&b, "The commit this session began from (%s) is no longer in the repository, so its commits are not shown: pass `base` to compare with another one.\n", short(rec))
		case !s.Worktree:
			b.WriteString("Collie did not record where this session started (it began before Collie did that), so commits it made are not shown: pass `base` (a commit from before its work, see `git log`) to include them.\n")
		}
	}
	if ch.InUpstream != "" {
		fmt.Fprintf(&b, "Some of these commits are already on %s (up to %s): pulled into the folder, or pushed by the session. read_diff with base=%s leaves them out.\n",
			ch.Upstream, short(ch.InUpstream), ch.InUpstream)
	}
	if len(ch.Commits) > 0 {
		b.WriteString("Commits (newest first):\n")
		for i, c := range ch.Commits {
			if i == diffCommits {
				more := fmt.Sprintf("%d", len(ch.Commits)-i)
				if ch.MoreCommits {
					more += "+"
				}
				fmt.Fprintf(&b, "  … and %s more\n", more)
				break
			}
			b.WriteString("  " + c + "\n")
		}
	}
	if len(ch.Files) == 0 {
		b.WriteString("No changed files.")
		return b.String()
	}
	match := fileFilter(files)
	var shown []gitutil.FileChange
	for _, f := range ch.Files {
		if match(f.Path) {
			shown = append(shown, f)
		}
	}
	if len(shown) == 0 {
		fmt.Fprintf(&b, "None of the %d changed files matches %q. They are:\n", len(ch.Files), files)
		for i, f := range ch.Files {
			if i == diffFiles {
				fmt.Fprintf(&b, "  … and %d more\n", len(ch.Files)-i)
				break
			}
			b.WriteString("  " + f.Path + "\n")
		}
		return b.String()
	}
	if len(shown) < len(ch.Files) {
		fmt.Fprintf(&b, "Files (%d of %d changed):\n", len(shown), len(ch.Files))
	} else {
		fmt.Fprintf(&b, "Files (%d):\n", len(shown))
	}
	for i, f := range shown {
		if i == diffFiles {
			fmt.Fprintf(&b, "  … and %d more\n", len(shown)-i)
			break
		}
		fmt.Fprintf(&b, "  %-2s %s", f.Status, f.Path)
		switch add, del := diffStat(f.Diff); {
		case f.Binary:
			b.WriteString("  (binary)")
		case f.Status == "?":
			fmt.Fprintf(&b, "  (new, untracked) +%d", add)
		default:
			fmt.Fprintf(&b, "  +%d -%d", add, del)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// The diffs to show, and what each may take of what is left.
	var diffs []gitutil.FileChange
	var costs []int
	for _, f := range shown {
		d := f.Diff
		if f.Binary || d == "" {
			continue
		}
		if f.Status == "?" {
			d = "diff --git a/" + f.Path + " b/" + f.Path + " (new, untracked)\n" + d
		}
		if !strings.HasSuffix(d, "\n") {
			d += "\n"
		}
		f.Diff = d
		diffs = append(diffs, f)
		costs = append(costs, estTokens(d))
	}
	shares := allot(costs, maxTokens-estTokens(b.String())-300) // and the note on what was cut
	var left, cut []string
	for i, f := range diffs {
		d := f.Diff
		switch share := shares[i]; {
		case costs[i] <= share:
		case share < diffMinShare:
			left = append(left, f.Path)
			continue
		default:
			const rest = "… (the rest of this file's diff is left out)\n"
			d = cutLines(d, share-estTokens(rest)-1) + rest
			cut = append(cut, f.Path)
		}
		b.WriteString(d)
	}
	if len(left) > 0 || len(cut) > 0 {
		fmt.Fprintf(&b, "\n[Cut short to about %d tokens.", maxTokens)
		if len(cut) > 0 {
			fmt.Fprintf(&b, " Shortened: %s.", listPaths(cut))
		}
		if len(left) > 0 {
			fmt.Fprintf(&b, " Left out: %s.", listPaths(left))
		}
		b.WriteString(" Read them with `files` (and a larger max_tokens).]")
	}
	return b.String()
}

func listPaths(ps []string) string {
	if len(ps) > 20 {
		return strings.Join(ps[:20], ", ") + fmt.Sprintf(" and %d more", len(ps)-20)
	}
	return strings.Join(ps, ", ")
}

// diffStat counts the added and removed lines of a one-file diff.
func diffStat(d string) (add, del int) {
	hunk := false
	for _, l := range strings.Split(d, "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			hunk = true
		case !hunk:
		case strings.HasPrefix(l, "+"):
			add++
		case strings.HasPrefix(l, "-"):
			del++
		}
	}
	return add, del
}

// The least of a file's diff worth showing, in tokens: with less room,
// it is left out.
const diffMinShare = 300

// allot shares budget among diffs that would take costs: smallest first,
// each gets what it takes or an even share of what is left, so short
// diffs come whole and the long ones split the rest. A share too small
// to show (diffMinShare) is left to the others.
func allot(costs []int, budget int) []int {
	order := make([]int, len(costs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return costs[order[a]] < costs[order[b]] })
	shares := make([]int, len(costs))
	for n, i := range order {
		share := min(costs[i], max(budget, 0)/(len(order)-n))
		if share < costs[i] && share < diffMinShare {
			continue
		}
		shares[i] = share
		budget -= share
	}
	return shares
}

// cutLines shortens s to about n tokens, at a line end when there is one.
func cutLines(s string, n int) string {
	c := cutTokens(s, n)
	if c == s || strings.HasSuffix(c, "\n") {
		return c
	}
	if i := strings.LastIndexByte(c, '\n'); i > 0 {
		return c[:i+1]
	}
	return c + "\n"
}

// fileFilter matches paths against read_diff's files: paths, folders, and
// glob patterns (* and ? within a name, ** across folders; a pattern
// without a / matches file names in any folder).
func fileFilter(pats []string) func(string) bool {
	var plain []string
	var globs []*regexp.Regexp
	for _, p := range pats {
		p = strings.TrimPrefix(strings.TrimSpace(p), "./")
		switch {
		case p == "":
		case strings.ContainsAny(p, "*?"):
			globs = append(globs, globRe(p))
		default:
			plain = append(plain, strings.TrimSuffix(p, "/"))
		}
	}
	if len(plain) == 0 && len(globs) == 0 {
		return func(string) bool { return true }
	}
	return func(path string) bool {
		for _, p := range plain {
			if path == p || strings.HasPrefix(path, p+"/") {
				return true
			}
		}
		for _, re := range globs {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
}

func globRe(p string) *regexp.Regexp {
	var b strings.Builder
	if strings.Contains(p, "/") {
		b.WriteString("^")
	} else {
		b.WriteString("(^|/)")
	}
	rs := []rune(p)
	for i := 0; i < len(rs); i++ {
		switch c := rs[i]; {
		case c == '*' && i+1 < len(rs) && rs[i+1] == '*':
			i++
			if i+1 < len(rs) && rs[i+1] == '/' {
				i++
				b.WriteString("(.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}
