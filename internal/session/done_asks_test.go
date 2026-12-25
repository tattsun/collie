package session

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// doneAskItems are the requests to mark issues Done in a conversation.
func doneAskItems(t *testing.T, m *Manager, sid string) []*model.Item {
	t.Helper()
	r, err := m.runtime(sid)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := r.page(0, 1000)
	var out []*model.Item
	for _, it := range items {
		if it.Kind == model.KindDoneAsk {
			out = append(out, it)
		}
	}
	return out
}

func TestHomeAsksTheUserConfirms(t *testing.T) {
	m := homeFixture(t)
	withAudit(t, m)
	alice := Actor{ID: "alice"}
	pa, pt := "pa", "pt"
	var xs []model.Issue
	for _, title := range []string{"one", "two", "three"} {
		x, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr(title)})
		if err != nil {
			t.Fatal(err)
		}
		xs = append(xs, x)
	}
	team, err := m.CreateIssue(alice, IssueReq{ProjectID: &pt, Title: ptr("team work")})
	if err != nil {
		t.Fatal(err)
	}
	done, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("finished"), Status: ptr(model.IssueDone)})
	if err != nil {
		t.Fatal(err)
	}
	home := homeConn("alice", "h1")

	// Home's tools have it, and it is allowed unasked: it only asks.
	if !slices.Contains(homeReadTools, "propose_done") {
		t.Error("propose_done needs the user's approval first")
	}
	if text, isErr := callOn(t, m, home, "update_issue", map[string]any{"issue": xs[0].Key, "status": "done"}); !isErr {
		t.Errorf("Home marked an issue done: %s", text)
	}
	if text, isErr := callOn(t, m, home, "propose_done", map[string]any{"issues": []string{xs[0].Key, "AL-99"}}); !isErr || !strings.Contains(text, "AL-99") {
		t.Errorf("an unknown issue: %s", text)
	}
	if len(doneAskItems(t, m, "h1")) != 0 {
		t.Fatal("asked anyway")
	}
	text, isErr := callOn(t, m, home, "propose_done", map[string]any{"issues": []string{xs[0].Key, xs[1].Key, team.ID, done.Key, xs[0].Key}, "reason": "Merged in #12"})
	if isErr || !strings.Contains(text, "3 issues") || !strings.Contains(text, "already done: "+done.Key) {
		t.Fatalf("propose_done: %s", text)
	}
	asks := doneAskItems(t, m, "h1")
	if len(asks) != 1 {
		t.Fatalf("cards: %d", len(asks))
	}
	ask := asks[0]
	if d := ask.DoneAsk; d.State != model.DoneAskPending || d.Reason != "Merged in #12" || len(d.Issues) != 3 || d.Issues[2].Key != team.Key || d.Issues[2].Project != "teamproj" {
		t.Fatalf("card: %+v", d)
	}
	if s, _ := m.st.Session("h1"); s.DoneAsk != 3 || s.ForUser("bob").DoneAsk != 0 {
		t.Errorf("needs you: %d", s.DoneAsk)
	}
	for _, x := range xs {
		if mustGet(t, m, x.ID).Status != model.IssueTodo {
			t.Fatal("changed before the user answered")
		}
	}
	if text, isErr := callOn(t, m, home, "read_session", map[string]any{"session": "h1"}); isErr || !strings.Contains(text, "WAITING FOR THE USER to confirm") {
		t.Errorf("Home reads its conversation: %s", text)
	}

	// Only the user answers, in Collie: not their Home, not someone else.
	confirm := DoneAskReply{Confirm: []string{xs[0].ID, team.ID}}
	if _, err := m.AnswerDoneAsk(m.toolActor("alice", ""), "h1", ask.ID, confirm); !errors.Is(err, ErrForbidden) {
		t.Errorf("Home answered: %v", err)
	}
	if _, err := m.AnswerDoneAsk(Actor{ID: "bob"}, "h1", ask.ID, confirm); err == nil {
		t.Error("bob answered alice's")
	}
	if _, err := m.AnswerDoneAsk(alice, "h1", ask.ID, DoneAskReply{Confirm: []string{done.ID}}); err == nil {
		t.Error("confirmed an issue that isn't in the request")
	}
	if _, err := m.AnswerDoneAsk(alice, "h1", ask.ID, DoneAskReply{}); err == nil {
		t.Error("confirmed nothing")
	}
	if _, err := m.AnswerDoneAsk(alice, "a1", ask.ID, confirm); err == nil {
		t.Error("answered in a session that isn't a Home conversation")
	}

	// She unticks the second: the others are done, as Home proposed.
	da, err := m.AnswerDoneAsk(alice, "h1", ask.ID, confirm)
	if err != nil {
		t.Fatal(err)
	}
	if da.State != model.DoneAskConfirmed || !slices.Equal(da.Done, []string{xs[0].ID, team.ID}) || len(da.Skipped) != 0 || da.At == 0 {
		t.Errorf("answer: %+v", da)
	}
	for _, x := range []model.Issue{xs[0], team} {
		got := mustGet(t, m, x.ID)
		ev := got.Events[len(got.Events)-1]
		if got.Status != model.IssueDone || ev.By != "alice" || ev.Via != "" || ev.Text != "home" || ev.Session != "h1" || ev.From != model.IssueTodo {
			t.Errorf("%s: %s %+v", got.Key, got.Status, ev)
		}
	}
	if mustGet(t, m, xs[1].ID).Status != model.IssueTodo {
		t.Error("the unticked one is done")
	}
	if ask = doneAskItems(t, m, "h1")[0]; ask.DoneAsk.State != model.DoneAskConfirmed || ask.By != "alice" {
		t.Errorf("card after: %+v by %q", ask.DoneAsk, ask.By)
	}
	if s, _ := m.st.Session("h1"); s.DoneAsk != 0 {
		t.Errorf("still needs her: %d", s.DoneAsk)
	}
	if _, err := m.AnswerDoneAsk(alice, "h1", ask.ID, confirm); !errors.Is(err, errDoneAskAnswered) {
		t.Errorf("answered twice: %v", err)
	}
	got, _ := m.Audit.Query(audit.Filter{Actions: []string{audit.IssueDone}})
	if len(got) != 2 || got[0].Actor != "alice" || got[0].Detail["why"] != "home" || got[0].Detail["home"] != "h1" {
		t.Errorf("audit: %+v", got)
	}
	if text := m.issueText(alice, mustGet(t, m, team.ID), true); !strings.Contains(text, "confirming their Home's proposal") {
		t.Errorf("history: %s", text)
	}

	// Declined: nothing changes. Done meanwhile: skipped.
	callOn(t, m, home, "propose_done", map[string]any{"issues": []string{xs[1].Key}})
	callOn(t, m, home, "propose_done", map[string]any{"issues": []string{xs[2].Key}})
	asks = doneAskItems(t, m, "h1")
	if s, _ := m.st.Session("h1"); len(asks) != 3 || s.DoneAsk != 2 {
		t.Fatalf("%d cards, needs %d", len(asks), s.DoneAsk)
	}
	if da, err := m.AnswerDoneAsk(alice, "h1", asks[1].ID, DoneAskReply{Decline: true}); err != nil || da.State != model.DoneAskDeclined {
		t.Errorf("decline: %+v %v", da, err)
	}
	if mustGet(t, m, xs[1].ID).Status != model.IssueTodo {
		t.Error("declined, yet done")
	}
	if _, err := m.PatchIssue(alice, xs[2].ID, IssueReq{Status: ptr(model.IssueCanceled)}); err != nil {
		t.Fatal(err)
	}
	if da, err := m.AnswerDoneAsk(alice, "h1", asks[2].ID, DoneAskReply{Confirm: []string{xs[2].ID}}); err != nil || !slices.Equal(da.Skipped, []string{xs[2].ID}) {
		t.Errorf("skipped: %+v %v", da, err)
	}
	if mustGet(t, m, xs[2].ID).Status != model.IssueCanceled {
		t.Error("a canceled issue was marked done")
	}
	if text, _ := callOn(t, m, home, "read_session", map[string]any{"session": "h1"}); !strings.Contains(text, "the user declined") || !strings.Contains(text, "left as they were") {
		t.Errorf("Home reads the answers: %s", text)
	}
}

