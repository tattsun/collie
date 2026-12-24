package session

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/model"
)

// ---- read_session ----

// read_session numbers a conversation's entries from #1, in the order
// they first appeared (the store keeps that order), so a number read once
// keeps naming the same entry.

// Sizes in (estimated) tokens: see maxToolTokens.
const (
	readDefault = 12000               // about how long an answer is
	readMax     = maxToolTokens - 500 // and at most, the lines above the entries aside
	readShort   = 150                 // what is kept of an older message that doesn't fit whole
)

type readReq struct {
	Session   string `json:"session"`
	Last      int    `json:"last"`
	Before    int    `json:"before"`
	Entry     int    `json:"entry"`
	Offset    int    `json:"offset"`
	MaxTokens int    `json:"max_tokens"`
	// Attachments lists the attachments instead (see home_files.go).
	Attachments bool `json:"attachments"`
}

// readBudget is about how many tokens the entries may take: n if given,
// else def, never more than readMax.
func readBudget(n, def int) int {
	if n <= 0 {
		return def
	}
	return min(max(n, 1000), readMax)
}

func (m *Manager) toolReadSession(a Actor, here string, req readReq) (string, error) {
	s, p, err := m.viewSession(a, req.Session)
	if err != nil {
		return "", err
	}
	_, total, err := m.Items(a, s.ID, 0, 0)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	switch {
	case p.Home && s.ID == here:
		fmt.Fprintf(&b, "This Home conversation (the one you are in) %q (%s)", s.Title, s.ID)
	case p.Home:
		fmt.Fprintf(&b, "Home conversation %q (%s)", s.Title, s.ID)
	default:
		fmt.Fprintf(&b, "Session %q (%s) in project %s", s.Title, s.ID, p.Name)
	}
	fmt.Fprintf(&b, " — %s (model %s, effort %s), mode %s, status %s, updated %s.\n",
		s.Agent, orDefault(s.Model), orDefault(s.Effort), s.Mode, s.Status, ago(s.UpdatedAt))
	if req.Attachments {
		return m.readAttachments(a, s, &b)
	}
	if req.Entry != 0 {
		return m.readEntry(a, s, total, req, &b)
	}
	switch {
	case total == 0:
		b.WriteString("No entries yet.")
		return b.String(), nil
	case req.Before == 1:
		b.WriteString("There are no entries before #1.")
		return b.String(), nil
	}
	last := req.Last
	if last <= 0 {
		last = 40
	}
	last = min(last, 200)
	before := 0 // the latest
	if req.Before > 1 {
		before = req.Before - 1 // entries numbered below req.Before
	}
	items, start, err := m.Items(a, s.ID, before, last)
	if err != nil {
		return "", err
	}
	items = m.withQuotes(items)
	type part struct {
		n    int
		it   *model.Item
		text string
	}
	var parts []part
	latest := -1 // the latest assistant message: always whole
	for i, it := range items {
		if t := formatItem(it, start+i+1); t != "" {
			if it.Kind == model.KindText {
				latest = len(parts)
			}
			parts = append(parts, part{start + i + 1, it, t})
		}
	}
	// The newest entries first, whole while they fit; then older messages
	// shortened to their start; then the rest is left out. The latest
	// assistant message counts for at most 3/4 of the budget, so what led
	// up to it gets some room, and the whole answer stays within readMax.
	budget := readBudget(req.MaxTokens, readDefault)
	shown := make([]string, len(parts))
	var shortened []string
	size, all, from := 0, 0, len(parts) // size counts against budget, all against readMax
	for from > 0 {
		pt := parts[from-1]
		t := pt.text
		cost := estTokens(t)
		switch {
		case from-1 == latest:
			if room := max(readMax-all-100, 1000); cost > room { // too long for any answer
				t = cutTokens(t, room)
				t += fmt.Sprintf("\n[… continues: read the rest with entry=%d, offset=%d]\n", pt.n, runes(t))
				cost = estTokens(t)
			}
		case size+cost <= budget && all+cost <= readMax:
		default:
			short, ok := shortItem(pt.it, pt.n)
			if cost = estTokens(short); !ok || size+cost > budget || all+cost > readMax {
				goto done
			}
			t = short
			shortened = append(shortened, fmt.Sprintf("#%d", pt.n))
		}
		shown[from-1] = t
		all += cost
		if from-1 == latest {
			size += min(cost, budget*3/4)
		} else {
			size += cost
		}
		from--
	}
done:
	if from == len(parts) {
		fmt.Fprintf(&b, "No entries to show among #%d–#%d (of %d).\n", start+1, start+len(items), total)
		return b.String(), nil
	}
	first, lastN := parts[from].n, parts[len(parts)-1].n
	fmt.Fprintf(&b, "Entries #%d–#%d of %d.", first, lastN, total)
	if first > 1 {
		fmt.Fprintf(&b, " Earlier ones are not shown: read them with before=%d", first)
		if from > 0 {
			b.WriteString(" (some were left out for length)")
		}
		b.WriteString(".")
	}
	b.WriteString("\n")
	if len(shortened) > 0 {
		for i, j := 0, len(shortened)-1; i < j; i, j = i+1, j-1 {
			shortened[i], shortened[j] = shortened[j], shortened[i]
		}
		fmt.Fprintf(&b, "Shortened for length (only their start is shown): %s. Read one whole with entry=<its number>.\n", listPaths(shortened))
	}
	b.WriteString("\n")
	b.WriteString(strings.Join(shown[from:], "\n"))
	return b.String(), nil
}

