package session

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Schedules that report to a Home conversation (Schedule.Tell): Collie tells
// it how each run went, in a message like those about the sessions it
// watches, and going out along with them (home_follow.go).
//
//   - Any end of a run is told: it finished, failed, was stopped, couldn't
//     start, was skipped (the first of several in a row), or Collie paused
//     the schedule. So is a run that waits for its owner, one whose turn is
//     over while its work runs on after bgStall, and one that a usage limit
//     stopped: each of those once, and its end when that comes.
//   - A run is told of by what it was noted with (ScheduleRun.Report), from
//     when it starts until its end has been told, never by going through the
//     history: runs from before the conversation was chosen, or noted by a
//     Collie that doesn't know of it, stay untold.
//   - It is told once. The mark goes only when the conversation's agent has
//     the message, and a message written before Collie stopped is found on
//     the timeline (see writtenReports).
//   - While the conversation is in a turn, or at a usage limit, what is to
//     be told waits, and goes out as one message; of more than maxReports
//     runs, the earlier ones are only counted.
//   - The conversation is the owner's own, in the Home of the paddock the
//     schedule's project is in, and none that a schedule started
//     (reportHome). If it is no longer, or it is archived or deleted,
//     nothing is kept for it: the owner hears on their devices, as without
//     one.
//   - No loops: neither a schedule's own runs nor a turn that one of
//     Collie's notifications started can have a schedule report to it
//     (mayReportHere).

// maxReports is how many runs one message tells in full.
const maxReports = 10

var (
	errReportConv     = errors.New("choose one of your own Home conversations")
	errReportArchived = errors.New("that Home conversation is archived")
	errReportRun      = errors.New("a schedule started that conversation: schedules can't report to it, or they could go on setting each other off")
	errReportWall     = errors.New("that Home conversation is in another paddock than the schedule's project")
	errReportUnasked  = errors.New("one of Collie's notifications started this turn, not the user, so no schedule can be set to report here now (their results could set off more schedules without end). " +
		"Tell the user that they can choose this conversation themselves, in Collie under Schedules, or ask you to in a message")
	errReportNowhere = errors.New("there is no Home conversation to report to here")
	errReportFar     = errors.New("that schedule is on another server, and schedules there can't report to Home: its results show in Collie, under Schedules")

	// ErrNoConversation is the answer of a server whose Home conversation
	// can't be told of a schedule's runs, now or later (ReportsElsewhere).
	ErrNoConversation = errors.New("that Home conversation is gone or archived, or schedules can't report to it")
	errReportLater    = errors.New("that Home conversation is busy")
)

// reportConv is uid's Home conversation conv, and the paddock its Home is
// in, if schedules may report to it.
func (m *Manager) reportConv(uid, conv string) (h model.Session, paddock string, err error) {
	h, ok := m.st.Session(conv)
	hp, _ := m.st.Project(h.ProjectID)
	switch {
	case !ok || h.Owner != uid || !hp.Home || hp.OwnerUser != uid || hp.Left != nil:
		err = errReportConv
	case h.Schedule != "":
		err = errReportRun
	case h.Archived:
		err = errReportArchived
	}
	return h, hp.Paddock, err
}

// reportHome is the Home conversation conv, if sc may report to it.
func (m *Manager) reportHome(sc model.Schedule, conv string) (model.Session, error) {
	h, paddock, err := m.reportConv(sc.Owner, conv)
	if err != nil {
		return h, err
	}
	p, ok := m.st.Project(sc.ProjectID)
	// (What a Home wrote stays in its paddock, see homeSeesSchedule.)
	if !ok || m.PaddockOf(p) != paddock || sc.FromHome && sc.Paddock != paddock {
		return h, errReportWall
	}
	return h, nil
}

// checkTell checks a conversation chosen for a schedule to report to.
func (m *Manager) checkTell(sc model.Schedule, conv string) error {
	if m.reportsFar != nil && m.farConv(sc, conv) {
		return nil // checked there, and again with every report
	}
	_, err := m.reportHome(sc, conv)
	return err
}

// mayReportHere says whether the Home agent may have a schedule report to
// the conversation it is in: the turn it is in is the user's.
func (m *Manager) mayReportHere(conv string) error {
	h, ok := m.st.Session(conv)
	switch {
	case !ok:
		return errReportNowhere
	case h.Schedule != "":
		return errReportRun
	case !m.usersTurn(conv):
		return errReportUnasked
	}
	return nil
}

