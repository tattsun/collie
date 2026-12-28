package session

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/tattsun/collie/internal/model"
)

// What a waiting session asks (Session.Asking), so that its owner's list
// says more than that it waits. It is what the request's card in the
// conversation is headed with (askPurpose in web/src/components/Timeline.tsx).

// askingMax is how much of a request the list gets, in characters.
const askingMax = 160

// asking is what a waiting session waits for (Session.Waits): an answer to
// a question when its latest open request is one, else an approval; and
// what that request asks, nil if there is none on the timeline.
func (m *Manager) asking(sid string) (string, *model.Asking) {
	s, _ := m.st.Session(sid)
	m.mu.Lock()
	r := m.rts[sid]
	m.mu.Unlock()
	if r == nil {
		return model.WaitsApproval, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var last *model.Item
	n := 0
	for _, it := range r.items {
		if it.Kind == model.KindDoneAsk || !openAsk(it) {
			continue // (requests to mark issues Done have a count of their own: DoneAsk)
		}
		last = it
		n += max(1, len(it.Ask.Questions))
	}
	switch {
	case last == nil:
		return model.WaitsApproval, nil
	case last.Kind == model.KindQuestion:
		return model.WaitsQuestion, r.askingOf(last, s.Cwd, n-1)
	}
	return model.WaitsApproval, r.askingOf(last, s.Cwd, n-1)
}

// askingOf says a request in a line, more others waiting with it. r.mu must
// be held.
func (r *Runtime) askingOf(it *model.Item, cwd string, more int) *model.Asking {
	if r.cur == nil {
		return nil // no agent that could take an answer
	}
	// Masked once more: what an item's questions say isn't yet (redactor.item).
	line := func(s string) string { return askingLine(r.cur.red.text(s), askingMax) }
	a := &model.Asking{More: more}
	ask := it.Ask
	if it.Kind == model.KindQuestion {
		if len(ask.Questions) > 0 {
			a.Text = line(ask.Questions[0].Question)
		} else {
			a.Text = line(ask.Title)
		}
		return a
	}
	a.Tool = ask.Tool
	if ask.Tool == "ExitPlanMode" {
		return a // (a plan: that it is ready is all there is to say)
	}
	var in map[string]any
	_ = json.Unmarshal(ask.Input, &in)
	str := func(k string) string {
		s, _ := in[k].(string)
		return strings.TrimSpace(s)
	}
	detail := ""
	for _, k := range []string{"command", "file_path", "notebook_path", "pattern", "url", "query", "path", "description", "prompt", "name"} {
		if detail = str(k); detail != "" {
			if filepath.IsAbs(detail) && k != "command" {
				if rel, err := filepath.Rel(cwd, detail); err == nil && !strings.HasPrefix(rel, "..") {
					detail = rel
				}
			}
			break
		}
	}
	title := strings.TrimSpace(ask.Title)
	switch d := str("description"); {
	case d != "" && d != detail:
		a.Text = line(d)
	case title != "" && !strings.HasSuffix(detail, title):
		a.Text = line(title)
	default:
		a.Detail = line(detail)
	}
	return a
}

// askingLine is the first line of s that says something, at most n characters
// of it, without what could garble the row it is shown in (control
// characters, and those that turn the direction of the text).
func askingLine(s string, n int) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")
	first = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, first)
	first = strings.Join(strings.Fields(first), " ")
	if c := []rune(first); len(c) > n {
		return strings.TrimSpace(string(c[:n-1])) + "…"
	}
	if strings.TrimSpace(rest) != "" && first != "" {
		return first + " …"
	}
	return first
}

// nextAsking: a request of the session was answered or withdrawn. While
// others are open, it goes on waiting, for the latest of them.
func (m *Manager) nextAsking(sid string) {
	waits, asking := m.asking(sid)
	if asking == nil {
		return // the last one: the agent goes on, and its status says so
	}
	m.updateSession(sid, func(s *model.Session) {
		if s.Status == model.StatusWaiting {
			s.Waits, s.Asking = waits, asking
		}
	})
}