// readEntry answers read_session's entry: that one entry whole, from
// offset (in characters) on, as much as the budget allows.
func (m *Manager) readEntry(a Actor, s model.Session, total int, req readReq, b *strings.Builder) (string, error) {
	n := req.Entry
	if n < 1 || n > total {
		return "", fmt.Errorf("no entry #%d: the conversation has %d entries (#1–#%d)", n, total, total)
	}
	items, _, err := m.Items(a, s.ID, n, 1)
	if err != nil || len(items) != 1 {
		return "", fmt.Errorf("no entry #%d", n)
	}
	items = m.withQuotes(items)
	text := formatEntry(items[0], n)
	runes := utf8.RuneCountInString(text)
	off := min(max(req.Offset, 0), runes)
	rest := text
	for i := 0; i < off; i++ {
		_, w := utf8.DecodeRuneInString(rest)
		rest = rest[w:]
	}
	chunk := cutTokens(rest, readBudget(req.MaxTokens, readMax))
	end := off + utf8.RuneCountInString(chunk)
	switch {
	case off == 0 && end == runes:
		fmt.Fprintf(b, "Entry #%d of %d, whole.\n\n", n, total)
	default:
		fmt.Fprintf(b, "Entry #%d of %d: characters %d–%d of %d.", n, total, off, end, runes)
		if end < runes {
			fmt.Fprintf(b, " Read on with entry=%d, offset=%d.", n, end)
		}
		b.WriteString("\n\n")
	}
	b.WriteString(chunk)
	return b.String(), nil
}

// who says who wrote a user entry.
func who(it *model.Item) string {
	switch it.Via {
	case "home":
		return "user (sent by you, the Home agent)"
	case "schedule":
		return "user (sent by one of their schedules)"
	case "collie":
		if it.Code != "" { // (autosend.go)
			return "Collie (to have the agent go on by itself, not from the user)"
		}
		return "Collie (a notification about watched sessions, not from the user)"
	}
	return "user"
}

// attachments notes what came with a user message.
func attachments(it *model.Item) string {
	var s string
	if len(it.Images) > 0 {
		s += images(it.Images)
	}
	if len(it.Files) > 0 {
		s += " [attached: " + fileList(it.Files) + "]"
	}
	return s
}

// images notes images with their ids (get_attachment, show_media).
func images(ids []string) string {
	return fmt.Sprintf(" [%d image(s): ids %s]", len(ids), strings.Join(ids, ", "))
}

// fileList names files with their ids and sizes.
func fileList(files []model.File) string {
	var names []string
	for _, f := range files {
		names = append(names, fmt.Sprintf("%s (id %s, %s)", clip(f.Name, 100), f.ID, sizeLabel(f.Size)))
	}
	return strings.Join(names, ", ")
}

// shortItem is an older message cut to its start, saying so; ok is false
// for what has no shorter form (it is short already, or not a message).
func shortItem(it *model.Item, n int) (string, bool) {
	var head string
	switch it.Kind {
	case model.KindUser:
		head = fmt.Sprintf("### #%d %s\n", n, who(it))
	case model.KindText:
		head = fmt.Sprintf("### #%d assistant\n", n)
	default:
		return "", false
	}
	if estTokens(it.Text) <= 2*readShort {
		return "", false
	}
	start := cutTokens(it.Text, readShort)
	return fmt.Sprintf("%s%s\n[… shortened: %d of %d characters shown. Read it whole with entry=%d]%s\n",
		head, strings.TrimRight(start, "\n"), utf8.RuneCountInString(start), utf8.RuneCountInString(it.Text), n, attachments(it)), true
}