// usersTurn: the user wrote (one of) the messages of the turn the agent is
// in, or, if it went on by itself, of the last one that had any.
func (m *Manager) usersTurn(sid string) bool {
	r, err := m.runtime(sid)
	if err != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	collies := false
	for i := len(r.items) - 1; i >= 0; i-- {
		switch it := r.items[i]; it.Kind {
		case model.KindUser:
			if it.Via == "" {
				return true
			}
			// (After a usage limit, Collie only has it go on: autosend.go.)
			collies = collies || it.Code != autoLimit
		case model.KindResult, model.KindError:
			if collies {
				return false
			}
		}
	}
	return false
}

// ---- what is still to be told ----

// reports notes a new run as one to be told of.
func reports(x *model.Schedule) *model.RunReport {
	if x.Tell == "" {
		return nil
	}
	return &model.RunReport{}
}

// noteTell keeps what is to be told in step with a change of the
// conversation: a run going on when one is chosen is told of too, and
// without one nothing is.
func noteTell(x *model.Schedule, chosen bool) {
	for i := range x.Runs {
		switch r := &x.Runs[i]; {
		case x.Tell == "":
			r.Report = nil
		case chosen && r.Status == model.RunRunning && r.Report == nil:
			r.Report = &model.RunReport{}
		}
	}
	if x.Tell == "" {
		x.Untold = nil
	}
}

// trimRuns cuts the history to maxScheduleRuns, counting the runs still to
// be told of that go.
func trimRuns(x *model.Schedule) {
	if len(x.Runs) <= maxScheduleRuns {
		return
	}
	var n model.UntoldRuns
	if x.Untold != nil {
		n = *x.Untold
	}
	for _, r := range x.Runs[maxScheduleRuns:] {
		if r.Report != nil {
			n.Runs++
			if r.Status != model.RunOK {
				n.Failed++
			}
		}
	}
	if n.Runs > 0 {
		x.Untold = &n
	}
	x.Runs = x.Runs[:maxScheduleRuns]
}

// pauseEntry: the run stands for Collie pausing the schedule (a skipped one
// has the time it was planned for).
func pauseEntry(r model.ScheduleRun) bool {
	return r.Status == model.RunSkipped && r.Planned == 0
}

// dueReports is what there is to tell of the schedule's runs now, the
// earliest first.
func (m *Manager) dueReports(sc model.Schedule) []model.Note {
	var due []model.Note
	var over []string
	for i := len(sc.Runs) - 1; i >= 0; i-- {
		r := sc.Runs[i]
		if r.Report == nil {
			continue
		}
		n, ok, more := m.runNote(sc, r)
		switch {
		case ok:
			due = append(due, n)
		case !more:
			over = append(over, r.ID)
		}
	}
	if len(over) > 0 {
		m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool {
			for i := range x.Runs {
				if slices.Contains(over, x.Runs[i].ID) {
					x.Runs[i].Report = nil
				}
			}
			return true
		})
	}
	return due
}

// runNote describes how a run stands. ok is false when there is nothing to
// tell now; more, then, whether there may be later.
func (m *Manager) runNote(sc model.Schedule, r model.ScheduleRun) (n model.Note, ok, more bool) {
	p, _ := m.st.Project(sc.ProjectID)
	n = model.Note{Title: scheduleName(sc), Project: p.Name, Session: r.SessionID, Schedule: sc.ID, Run: r.ID,
		Trigger: r.Trigger, At: r.At, Missed: r.Missed, Once: sc.Once != "", Next: sc.NextAt, TZ: sc.TZ}
	s, there := m.st.Session(r.SessionID)
	switch {
	case r.SessionID == "" && pauseEntry(r):
		n.Event, n.Detail = "paused", r.Error
		return n, true, false
	case r.SessionID == "" && r.Status == model.RunSkipped:
		n.Event, n.Detail = "skipped", r.Error
		return n, true, false
	case r.SessionID == "" && r.Status == model.RunError:
		n.Event, n.Detail = "notstarted", r.Error
		return n, true, false
	case there && m.SessionVisible(sc.Owner, s):
		return m.sessionReport(n, r, s)
	case r.Status == model.RunRunning:
		return n, false, true // being made, or about to be closed (see runDeleted)
	}
	// Its session is gone: what the run itself says.
	n.Session, n.Event, n.Detail = "", "done", ""
	if r.Status != model.RunOK {
		n.Event, n.Detail = "failed", r.Error
	}
	return n, true, false
}