// However much Home goes on after it asked, the request comes with what the
// conversation opens with, so that it can be answered; once answered, it
// stays in its place only.
func TestDoneAskFarBack(t *testing.T) {
	m := homeFixture(t)
	alice, pa := Actor{ID: "alice"}, "pa"
	x, err := m.CreateIssue(alice, IssueReq{ProjectID: &pa, Title: ptr("one")})
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "propose_done", map[string]any{"issues": []string{x.Key}}); isErr {
		t.Fatal(text)
	}
	ask := doneAskItems(t, m, "h1")[0]
	r, err := m.runtime("h1")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 400 {
		r.sinkPut(&model.Item{ID: fmt.Sprintf("later-%d", i), Kind: model.KindText, Text: "x", Done: true})
	}
	opens := func() (first *model.Item, n, early int) {
		r.mu.Lock()
		defer r.mu.Unlock()
		snap := r.snapshot(300)
		items := snap["items"].([]*model.Item)
		return items[0], len(items), snap["early"].(int)
	}
	if first, n, early := opens(); first.ID != ask.ID || n != 301 || early != 1 {
		t.Errorf("opens with %s first, %d items, %d early", first.ID, n, early)
	}
	if da, err := m.AnswerDoneAsk(alice, "h1", ask.ID, DoneAskReply{Confirm: []string{x.ID}}); err != nil || !slices.Equal(da.Done, []string{x.ID}) {
		t.Fatalf("%+v %v", da, err)
	}
	if first, n, early := opens(); first.ID == ask.ID || n != 300 || early != 0 {
		t.Errorf("answered, it opens with %s first, %d items, %d early", first.ID, n, early)
	}
}

// A conversation has a few requests waiting at most, each of a bounded
// size, and none without a conversation to show it in.
func TestDoneAskLimits(t *testing.T) {
	m := homeFixture(t)
	pa := "pa"
	x, err := m.CreateIssue(Actor{ID: "alice"}, IssueReq{ProjectID: &pa, Title: ptr("one")})
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := callOn(t, m, homeConn("alice", ""), "propose_done", map[string]any{"issues": []string{x.Key}}); !isErr {
		t.Errorf("without a conversation: %s", text)
	}
	if text, isErr := callOn(t, m, homeConn("alice", "a1"), "propose_done", map[string]any{"issues": []string{x.Key}}); !isErr {
		t.Errorf("in a project's session: %s", text)
	}
	many := make([]string, maxDoneAskIssues+1)
	for i := range many {
		many[i] = "AL-" + string(rune('a'+i%26)) + strings.Repeat("x", i)
	}
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "propose_done", map[string]any{"issues": many}); !isErr {
		t.Errorf("too many: %s", text)
	}
	for i := 0; i < maxDoneAsksOpen; i++ {
		if text, isErr := callOn(t, m, homeConn("alice", "h1"), "propose_done", map[string]any{"issues": []string{x.Key}}); isErr {
			t.Fatalf("request %d: %s", i, text)
		}
	}
	if text, isErr := callOn(t, m, homeConn("alice", "h1"), "propose_done", map[string]any{"issues": []string{x.Key}}); !isErr || !strings.Contains(text, "wait for their answer") {
		t.Errorf("one more: %s", text)
	}
}