// formatItem is one entry of read_session's list: messages whole, the
// rest in a line (see formatEntry for all of it).
func formatItem(it *model.Item, n int) string {
	switch it.Kind {
	case model.KindUser:
		return fmt.Sprintf("### #%d %s\n%s%s\n", n, who(it), it.Text, attachments(it))
	case model.KindText:
		if strings.TrimSpace(it.Text) == "" {
			return ""
		}
		return fmt.Sprintf("### #%d assistant\n%s\n", n, it.Text)
	case model.KindTool:
		if it.Tool == nil {
			return ""
		}
		line := fmt.Sprintf("- #%d tool %s %s", n, it.Tool.Name, clip(string(it.Tool.Input), 200))
		if it.Tool.Status != "" {
			line += " → " + it.Tool.Status
		}
		if it.Tool.Status == "error" && it.Tool.Output != "" {
			line += ": " + clip(it.Tool.Output, 300)
		}
		if len(it.Images) > 0 {
			line += images(it.Images)
		}
		return line
	case model.KindMedia:
		var files []string
		for _, f := range it.Media {
			name := f.Name
			if f.Caption != "" {
				name += " (" + clip(f.Caption, 100) + ")"
			}
			files = append(files, name+" [id "+f.ID+"]")
		}
		var line string
		if len(files) > 0 {
			line = fmt.Sprintf("- #%d showed the user %s", n, strings.Join(files, ", "))
		}
		if len(it.Files) > 0 {
			if line == "" {
				line = fmt.Sprintf("- #%d attached files", n)
			} else {
				line += ", and attached files"
			}
			line += " " + fileList(it.Files)
		}
		if it.Text != "" {
			line += ": " + clip(it.Text, 300)
		}
		return line
	case model.KindApproval, model.KindQuestion:
		if it.Ask == nil {
			return ""
		}
		what := it.Ask.Title
		if what == "" && it.Kind == model.KindQuestion && len(it.Ask.Questions) > 0 {
			what = "question: " + it.Ask.Questions[0].Question
		}
		if what == "" {
			what = it.Ask.Tool
		}
		if it.Ask.State == "pending" {
			return fmt.Sprintf("- #%d WAITING FOR THE USER: %s", n, clip(what, 300))
		}
		return fmt.Sprintf("- #%d asked the user: %s (%s %s)%s", n, clip(what, 200), it.Ask.State, clip(it.Ask.Answer, 100), homeAnswerNote(it))
	case model.KindDoneAsk:
		return fmt.Sprintf("- #%d %s", n, doneAskLine(it))
	case model.KindPlan:
		var b strings.Builder
		fmt.Fprintf(&b, "- #%d plan:", n)
		for _, st := range it.Plan {
			fmt.Fprintf(&b, "\n  [%s] %s", st.Status, clip(st.Step, 200))
		}
		return b.String()
	case model.KindNotice:
		return fmt.Sprintf("- #%d notice: %s", n, clip(it.Text, 500))
	case model.KindError:
		return fmt.Sprintf("- #%d error: %s", n, clip(it.Text, 1000))
	case model.KindResult:
		if it.Result == nil {
			return fmt.Sprintf("- #%d turn finished", n)
		}
		st := it.Result.Status
		if st == "" {
			st = "success"
		}
		if it.Result.IsError && it.Text != "" {
			return fmt.Sprintf("- #%d turn failed: %s", n, clip(it.Text, 500))
		}
		return fmt.Sprintf("- #%d turn finished (%s)", n, st)
	}
	return ""
}