// sessionReport is runNote for a run with a session.
func (m *Manager) sessionReport(n model.Note, r model.ScheduleRun, s model.Session) (_ model.Note, ok, more bool) {
	told := func(what string) bool { return slices.Contains(r.Report.Told, what) }
	if s.Status == model.StatusStarting || s.Status == model.StatusRunning || s.Status == model.StatusWaiting && told("waiting") {
		return n, false, true
	}
	rt, err := m.runtime(s.ID)
	if err != nil {
		return n, false, true
	}
	items, _ := rt.page(0, 60)
	switch s.Status {
	case model.StatusWaiting:
		if n.Event, n.Detail = pendingAsk(items); n.Event == "question" && s.HomeMayAnswer > 0 {
			n.Rules, n.Until = m.noteRules(s)
		}
		return n, true, true
	case model.StatusError:
		n.Event, n.Detail = "error", cmp.Or(lastError(items), r.Error)
		return n, true, false
	}
	res := turnResult(items)
	if res == nil { // no turn, or one cut short
		if r.Status == model.RunRunning || justSent(items) {
			return n, false, true // on its way
		}
		if n.Event, n.Detail = "error", r.Error; r.Error == runStopped {
			n.Event, n.Detail = "stopped", ""
		}
		return n, true, false
	}
	n.Turn = res.TS
	n.Event, n.Detail = turnOutcome(items)
	if st := res.Result.Status; n.Event == "done" && (st == "interrupted" || st == "error_during_execution") {
		n.Event = "stopped"
	}
	again := n.Turn > r.Report.Turn // a turn not told of yet
	switch {
	case s.Failed == "limit" && !told("limit"):
		n.Event = "limit"
		if s.AutoContinue != nil {
			n.Until = s.AutoContinue.At
		}
		return n, true, true
	case s.AutoContinue != nil:
		return n, false, true
	case told("limit") && !again:
		if !told("goes-on") {
			return n, false, true // unless its owner has it go on
		}
		n.Event, n.Detail = "unfinished", ""
		return n, true, false
	case len(s.Tasks) > 0:
		if told("background") {
			return n, false, true
		}
		if n.Event == "done" {
			if time.Since(time.UnixMilli(n.Turn)) < bgStall {
				return n, false, true
			}
			n.Event = "background"
		}
		for _, t := range s.Tasks {
			n.Background = append(n.Background, cmp.Or(t.Title, t.Kind)+" (started "+ago(t.Started)+")")
		}
		return n, true, true
	case s.Status == model.StatusIdle && m.workJustEnded(s.ID):
		return n, false, true // its agent is likely to take that up
	case told("background") && !again:
		return n, false, false
	}
	return n, true, false
}

// turnResult is the result of the last turn, nil if it has none (yet).
func turnResult(items []*model.Item) *model.Item {
	for i := len(items) - 1; i >= 0 && items[i].Kind != model.KindUser; i-- {
		if it := items[i]; it.Kind == model.KindResult && it.Result != nil {
			return it
		}
	}
	return nil
}

// justSent: the last thing in the session is a message its agent is about to
// get.
func justSent(items []*model.Item) bool {
	n := len(items)
	return n > 0 && items[n-1].Kind == model.KindUser && time.Since(time.UnixMilli(items[n-1].TS)) < time.Minute
}

// noteRunWork notes when the background work of a run ended (see
// trackRun): its agent usually starts a turn on it then, as it does in a
// watched session (holdBackground).
func (m *Manager) noteRunWork(before, s model.Session) {
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	switch {
	case len(before.Tasks) > 0 && len(s.Tasks) == 0 && s.Status == model.StatusIdle:
		if m.runWork == nil {
			m.runWork = map[string]time.Time{}
		}
		m.runWork[s.ID] = time.Now()
	case s.Status != model.StatusIdle:
		delete(m.runWork, s.ID)
	}
}

func (m *Manager) workJustEnded(sid string) bool {
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	at, ok := m.runWork[sid]
	if ok && time.Since(at) >= bgGrace {
		delete(m.runWork, sid)
		return false
	}
	return ok
}

