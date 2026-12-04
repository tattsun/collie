package session

import (
	"encoding/json"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// What an agent is doing right now (Session.Activity), for the web UI's
// room, where each session's agent goes to its desk, the server rack or
// the bookshelf by what it does. Only the timeline's viewers get its
// items, so the kind of the latest one goes on the session, which
// everyone who can see the session gets.
//
// Agents can call several tools a second: changes go out at most every
// activityGap, the latest one winning, and only while the turn lasts.

// activityGap is the least time between two changes of a session's activity.
const activityGap = 2 * time.Second

// activity is a Session.Activity with its label.
type activity struct{ kind, label string }

// activityState is a Runtime's: what it last noted and when it last sent.
type activityState struct {
	want  activity
	timer *time.Timer
	at    time.Time
}

// noteActivity notes what the timeline item says the agent does, if it
// says. r.mu must be held.
func (r *Runtime) noteActivity(it *model.Item) {
	a, ok := activityOf(it)
	if !ok || a == r.act.want {
		return
	}
	r.act.want = a
	if r.act.timer != nil {
		return // goes out with the pending change
	}
	d := max(activityGap-time.Since(r.act.at), 0)
	r.act.timer = time.AfterFunc(d, func() { r.m.runBg(r.flushActivity) })
}

// forgetActivity: the turn is over, the next one starts afresh. r.mu must
// be held.
func (r *Runtime) forgetActivity() { r.act.want = activity{} }

// flushActivity puts what was last noted on the session, if its turn
// goes on.
func (r *Runtime) flushActivity() {
	r.mu.Lock()
	a := r.act.want
	r.act.timer = nil
	r.act.at = time.Now()
	r.mu.Unlock()
	if a == (activity{}) {
		return
	}
	r.m.updateSession(r.id, func(s *model.Session) {
		if !inTurn(s.Status) {
			return // it ended meanwhile
		}
		s.Activity, s.ActivityLabel = a.kind, a.label
	})
}

// inTurn: the agent is starting or at work on a turn (waiting for an
// answer included), so its activity stands.
func inTurn(status string) bool {
	return status == model.StatusStarting || status == model.StatusRunning || status == model.StatusWaiting
}

// activityOf is what a timeline item says the agent does: a tool it runs,
// or that it thinks or writes. Finished items say nothing, and nor does a
// tool call whose input is still streaming in (Claude's start with none):
// the whole call follows, and its label with it.
func activityOf(it *model.Item) (activity, bool) {
	switch {
	case it.Done:
		return activity{}, false
	case it.Kind == model.KindThinking:
		return activity{kind: "think"}, true
	case it.Kind == model.KindText:
		return activity{kind: "write"}, true
	case it.Kind == model.KindTool:
		if it.Tool == nil || it.Tool.Status != "running" || noInput(it.Tool.Input) {
			return activity{}, false
		}
		return toolActivity(it.Tool.Name, it.Tool.Input), true
	}
	return activity{}, false
}

func noInput(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "{}", "null":
		return true
	}
	return false
}

// toolActivity sorts a tool by what it does, with a short label. Codex's
// tools come here under Claude's names (see agent/codex.go).
func toolActivity(name string, raw json.RawMessage) activity {
	var in struct {
		FilePath     string   `json:"file_path"`
		Path         string   `json:"path"`
		NotebookPath string   `json:"notebook_path"`
		Files        []string `json:"files"`
		Command      string   `json:"command"`
		Pattern      string   `json:"pattern"`
		Query        string   `json:"query"`
		URL          string   `json:"url"`
		Description  string   `json:"description"`
	}
	_ = json.Unmarshal(raw, &in) // unknown input: no label
	file := in.FilePath
	for _, f := range append([]string{in.NotebookPath, in.Path}, in.Files...) {
		if file == "" {
			file = f
		}
	}
	var a activity
	switch name {
	case "Edit", "MultiEdit", "Write", "NotebookEdit", "Patch":
		a = activity{"edit", fileName(file)}
	case "Read", "NotebookRead", "ViewImage", "LS":
		a = activity{"read", fileName(file)}
	case "Grep", "Glob":
		a = activity{"read", in.Pattern}
	case "Bash", "BashOutput", "KillShell", "KillBash":
		a = activity{"run", commandWords(in.Command)}
	case "WebSearch":
		a = activity{"web", in.Query}
	case "WebFetch":
		a = activity{"web", host(in.URL)}
	case "Task", "Agent":
		a = activity{"agent", in.Description}
	case "TodoWrite", "TaskCreate", "TaskUpdate", "ExitPlanMode":
		a = activity{"think", ""}
	default:
		label := name
		if strings.HasPrefix(name, "mcp__") {
			label = name[strings.LastIndex(name, "__")+2:]
		}
		a = activity{"tool", label}
	}
	a.label = clip(strings.Join(strings.Fields(a.label), " "), 40)
	return a
}

func fileName(p string) string {
	if p == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(p, `\`, "/"))
}

func host(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Hostname()
	}
	return ""
}

// commandWords is the gist of a shell command: the program of its first
// part that isn't a cd, and its first argument when that is a plain word
// ("npm test", "go vet", "git commit"). Assignments, options' values,
// quoted strings and the rest of the line stay out.
func commandWords(cmd string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
	for _, part := range strings.FieldsFunc(line, func(r rune) bool { return r == '&' || r == '|' || r == ';' }) {
		f := strings.Fields(part)
		for len(f) > 0 && strings.Contains(f[0], "=") {
			f = f[1:] // FOO=bar cmd
		}
		if len(f) == 0 || f[0] == "cd" || f[0] == "(" {
			continue
		}
		words := path.Base(f[0])
		if len(f) > 1 && plainWord(f[1]) {
			words += " " + f[1]
		}
		return words
	}
	return ""
}

// plainWord: a subcommand or a file name, nothing that could carry a
// value (an option such as -pPASSWORD, an assignment, a quoted string, a
// long token).
func plainWord(w string) bool {
	if len(w) > 24 || strings.HasPrefix(w, "-") {
		return false
	}
	for _, r := range w {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:", r)
		if !ok {
			return false
		}
	}
	return w != ""
}