// formatEntry is one entry whole, for read_session's entry: a tool call
// with its whole input and output, an approval with what it showed.
func formatEntry(it *model.Item, n int) string {
	var b strings.Builder
	section := func(name, text string) {
		if strings.TrimSpace(text) != "" {
			fmt.Fprintf(&b, "%s:\n%s\n", name, strings.TrimRight(text, "\n"))
		}
	}
	switch it.Kind {
	case model.KindUser:
		fmt.Fprintf(&b, "### #%d %s\n%s%s\n", n, who(it), it.Text, attachments(it))
	case model.KindText:
		fmt.Fprintf(&b, "### #%d assistant\n%s\n", n, it.Text)
	case model.KindTool:
		if it.Tool == nil {
			break
		}
		fmt.Fprintf(&b, "### #%d tool %s", n, it.Tool.Name)
		if it.Tool.Status != "" {
			b.WriteString(" → " + it.Tool.Status)
		}
		if len(it.Images) > 0 {
			fmt.Fprintf(&b, " [%d image(s)]", len(it.Images))
		}
		b.WriteString("\n")
		section("Input", indentJSON(it.Tool.Input))
		section("Output", it.Tool.Output)
		section("Diff", it.Tool.Diff)
	case model.KindApproval, model.KindQuestion:
		if it.Ask == nil {
			break
		}
		what := "asked the user"
		if it.Ask.State == "pending" {
			what = "WAITING FOR THE USER"
		}
		fmt.Fprintf(&b, "### #%d %s: %s\n", n, what, it.Ask.Title)
		if it.Ask.Tool != "" {
			fmt.Fprintf(&b, "Tool: %s\n", it.Ask.Tool)
		}
		section("Input", indentJSON(it.Ask.Input))
		section("Shown", it.Ask.Body)
		for i, q := range it.Ask.Questions {
			kind := ""
			switch {
			case q.Secret:
				kind = " (a secret)"
			case q.Multi:
				kind = " (one or more options)"
			}
			if q.Other || len(q.Options) == 0 {
				kind += " (takes text)"
			}
			fmt.Fprintf(&b, "Question %d%s: %s\n", i+1, kind, q.Question)
			for _, o := range q.Options {
				fmt.Fprintf(&b, "  - %s", o.Label)
				if o.Description != "" {
					b.WriteString(": " + o.Description)
				}
				b.WriteString("\n")
			}
		}
		if it.Ask.State != "pending" {
			fmt.Fprintf(&b, "State: %s%s\n", it.Ask.State, homeAnswerNote(it))
			section("Answer", it.Ask.Answer)
		}
	case model.KindMedia:
		b.WriteString(formatItem(it, n) + "\n")
		section("Text", it.Text)
	case model.KindPlan:
		fmt.Fprintf(&b, "### #%d plan\n", n)
		for _, st := range it.Plan {
			fmt.Fprintf(&b, "[%s] %s\n", st.Status, st.Step)
		}
	case model.KindNotice, model.KindError:
		fmt.Fprintf(&b, "### #%d %s\n%s\n", n, it.Kind, it.Text)
	default:
		b.WriteString(formatItem(it, n) + "\n")
	}
	if b.Len() == 0 {
		fmt.Fprintf(&b, "### #%d (%s, nothing to show)\n", n, it.Kind)
	}
	return b.String()
}

func indentJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // commands and code are full of < > &
	enc.SetIndent("", "  ")
	if enc.Encode(v) != nil {
		return string(raw)
	}
	return b.String()
}

// homeAnswerNote says that the user's Home agent answered a question, and
// whether the user took that back.
func homeAnswerNote(it *model.Item) string {
	h := it.HomeAnswer
	if h == nil {
		return ""
	}
	s := fmt.Sprintf(" — answered by the user's Home agent, under rule %s %q", h.Rule, clip(h.RuleText, 100))
	if h.RevokedAt != 0 {
		s += fmt.Sprintf("; the user revoked that answer and answered %s", clip(h.Answer, 100))
	}
	return s
}

// doneAskLine says what came of a Home agent's request to mark issues Done.
func doneAskLine(it *model.Item) string {
	d := it.DoneAsk
	if d == nil {
		return "asked the user to mark issues Done"
	}
	keys := func(ids []string) string {
		var out []string
		for _, x := range d.Issues {
			if ids == nil || slices.Contains(ids, x.ID) {
				out = append(out, x.Key)
			}
		}
		return strings.Join(out, ", ")
	}
	what := "asked the user to mark issues Done: " + keys(nil)
	switch d.State {
	case model.DoneAskPending:
		return what + " (WAITING FOR THE USER to confirm it in Collie)"
	case model.DoneAskDeclined:
		return what + " (the user declined)"
	}
	what += " (the user confirmed"
	if len(d.Done) > 0 {
		what += "; marked Done: " + keys(d.Done)
	}
	if len(d.Skipped) > 0 {
		what += "; left as they were, being done, canceled or out of reach by then: " + keys(d.Skipped)
	}
	if n := len(d.Issues) - len(d.Done) - len(d.Skipped); n > 0 {
		what += fmt.Sprintf("; %d unticked", n)
	}
	return what + ")"
}
