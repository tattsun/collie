package session

import (
	"encoding/json"
	"fmt"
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
	line := func(s string) string { return askingLine(s, askingMax) } // (masked already: redactor.item)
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
// of it, with the characters one can't see named (seen).
func askingLine(s string, n int) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")
	first = strings.Join(strings.Fields(seen(first)), " ")
	if c := []rune(first); len(c) > n {
		return strings.TrimSpace(string(c[:n-1])) + "…"
	}
	if strings.TrimSpace(rest) != "" && first != "" {
		return first + " …"
	}
	return first
}

// seen is s with the characters one can't see (control characters, those that
// turn the direction of the text or have no width) as their code points, so
// that what is read is what is there. Spaces, tabs and line ends stay, and
// what emoji are put together with. The same as in web/src/asked.ts.
func seen(s string) string {
	if !strings.ContainsFunc(s, unseen) {
		return s
	}
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		var was, next rune
		if i > 0 {
			was = rs[i-1]
		}
		if i+1 < len(rs) {
			next = rs[i+1]
		}
		switch {
		case !unseen(r),
			r == '\r' && next == '\n',
			(r == '\ufe0e' || r == '\ufe0f') && was != 0 && (next == '\u20e3' || was > 0x7f && !unseen(was)),
			r == '\u200d' && (unicode.In(was, unicode.So, unicode.Sk) || was == '\ufe0f') && unicode.Is(unicode.So, next):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		}
	}
	return b.String()
}

func unseen(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r >= 0xfff9 && r <= 0xfffb:
		return true
	case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
		return false
	}
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)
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
