package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// Home asks, the user confirms. Home never marks an issue Done itself: its
// tool propose_done only has Collie put a card in its conversation (an
// item of model.KindDoneAsk), which also brings the conversation into the
// user's Needs you (Session.DoneAsk). Nothing changes until the user
// answers the card in Collie (AnswerDoneAsk): they confirm, with any
// issues they don't want unticked, or decline. Home has no tool that
// answers it, and nothing written in the conversation counts as an answer:
// only the user's own request to Collie does. So whatever steers Home (an
// issue's description, a session's output, a page it read) can't get an
// issue marked Done.
//
// Home asks about the issues it reaches (in a paddock, only those of the
// paddock's projects). Collie marks each confirmed one Done if it is still
// open, the user still sees it, and it is still in that Home's paddock.
// The history says the user did it, as their Home proposed (Text "home").

const (
	maxDoneAskIssues  = 100  // in one request
	maxDoneAsksOpen   = 10   // unanswered, in one Home conversation
	maxDoneAskReason  = 1000 // characters
	doneAskItemPrefix = "done-"
)

var homeDoneAskDef = map[string]any{
	"name": "propose_done",
	"description": "Ask the user to mark issues Done. Collie shows them a card in this conversation and under Needs you, every issue ticked; they untick any they don't want, then confirm, or decline. " +
		"Nothing changes until they do, and only they can: you have no way to answer it, and nothing said in the chat counts as their answer. " +
		"Use it for work that is done but that Collie didn't mark: merged by squash or rebase without `Closes KEY`, fixed by another issue's work, finished outside Collie. Check first (read_issue, read_diff). " +
		"Then tell the user in a line that the card waits for them. Its answer says only that the card is shown; read_issue or list_issues show later what they confirmed.",
	"inputSchema": obj(map[string]any{
		"issues": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": fmt.Sprintf("Keys of the issues (API-41), at most %d", maxDoneAskIssues)},
		"reason": prop("string", "Why they are done, in a line or two, in the user's language: the card shows it"),
	}, "issues"),
}