// runDeleted closes the run of a session that was deleted: nothing else
// says that it won't finish.
func (m *Manager) runDeleted(s model.Session) {
	if s.Schedule == "" {
		return
	}
	now := m.now().UnixMilli()
	sc, changed := m.st.UpdateSchedule(s.Schedule, func(x *model.Schedule) bool {
		for i := range x.Runs {
			if r := &x.Runs[i]; r.SessionID == s.ID && r.Status == model.RunRunning {
				finishRun(r, model.RunError, runSessionGone, now)
				return true
			}
		}
		return false
	})
	if changed {
		m.pushSchedule(sc)
	}
}

// ---- telling ----

// tellRuns looks for runs to tell Home conversations of, every
// scheduleTick, and has those told soon (flushNotes).
func (m *Manager) tellRuns() {
	convs, far := map[string]bool{}, map[string]string{}
	for _, sc := range m.st.Schedules() {
		if sc.Tell == "" {
			continue
		}
		due := m.dueReports(sc)
		if len(due) == 0 && sc.Untold == nil {
			continue
		}
		if m.reportsFar != nil && m.farConv(sc, sc.Tell) {
			far[sc.Tell] = sc.Owner
			continue
		}
		h, err := m.reportHome(sc, sc.Tell)
		if err == nil {
			err = m.wakeable(h)
		}
		if err != nil {
			m.dropReports(sc, due)
			continue
		}
		convs[h.ID] = true
	}
	m.noteMu.Lock()
	for id := range convs {
		if b := m.box(id); b.timer == nil {
			m.scheduleNote(id, b)
		}
	}
	m.noteMu.Unlock()
	for id, uid := range far {
		m.goBg(func() { m.tellFar(uid, id) })
	}
}

// reportKeys name what the notes tell of runs.
func reportKeys(notes []model.Note) []string {
	var out []string
	for _, n := range notes {
		out = append(out, fmt.Sprintf("%s/%s/%s/%d", n.Schedule, n.Run, n.Event, n.Turn))
	}
	return out
}

// tells: the message told what n says (or counted the run). It told runs
// that n only counts if it told of each of them, or counted it.
func tells(it *model.Item, n model.Note) bool {
	if n.Schedule == "" {
		return false
	}
	if n.Event == "more" {
		uncounted := n.Count - len(n.Runs) // (those that left the history)
		for _, x := range it.Notes {
			if x.Schedule == n.Schedule && x.Event == "more" {
				uncounted -= x.Count - len(x.Runs)
			}
		}
		return len(n.Runs) > 0 && uncounted <= 0 && !slices.ContainsFunc(n.Runs, func(run string) bool {
			return !slices.ContainsFunc(it.Notes, func(x model.Note) bool {
				return x.Schedule == n.Schedule && (x.Run == run || slices.Contains(x.Runs, run))
			})
		})
	}
	key := reportKeys([]model.Note{n})[0]
	for i, k := range reportKeys(it.Notes) {
		if n.Run != "" && (k == key || slices.Contains(it.Notes[i].Runs, n.Run)) {
			return true
		}
	}
	return false
}

// reportsTo is what there is to tell the Home conversation of its
// schedules' runs now. Beyond maxReports runs, the earlier ones are only
// counted, first those that are over: of the others there is more to come.
func (m *Manager) reportsTo(conv string) []model.Note {
	var due []model.Note
	more := map[string]*model.Note{}
	count := func(n model.Note, runs, failed int) *model.Note {
		x := more[n.Schedule]
		if x == nil {
			x = &model.Note{Schedule: n.Schedule, Title: n.Title, Project: n.Project, Event: "more"}
			more[n.Schedule] = x
		}
		x.Count, x.Failed = x.Count+runs, x.Failed+failed
		return x
	}
	for _, sc := range m.st.Schedules() {
		if sc.Tell != conv {
			continue
		}
		due = append(due, m.dueReports(sc)...)
		if sc.Untold != nil {
			p, _ := m.st.Project(sc.ProjectID)
			count(model.Note{Schedule: sc.ID, Title: scheduleName(sc), Project: p.Name}, sc.Untold.Runs, sc.Untold.Failed)
		}
	}
	sort.SliceStable(due, func(i, j int) bool {
		if a, b := moreToCome(due[i]), moreToCome(due[j]); a != b {
			return b
		}
		return due[i].At < due[j].At
	})
	if n := len(due) - maxReports; n > 0 {
		for _, d := range due[:n] {
			failed := 1
			if d.Event == "done" || d.Event == "background" {
				failed = 0
			}
			x := count(d, 1, failed)
			x.Runs = append(x.Runs, d.Run)
		}
		due = due[n:]
	}
	var out []model.Note
	for _, x := range more {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title+out[i].Schedule < out[j].Title+out[j].Schedule })
	return append(out, due...)
}

func waits(n model.Note) bool { return n.Event == "waiting" || n.Event == "question" }

// moreToCome: the run waits for its owner, or for a usage limit to reset.
func moreToCome(n model.Note) bool { return waits(n) || n.Event == "limit" && n.Until > 0 }

// outgoing are the reports a message to a Home conversation carries.
type outgoing struct {
	notes []model.Note
	// again is a message on its timeline that its agent hasn't got yet, to be
	// sent as it is, alone.
	again *model.Item
	keys  []string // all there was to tell
}

// takeReports is what to tell the Home conversation of its schedules' runs
// in the message going out to it now (nothing while it can't be told). The
// caller sends it, and says how that went (reportsSent).
func (m *Manager) takeReports(h model.Session, b *noteBox) outgoing {
	// At a usage limit its turn would end at once, and Home tell nobody.
	if h.AutoContinue != nil || atLimitNow(h) || m.wakeable(h) != nil {
		return outgoing{}
	}
	var out outgoing
	for _, n := range m.reportsTo(h.ID) {
		if sc, ok := m.st.Schedule(n.Schedule); ok && sc.Tell == h.ID {
			if _, err := m.reportHome(sc, h.ID); err == nil {
				out.notes = append(out.notes, n)
			}
		}
	}
	out, _ = m.claimReports(h.ID, b, out.notes)
	return out
}

// claimReports makes the notes the message that is on its way to the
// conversation, less what is on its timeline already (see writtenReports);
// the caller sends what is left, and says how that went (reportsSent). ok
// is false while they can't be sent.
func (m *Manager) claimReports(conv string, b *noteBox, notes []model.Note) (out outgoing, ok bool) {
	out = outgoing{keys: reportKeys(notes)}
	m.noteMu.Lock()
	// One message at a time; and what its agent didn't start for is not
	// tried again until it did, or there is something else to tell.
	if b.sending || !slices.ContainsFunc(out.keys, func(k string) bool { return !b.failed[k] }) {
		m.noteMu.Unlock()
		return outgoing{}, false
	}
	b.sending = true
	m.noteMu.Unlock()
	out.notes, out.again = m.writtenReports(conv, notes)
	if len(out.notes) == 0 && out.again == nil {
		m.noteMu.Lock()
		b.sending = false
		m.noteMu.Unlock()
	}
	return out, true
}

// atLimitNow: the session's agent stopped at a usage limit that hasn't reset
// yet.
func atLimitNow(s model.Session) bool { return atLimit(&s) && s.ResetsAt > model.NowMs() }

// writtenReports takes out what is on the conversation's timeline already:
// Collie stopped, or the agent didn't start, after it was written there.
// What the agent has answered is told; a message it hasn't is given back to
// be sent as it is, instead of a second one.
func (m *Manager) writtenReports(conv string, notes []model.Note) ([]model.Note, *model.Item) {
	r, err := m.runtime(conv)
	if err != nil || len(notes) == 0 {
		return notes, nil
	}
	items, _ := r.page(0, 400)
	var again *model.Item
	read := false
	for i := len(items) - 1; i >= 0; i-- {
		switch it := items[i]; it.Kind {
		case model.KindUser:
			if slices.ContainsFunc(notes, func(n model.Note) bool { return tells(it, n) }) {
				if read {
					m.markReports(it.Notes)
					notes = slices.DeleteFunc(slices.Clone(notes), func(n model.Note) bool { return tells(it, n) })
				} else {
					again = it
				}
			}
			read = false
		case model.KindText, model.KindThinking, model.KindTool, model.KindResult:
			read = true
		}
	}
	if again != nil {
		return nil, again
	}
	return notes, nil
}