// toolProposeDone is propose_done, for the Home agent a in the
// conversation tc.session.
func (m *Manager) toolProposeDone(tc *toolConn, a issueActor, raw json.RawMessage) (string, error) {
	var p struct {
		Issues []string `json:"issues"`
		Reason string   `json:"reason"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	s, ok := m.st.Session(tc.session)
	if tc.session == "" || !ok || !m.toolSessionOK(tc.scope, s.ID) {
		return "", errors.New("Collie doesn't know which Home conversation this is; it needs a restart of the conversation (stop it, then send a message)")
	}
	var refs []string
	for _, r := range p.Issues {
		if r = strings.TrimSpace(r); r != "" && !slices.Contains(refs, r) {
			refs = append(refs, r)
		}
	}
	switch {
	case len(refs) == 0:
		return "", errors.New("name the issues to mark Done (their keys)")
	case len(refs) > maxDoneAskIssues:
		return "", fmt.Errorf("at most %d issues in one request: ask about the rest after the user answers", maxDoneAskIssues)
	}
	reason, err := clipText(m.redactorFor(s).text(p.Reason), maxDoneAskReason, "the reason")
	if err != nil {
		return "", err
	}
	var list []model.DoneAskIssue
	var unknown, done, canceled []string
	for _, ref := range refs {
		x, err := m.visibleIssue(a.Actor, ref)
		switch {
		case err != nil:
			unknown = append(unknown, ref)
		case x.Status == model.IssueDone:
			done = append(done, x.Key)
		case x.Status == model.IssueCanceled:
			canceled = append(canceled, x.Key)
		case !slices.ContainsFunc(list, func(o model.DoneAskIssue) bool { return o.ID == x.ID }):
			pr, _ := m.issueProject(x.ProjectID)
			list = append(list, model.DoneAskIssue{ID: x.ID, Key: x.Key, Title: x.Title, Project: pr.Name, Status: x.Status})
		}
	}
	if len(unknown) > 0 {
		return "", fmt.Errorf("no issue %s (see list_issues); nothing was asked", strings.Join(unknown, ", "))
	}
	var notes []string
	if len(done) > 0 {
		notes = append(notes, "already done: "+strings.Join(done, ", "))
	}
	if len(canceled) > 0 {
		notes = append(notes, "canceled, so left as they are (the user moves them if need be): "+strings.Join(canceled, ", "))
	}
	if len(list) == 0 {
		return "Nothing to ask: " + strings.Join(notes, "; ") + ".", nil
	}
	r, err := m.runtime(s.ID)
	if err != nil {
		return "", err
	}
	if _, waiting := r.doneAsks(); waiting >= maxDoneAsksOpen {
		return "", fmt.Errorf("%d requests to mark issues Done already wait for the user in this conversation: wait for their answer", waiting)
	}
	r.sinkPut(&model.Item{ID: doneAskItemPrefix + model.NewID(), Kind: model.KindDoneAsk, Done: true,
		DoneAsk: &model.DoneAsk{Issues: list, Reason: reason, State: model.DoneAskPending}})
	m.countDoneAsks(s.ID)
	keys := make([]string, len(list))
	for i, x := range list {
		keys[i] = x.Key
	}
	out := fmt.Sprintf("Asked the user to confirm marking %d issues Done (%s): a card shows them here and under Needs you. "+
		"Nothing changes until they confirm it there, and they may untick some; you can't answer it for them.", len(list), strings.Join(keys, ", "))
	if len(notes) > 0 {
		out += " Not asked: " + strings.Join(notes, "; ") + "."
	}
	return out, nil
}

// doneAsks counts the issues of the conversation's unanswered requests to
// mark issues Done, and the requests.
func (r *Runtime) doneAsks() (issues, asks int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	for _, it := range r.items {
		if it.Kind == model.KindDoneAsk && it.DoneAsk != nil && it.DoneAsk.State == model.DoneAskPending {
			issues += len(it.DoneAsk.Issues)
			asks++
		}
	}
	return issues, asks
}

// doneAskItem is a copy of the conversation's request id, if it is one.
func (r *Runtime) doneAskItem(id string) (*model.Item, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureLoaded()
	i, ok := r.idx[id]
	if !ok || r.items[i].Kind != model.KindDoneAsk || r.items[i].DoneAsk == nil {
		return nil, false
	}
	return r.items[i].Clone(), true
}

// countDoneAsks sets the conversation's Session.DoneAsk.
func (m *Manager) countDoneAsks(sid string) {
	r, err := m.runtime(sid)
	if err != nil {
		return
	}
	n, _ := r.doneAsks()
	m.updateSession(sid, func(s *model.Session) { s.DoneAsk = n })
}

// DoneAskReply answers a Home agent's request to mark issues Done:
// Confirm lists the issues (ids) the user left ticked, or Decline turns it
// down.
type DoneAskReply struct {
	Confirm []string `json:"confirm"`
	Decline bool     `json:"decline"`
}

var errDoneAskAnswered = errors.New("this request was answered already")

// AnswerDoneAsk answers the request (a timeline item) of the user's Home
// conversation sid: only the user, in Collie, never their Home agent.
func (m *Manager) AnswerDoneAsk(a Actor, sid, item string, rep DoneAskReply) (model.DoneAsk, error) {
	if a.Via != "" || a.ID == "" {
		return model.DoneAsk{}, fmt.Errorf("%w: only the user answers this, in Collie", ErrForbidden)
	}
	s, err := m.ownSession(a.ID, sid)
	if err != nil {
		return model.DoneAsk{}, err
	}
	p, ok := m.st.Project(s.ProjectID)
	if !ok || !p.Home || !strings.HasPrefix(item, doneAskItemPrefix) {
		return model.DoneAsk{}, ErrNotFound
	}
	r, err := m.runtime(sid)
	if err != nil {
		return model.DoneAsk{}, err
	}
	m.doneAskMu.Lock()
	defer m.doneAskMu.Unlock()
	it, ok := r.doneAskItem(item)
	if !ok {
		return model.DoneAsk{}, ErrNotFound
	}
	da := it.DoneAsk
	if da.State != model.DoneAskPending {
		return *da, errDoneAskAnswered
	}
	if rep.Decline {
		da.State = model.DoneAskDeclined
	} else {
		var ticked []string
		for _, id := range rep.Confirm {
			if !slices.ContainsFunc(da.Issues, func(x model.DoneAskIssue) bool { return x.ID == id }) {
				return model.DoneAsk{}, errors.New("an issue that isn't in this request")
			}
			if !slices.Contains(ticked, id) {
				ticked = append(ticked, id)
			}
		}
		if len(ticked) == 0 {
			return model.DoneAsk{}, errors.New("tick an issue to mark Done, or keep them open")
		}
		// What the Home that asked reaches: its paddock's projects.
		home := m.toolActor(a.ID, p.Paddock)
		for _, x := range da.Issues {
			if !slices.Contains(ticked, x.ID) {
				continue
			}
			if m.doneByConfirm(a, home, sid, x.ID) {
				da.Done = append(da.Done, x.ID)
			} else {
				da.Skipped = append(da.Skipped, x.ID)
			}
		}
		da.State = model.DoneAskConfirmed
	}
	da.At = model.NowMs()
	it.By = a.ID
	r.sinkPut(it)
	m.countDoneAsks(sid)
	return *da, nil
}

// doneByConfirm marks the issue Done for the user a, who confirmed their
// Home agent's request (home is that agent, sid its conversation): if it
// is open, a still sees it and it is still within home's reach.
func (m *Manager) doneByConfirm(a, home Actor, sid, id string) bool {
	x, ok := m.st.Issue(id)
	if !ok || !m.IssueVisible(a.ID, x) || !m.issueReaches(home, x) {
		return false
	}
	p, _ := m.issueProject(x.ProjectID)
	m.issueMu.Lock()
	defer m.issueMu.Unlock()
	// (Moved to another paddock in between?)
	p, err := m.projectNow(home, p)
	if err != nil {
		return false
	}
	before, ok := m.st.Issue(id)
	if !ok || before.ProjectID != p.ID {
		return false
	}
	nx, changed := m.st.UpdateIssue(id, func(cur *model.Issue) bool {
		if !issueOpen(*cur) {
			return false
		}
		now := model.NowMs()
		addEvent(cur, model.IssueEvent{At: now, By: a.ID, Session: sid, Kind: "status", From: cur.Status, To: model.IssueDone, Text: "home"})
		if cur.Status == model.IssueTriage {
			cur.Suggested = ""
		}
		cur.Status, cur.DoneAt, cur.UpdatedAt = model.IssueDone, now, now
		return true
	})
	if !changed {
		return false
	}
	nx = m.withKey(nx)
	m.pushIssue(nx)
	m.issueChanged(before, nx)
	m.record(a, m.issueEntry(p, nx, audit.Entry{Action: audit.IssueDone, Detail: map[string]any{"from": before.Status, "why": "home", "home": sid}}))
	return true
}