// reportsSent notes that the conversation's agent has the reports, or that
// it couldn't be given them (err).
func (m *Manager) reportsSent(conv string, out outgoing, err error) {
	if err == nil {
		notes := out.notes
		if out.again != nil {
			notes = out.again.Notes
		}
		m.markReports(notes)
	}
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	b := m.box(conv)
	b.sending = false
	if err != nil {
		b.failed = map[string]bool{}
		for _, k := range out.keys {
			b.failed[k] = true
		}
	}
}

// reportedAnyway: what the conversation would be told of a session it
// watches is in the reports of its schedules' runs, or will be.
func (m *Manager) reportedAnyway(conv string, n model.Note, runs []model.Note) bool {
	if slices.ContainsFunc(runs, func(r model.Note) bool { return r.Session == n.Session }) {
		return true
	}
	s, _ := m.st.Session(n.Session)
	sc, ok := m.st.Schedule(s.Schedule)
	return ok && sc.Tell == conv && !waits(n) && n.Issue == "" &&
		slices.ContainsFunc(sc.Runs, func(r model.ScheduleRun) bool { return r.SessionID == s.ID && r.Report != nil })
}

// markReports notes on the runs what their conversation has been told.
func (m *Manager) markReports(notes []model.Note) {
	bySchedule := map[string][]model.Note{}
	for _, n := range notes {
		if n.Schedule != "" {
			bySchedule[n.Schedule] = append(bySchedule[n.Schedule], n)
		}
	}
	for id, notes := range bySchedule {
		m.st.UpdateSchedule(id, func(x *model.Schedule) bool {
			for _, n := range notes {
				if n.Event == "more" && n.Count > len(n.Runs) {
					x.Untold = nil
				}
				for i := range x.Runs {
					r := &x.Runs[i]
					switch {
					case r.Report == nil:
					case r.ID == n.Run:
						r.Report = toldOf(r.Report, n)
					case slices.Contains(n.Runs, r.ID):
						r.Report = nil
					}
				}
			}
			return true
		})
	}
}

// toldOf is what is left to tell of a run after the note.
func toldOf(rep *model.RunReport, n model.Note) *model.RunReport {
	told := slices.Clone(rep.Told)
	switch {
	case waits(n):
		told = append(told, "waiting")
	case n.Event == "limit":
		if told = append(told, "limit"); n.Until > 0 {
			told = append(told, "goes-on")
		}
	case len(n.Background) > 0:
		told = append(told, "background")
	default:
		return nil
	}
	return &model.RunReport{Told: told, Turn: max(rep.Turn, n.Turn)}
}

// ---- the owner's devices ----

// reportsRun: the owner hears from Home how the session's turn that just
// ended without a failure went, as it is a run their Home conversation is
// told of. What failed, or waits for them, they are notified of all the
// same (see homeTells, for turns Home started).
func (m *Manager) reportsRun(s model.Session) bool {
	if s.Schedule == "" {
		return false
	}
	sc, ok := m.st.Schedule(s.Schedule)
	if !ok || sc.Tell == "" || !slices.ContainsFunc(sc.Runs, func(r model.ScheduleRun) bool { return r.SessionID == s.ID && r.Report != nil }) {
		return false
	}
	if m.reportsFar != nil && m.farConv(sc, sc.Tell) {
		return m.reportsFar.Reachable(sc.Owner, sc.Tell)
	}
	h, err := m.reportHome(sc, sc.Tell)
	return err == nil && m.takesReports(h)
}

// takesReports: the Home conversation can be told soon, now or once its
// turn is over.
func (m *Manager) takesReports(h model.Session) bool {
	if m.wakeable(h) != nil || atLimitNow(h) {
		return false
	}
	m.noteMu.Lock()
	defer m.noteMu.Unlock()
	b := m.notes[h.ID]
	return b == nil || len(b.failed) == 0
}

// dropReports gives up telling of the schedule's runs: there is no
// conversation to tell.
func (m *Manager) dropReports(sc model.Schedule, due []model.Note) {
	m.markReports(due)
	if sc.Untold != nil {
		m.st.UpdateSchedule(sc.ID, func(x *model.Schedule) bool { x.Untold = nil; return true })
	}
	m.notifyInstead(due)
}

// notifyInstead notifies the owner of the runs that Home was to tell them
// of, and now won't.
func (m *Manager) notifyInstead(due []model.Note) {
	for _, n := range due {
		s, ok := m.st.Session(n.Session)
		if !ok || !s.HomeTells || m.homeFollows(s) {
			continue
		}
		s, _ = m.updateSession(s.ID, func(x *model.Session) { x.HomeTells = false })
		if s.ForUser(s.Owner).Unread && settled(s.Status) && !s.Quiet && m.Notify != nil {
			m.goBg(func() { m.notifyStatus(s, "done") })
		}
	}
}

// ---- the message ----

// reportLine is a run as the Home agent reads of it.
func reportLine(n model.Note) string {
	when := func(ms int64) string { return time.UnixMilli(ms).In(zone(n.TZ)).Format("Jan 2 15:04 MST") }
	var b strings.Builder
	fmt.Fprintf(&b, "- Schedule %q (%s, project %s)", n.Title, n.Schedule, n.Project)
	if n.Event == "more" {
		fmt.Fprintf(&b, ": %d more of its runs before these, %d of them failed or didn't run (list_schedules shows the latest).", n.Count, n.Failed)
		return b.String()
	}
	if n.Event == "paused" {
		fmt.Fprintf(&b, ": it doesn't run until the user turns it on again. %s", n.Detail)
		return b.String()
	}
	switch {
	case n.Trigger == model.RunManual:
		b.WriteString(", its run started by hand at " + when(n.At))
	case n.Trigger == model.RunCatchUp && n.Missed > 1:
		fmt.Fprintf(&b, ", its late run of %s for %d planned times when Collie wasn't running", when(n.At), n.Missed)
	case n.Trigger == model.RunCatchUp:
		b.WriteString(", its late run of " + when(n.At))
	default:
		b.WriteString(", its run of " + when(n.At))
	}
	if n.Session != "" {
		b.WriteString(" (session " + n.Session + ")")
	}
	b.WriteString(" ")
	said := func() {
		if n.Detail != "" {
			fmt.Fprintf(&b, " Its last message: %q", n.Detail)
		}
	}
	next := func() {
		switch {
		case n.Once:
			b.WriteString(" It was to run once: the user can run it now or choose a new time.")
		case n.Next != 0:
			b.WriteString(" It runs next at " + when(n.Next) + ".")
		}
	}
	switch n.Event {
	case "done":
		b.WriteString("finished.")
		said()
	case "background":
		fmt.Fprintf(&b, "finished its turn a while ago, but work it started is still running in the background: %s. Collie tells you again if it ends another turn.", strings.Join(n.Background, "; "))
		said()
	case "stopped":
		b.WriteString("was stopped before it finished.")
		said()
	case "failed":
		fmt.Fprintf(&b, "ended with an error: %q", n.Detail)
		if len(n.Background) > 0 {
			fmt.Fprintf(&b, " Work it started is still running in the background: %s. Collie tells you again if it ends another turn.", strings.Join(n.Background, "; "))
		}
	case "error":
		fmt.Fprintf(&b, "stopped with an error: %q", n.Detail)
	case "limit":
		fmt.Fprintf(&b, "stopped at a usage limit: %q", n.Detail)
		if n.Until > 0 {
			fmt.Fprintf(&b, " Collie has it go on by itself around %s, and tells you then how that went: no need to send it a message for that.", when(n.Until))
		} else {
			b.WriteString(" It doesn't go on by itself. If the user has it go on, Collie tells you how that went.")
		}
	case "unfinished":
		b.WriteString("was to go on by itself after the usage limit, but no longer is: it stays unfinished.")
	case "waiting":
		fmt.Fprintf(&b, "is waiting for the user to approve: %s", n.Detail)
	case "question":
		fmt.Fprintf(&b, "has a question for the user: %q", n.Detail)
		b.WriteString(noteRulesText(n))
	case "notstarted":
		fmt.Fprintf(&b, "couldn't start, so it has no session: %q", n.Detail)
		next()
	case "skipped":
		fmt.Fprintf(&b, "didn't run: %q", n.Detail)
		if !n.Once {
			b.WriteString(" You aren't told of more skipped in a row for that.")
		}
		next()
	}
	return b.String()
}

// ---- Home conversations on another server ----

// ReportsElsewhere tells the users' Home conversations on another server
// how the runs of schedules here went (see NotesElsewhere, for the sessions
// they watch).
type ReportsElsewhere interface {
	// Reachable says whether uid's conversation conv can be told now (see
	// TakesReports): while it can't, Collie notifies the owner on their
	// devices as usual, and tells Home later. A turn's end waits for the
	// answer: it has to come soon.
	Reachable(uid, conv string) bool
	// TellRuns has that server write the notes to the conversation
	// (ReportsFromElsewhere there). They count as told once it returns nil;
	// ErrNoConversation gives them up, and after any other error Collie
	// tries again.
	TellRuns(uid, conv string, notes []model.Note) error
}

// SetReportsElsewhere has schedules here report to Home conversations on
// another server (before the server serves).
func (m *Manager) SetReportsElsewhere(r ReportsElsewhere) { m.reportsFar = r }

// farConv: conv isn't this server's, and as a Home conversation elsewhere,
// which is in the default paddock, could be told of the schedule's runs.
func (m *Manager) farConv(sc model.Schedule, conv string) bool {
	if _, here := m.st.Session(conv); here || conv == "" {
		return false
	}
	p, ok := m.st.Project(sc.ProjectID)
	return ok && !p.Home && m.PaddockOf(p) == "" && sc.Paddock == ""
}

func (m *Manager) tellFar(uid, conv string) {
	m.noteMu.Lock()
	b := m.box(conv)
	if b.sending {
		m.noteMu.Unlock()
		return
	}
	b.sending = true
	m.noteMu.Unlock()
	out := outgoing{notes: m.reportsTo(conv)}
	var err error
	if len(out.notes) > 0 {
		err = m.reportsFar.TellRuns(uid, conv, out.notes)
		if errors.Is(err, ErrNoConversation) {
			m.notifyInstead(out.notes)
			err = nil
		}
	}
	m.reportsSent(conv, out, err)
}

// MayReportFromElsewhere checks a Home conversation here that a schedule of
// uid's on another server is to report to: those are in the default paddock.
func (m *Manager) MayReportFromElsewhere(uid, conv string) error {
	_, paddock, err := m.reportConv(uid, conv)
	if err == nil && paddock != "" {
		err = errReportWall
	}
	return err
}

// TakesReports says whether uid's Home conversation here can be told soon of
// the runs of their schedules on another server (ReportsElsewhere.Reachable).
func (m *Manager) TakesReports(uid, conv string) bool {
	h, _ := m.st.Session(conv)
	return m.MayReportFromElsewhere(uid, conv) == nil && m.takesReports(h)
}

// reportWait is how long ReportsFromElsewhere waits for the agent to start.
var reportWait = time.Minute

// ReportsFromElsewhere tells uid's Home conversation here of the runs of
// their schedules on another server. It returns nil once the conversation's
// agent has the notes, or if it had them already and that server didn't hear
// of it; ErrNoConversation if it can't be told. After any other error the
// server calls again, with what there is to tell then: what Collie wrote on
// the timeline, and stopped before the agent had it, goes to the agent then.
func (m *Manager) ReportsFromElsewhere(uid, conv string, notes []model.Note) error {
	h, _ := m.st.Session(conv)
	if m.MayReportFromElsewhere(uid, conv) != nil || m.wakeable(h) != nil {
		return ErrNoConversation
	}
	m.noteMu.Lock()
	b := m.box(conv)
	soon := time.Since(b.last) < noteGap
	m.noteMu.Unlock()
	if soon || !settled(h.Status) || h.AutoContinue != nil || atLimitNow(h) {
		return errReportLater
	}
	// (A schedule here is none of that server's: it can't mark its runs.)
	notes = slices.DeleteFunc(slices.Clone(notes), func(n model.Note) bool {
		_, here := m.st.Schedule(n.Schedule)
		return n.Schedule == "" || here
	})
	if len(notes) == 0 {
		return nil
	}
	out, ok := m.claimReports(conv, b, notes)
	if !ok {
		return errReportLater
	}
	done := make(chan error, 1)
	sent := func(err error) { m.reportsSent(conv, out, err); done <- err }
	switch {
	case out.again != nil:
		if err := m.resend(h, out, sent); err != nil {
			return err
		}
	case len(out.notes) == 0:
		return nil
	default:
		m.noteMu.Lock()
		b.last = time.Now()
		m.noteMu.Unlock()
		if err := m.deliverNotes(h, out.notes, sent); err != nil {
			return err
		}
	}
	select {
	case err := <-done:
		if err == nil && out.again != nil {
			return errReportLater // there may be more to tell than it did
		}
		return err
	case <-time.After(reportWait):
	case <-m.bg.stopped():
	}
	return errReportLater
}
