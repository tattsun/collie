package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The Home tools across servers: with a Remote that also answers them
// (RemoteTools), Home lists the projects, sessions and schedules there
// with this server's own, and a tool about one of them runs there, as the
// user (CallToolHere on the other server).

// RemoteTools is a Remote whose projects, sessions and schedules the Home
// tools reach too: Collie asks it about those it doesn't have, and adds
// what it lists to its own lists.
type RemoteTools interface {
	// ToolLists are a listing tool's answers elsewhere (list_projects,
	// list_sessions, list_schedules), for a, called with args.
	ToolLists(a Actor, tool string, args json.RawMessage) []RemoteList
	// CallTool runs tool elsewhere, where the project, session or
	// schedule args names is (see CallToolHere); found is false when it
	// isn't anywhere there.
	CallTool(a Actor, tool string, args json.RawMessage) (text string, found bool, err error)
}

// RemoteList is one place's answer to a listing tool.
type RemoteList struct {
	Where string // its name, each item's "server"
	Text  string // the tool's answer there
	Err   string // why there is none
}

// homeTool runs a Home tool: here, or where what it names is. The files
// Home attaches are read here first (see homeFilesArg); what no session
// took is deleted afterwards.
func (m *Manager) homeTool(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	raw, files, err := m.homeFilesArg(tc, name, orEmpty(raw))
	if err != nil {
		return "", err
	}
	defer m.dropUnsent(files)
	return m.homeToolWhere(tc, name, raw, len(files) > 0)
}

func (m *Manager) homeToolWhere(tc *toolConn, name string, raw json.RawMessage, files bool) (string, error) {
	rt, ok := m.remote.(RemoteTools)
	a := m.scopeActor(tc.scope)
	if !ok || !m.reachesFar(a) {
		// (A Home in a paddock other than the default one reaches only
		// this server's projects of its paddock.)
		return m.homeToolHere(tc, name, raw)
	}
	if name == "start_session" {
		raw = m.issueProjectArg(a, orEmpty(raw))
	}
	if err := m.homeAnswersOn(a.ID); name == "answer_question" && err != nil {
		return "", err // (checked here: elsewhere, this Home isn't known)
	}
	kind, ref := toolRef(name, raw)
	switch {
	case name == "archive_session":
		return m.archiveAcross(tc, rt, a, raw)
	case (name == "watch_session" || name == "unwatch_session") && m.remoteWatch() != nil:
		// Watched from here (home_watch_elsewhere.go).
	case ref != "":
		if m.hasRef(a, kind, ref) {
			break
		}
		watches := name == "start_session" && m.remoteWatch() != nil
		if watches && tc.session == "" {
			raw = withField(orEmpty(raw), "watch", false) // no conversation to tell
		}
		call := rt.CallTool
		if files {
			rf, ok := rt.(RemoteToolFiles)
			if !ok {
				return "", fmt.Errorf("no %s %q here (see list_projects and list_sessions); if it is on another server, %w", kind, ref, errFilesElsewhere)
			}
			call = rf.CallToolWithFiles
		}
		if name == "create_schedule" || name == "report_schedule" {
			var err error
			if raw, err = m.convArg(tc, raw, name == "create_schedule"); err != nil {
				return "", err
			}
		}
		if text, found, err := call(a, name, orEmpty(raw)); found {
			if err == nil && watches {
				text = m.watchStarted(a, tc.session, text)
			}
			return text, err
		}
	case name == "list_projects" || name == "list_sessions" || name == "list_schedules":
		text, err := m.homeToolHere(tc, name, raw)
		if err != nil {
			return "", err
		}
		if name == "list_schedules" {
			return mergeLists(text, m.schedulesFar(rt, a, raw, tc.session)), nil
		}
		return mergeLists(text, rt.ToolLists(a, name, orEmpty(raw))), nil
	}
	return m.homeToolHere(tc, name, raw)
}

// convField names, in the arguments of a schedule tool that goes to another
// server, the Home conversation asking: a schedule there may report to it
// (see ReportsElsewhere).
const convField = "collie_conversation"

// tellField is, in list_schedules' answer of another server, the id of the
// Home conversation here that a schedule there reports to, when that isn't
// the one asking.
const tellField = "collie_reports_to"

// schedulesFar are the answers elsewhere to list_schedules for the Home
// conversation conv, naming the conversations here that schedules report to.
func (m *Manager) schedulesFar(rt RemoteTools, a Actor, raw json.RawMessage, conv string) []RemoteList {
	lists := rt.ToolLists(a, "list_schedules", withField(orEmpty(raw), convField, conv))
	for i, l := range lists {
		var items []map[string]json.RawMessage
		if json.Unmarshal([]byte(l.Text), &items) != nil {
			continue // none there
		}
		for _, it := range items {
			var to string
			if json.Unmarshal(it[tellField], &to) != nil {
				continue
			}
			delete(it, tellField)
			it["reportsTo"] = mustJSON(m.convName(a, to))
			if m.MayReportFromElsewhere(a.ID, to) != nil {
				it["reportsTo"] = mustJSON(reportsToNobody)
			}
		}
		lists[i].Text = pretty(items)
	}
	return lists
}

// convArg sets convField, once it is checked here, where the conversation
// is, that a schedule may be set to report to it now, if that is asked.
func (m *Manager) convArg(tc *toolConn, raw json.RawMessage, create bool) (json.RawMessage, error) {
	var p struct {
		TellMe bool  `json:"tell_me"`
		On     *bool `json:"on"`
	}
	_ = json.Unmarshal(orEmpty(raw), &p)
	if create && p.TellMe || !create && (p.On == nil || *p.On) {
		if err := m.mayReportHere(tc.session); err != nil {
			return nil, err
		}
	}
	return withField(orEmpty(raw), convField, tc.session), nil
}

// issueProjectArg names, in start_session's arguments with an issue but
// no project, the issue's project: the session starts where that runs.
func (m *Manager) issueProjectArg(a Actor, raw json.RawMessage) json.RawMessage {
	var p struct {
		Project string `json:"project"`
		Issue   string `json:"issue"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.Project) != "" || strings.TrimSpace(p.Issue) == "" {
		return raw
	}
	x, err := m.homeIssue(a, p.Issue)
	if err != nil {
		return raw // (its own error says so)
	}
	return withField(raw, "project", x.ProjectID)
}

// homeToolHere runs a Home tool on this server's projects and sessions.
func (m *Manager) homeToolHere(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	if homeFollowTool(name) {
		return m.callFollowTool(tc, name, orEmpty(raw))
	}
	return m.callTool(tc, name, raw)
}

// toolRef is what a tool's arguments name: a "session", "project" or
// "schedule", and how ("" when nothing: lists, and what is answered here).
func toolRef(name string, raw json.RawMessage) (kind, ref string) {
	var p struct {
		Session  string `json:"session"`
		Project  string `json:"project"`
		Schedule string `json:"schedule"`
	}
	_ = json.Unmarshal(orEmpty(raw), &p)
	switch name {
	case "read_session", "send_message", "read_diff", "stop_session", "watch_session", "unwatch_session", "answer_question":
		return "session", strings.TrimSpace(p.Session)
	case "start_session", "create_schedule", "list_sessions":
		return "project", strings.TrimSpace(p.Project)
	case "delete_schedule", "report_schedule":
		return "schedule", strings.TrimSpace(p.Schedule)
	}
	return "", ""
}

// hasRef says whether a session, project or schedule is this server's.
// One that is but that uid may not use is too: its own error says so.
func (m *Manager) hasRef(a Actor, kind, ref string) bool {
	switch kind {
	case "session":
		_, ok := m.st.Session(ref)
		return ok
	case "project":
		_, err := m.scheduleProject(a, ref)
		return err == nil
	case "schedule":
		_, ok := m.st.Schedule(ref)
		return ok
	}
	return true
}

// archiveAcross archives sessions here and elsewhere: those that aren't
// this server's one at a time where they are.
func (m *Manager) archiveAcross(tc *toolConn, rt RemoteTools, a Actor, raw json.RawMessage) (string, error) {
	var p struct {
		Session  string     `json:"session"`
		Sessions stringList `json:"sessions"`
		Archived *bool      `json:"archived"`
	}
	if err := json.Unmarshal(orEmpty(raw), &p); err != nil {
		return "", err
	}
	archived := p.Archived == nil || *p.Archived
	ids := uniqueIDs(append([]string{p.Session}, p.Sessions...))
	if len(ids) == 0 {
		return m.homeToolHere(tc, "archive_session", raw)
	}
	var here []string
	var parts []string
	for _, id := range ids {
		if m.hasRef(a, "session", id) {
			here = append(here, id)
			continue
		}
		text, found, err := rt.CallTool(a, "archive_session", mustJSON(map[string]any{"session": id, "archived": archived}))
		switch {
		case !found:
			here = append(here, id) // this server says there's no such session
		case err != nil:
			parts = append(parts, id+": "+err.Error())
		default:
			parts = append(parts, text)
		}
	}
	if len(here) > 0 {
		text, err := m.homeToolHere(tc, "archive_session", mustJSON(map[string]any{"sessions": here, "archived": archived}))
		if err != nil {
			if len(parts) == 0 {
				return "", err
			}
			text = err.Error()
		}
		parts = append([]string{text}, parts...)
	}
	return strings.Join(parts, "\n"), nil
}

// mergeLists adds the answers elsewhere to a listing tool's answer here:
// each item names where it is ("server"); a place that didn't answer is
// an item (or, for finished sessions, a note) saying why.
func mergeLists(here string, there []RemoteList) string {
	if len(there) == 0 {
		return here
	}
	// (Not a list: none here, as "The user has no schedules.")
	items, notes, finished, _ := listItems(here)
	for _, l := range there {
		if l.Err != "" {
			if finished {
				notes = append(notes, l.Where+": "+l.Err)
			} else {
				items = append(items, mustJSON(map[string]string{"server": l.Where, "unreachable": l.Err}))
			}
			continue
		}
		its, ns, _, ok := listItems(l.Text)
		if !ok {
			continue
		}
		for _, it := range its {
			items = append(items, withServer(it, l.Where))
		}
		for _, n := range ns {
			notes = append(notes, l.Where+": "+n)
		}
	}
	switch {
	case finished:
		return pretty(map[string]any{"finished": items, "notes": notes})
	case len(items) == 0:
		return here
	}
	return pretty(items)
}

// listItems reads a listing tool's answer: a list, or list_sessions'
// finished sessions and notes.
func listItems(text string) (items []json.RawMessage, notes []string, finished, ok bool) {
	if json.Unmarshal([]byte(text), &items) == nil {
		return items, nil, false, true
	}
	var o struct {
		Finished []json.RawMessage `json:"finished"`
		Notes    []string          `json:"notes"`
	}
	if json.Unmarshal([]byte(text), &o) != nil {
		return nil, nil, false, false
	}
	return o.Finished, o.Notes, true, true
}

// withField sets a field of a tool's JSON arguments.
func withField(raw json.RawMessage, key string, v any) json.RawMessage {
	var o map[string]json.RawMessage
	if json.Unmarshal(raw, &o) != nil || o == nil {
		o = map[string]json.RawMessage{}
	}
	o[key] = mustJSON(v)
	return mustJSON(o)
}

// withServer is a listed object with "server" first.
func withServer(item json.RawMessage, where string) json.RawMessage {
	b := bytes.TrimSpace(item)
	if len(b) < 2 || b[0] != '{' {
		return item
	}
	w, _ := json.Marshal(where)
	rest := bytes.TrimSpace(b[1:])
	sep := ","
	if rest[0] == '}' {
		sep = ""
	}
	return json.RawMessage(`{"server":` + string(w) + sep + string(rest))
}

// errWatchElsewhere: Home follows only this server's sessions.
var errWatchElsewhere = errors.New("that session runs on another server, and Home can't watch sessions there yet: check on it with read_session")

// CallToolHere runs Home tool name for uid as their Home would here, for
// a build that answers another server's Home tools with this one's (see
// RemoteTools). It runs outside any Home conversation: nothing gets
// watched, and the user's Home conversations here are left out. found is
// false when the project, session or schedule args names isn't this
// server's (for archive_session, when none of its sessions is; only
// those that are get archived).
func (m *Manager) CallToolHere(uid, name string, args json.RawMessage) (text string, found bool, err error) {
	if m.UserActive != nil && !m.UserActive(uid) {
		return "", true, errors.New("this user can no longer use Collie")
	}
	args = orEmpty(args)
	tc := &toolConn{scope: toolScope{uid: uid}, elsewhere: true}
	kind, ref := toolRef(name, args)
	var o map[string]json.RawMessage
	_ = json.Unmarshal(args, &o)
	_ = json.Unmarshal(o[convField], &tc.farConv)
	switch {
	case !homeToolNames[name]:
		return "", true, fmt.Errorf("unknown tool %q", name)
	case o["files"] != nil && (name == "start_session" || name == "send_message"):
		// Paths in a Home container elsewhere: that server reads them and
		// names the copies it uploaded here (RemoteToolFiles).
		return "", true, fmt.Errorf("files are read where Home runs, and passed in %s", attachedFilesArg)
	case name == "archive_session":
		var p struct {
			Session  string     `json:"session"`
			Sessions stringList `json:"sessions"`
			Archived *bool      `json:"archived"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", true, err
		}
		var mine []string
		for _, id := range uniqueIDs(append([]string{p.Session}, p.Sessions...)) {
			if m.projectSessionHere(uid, id) {
				mine = append(mine, id)
			}
		}
		if len(mine) == 0 {
			return "", false, nil
		}
		args = mustJSON(map[string]any{"sessions": mine, "archived": p.Archived == nil || *p.Archived})
	case kind == "session" && ref != "":
		if !m.projectSessionHere(uid, ref) {
			return "", false, nil
		}
		if name == "watch_session" || name == "unwatch_session" {
			return "", true, errWatchElsewhere
		}
	case kind == "project" && ref != "":
		if _, err := m.workProject(m.scopeActor(tc.scope), ref); err != nil {
			return "", false, nil
		}
	case kind == "schedule" && ref != "":
		if _, err := m.ownSchedule(uid, ref); err != nil {
			return "", false, nil
		}
	case name == "watch_session" || name == "unwatch_session":
		return "", false, nil
	}
	text, err = m.homeToolHere(tc, name, args)
	if err == nil && name == "start_session" && m.notesFar == nil {
		text = notWatched(text)
	}
	return text, true, err
}

// notWatched adds to start_session's answer that Home doesn't watch the
// session (its fields kept in their order).
func notWatched(text string) string {
	b := bytes.TrimSpace([]byte(text))
	if len(b) < 2 || b[len(b)-1] != '}' {
		return text
	}
	why, _ := json.Marshal(errWatchElsewhere.Error())
	var out bytes.Buffer
	if json.Indent(&out, append(append(b[:len(b)-1:len(b)-1], `,"watched":false,"watchError":`...), append(why, '}')...), "", "  ") != nil {
		return text
	}
	return out.String()
}

// projectSessionHere: sid is one of this server's sessions in a project
// (not a Home conversation) of the default paddock: another server's Home
// is a default paddock's.
func (m *Manager) projectSessionHere(uid, sid string) bool {
	s, ok := m.st.Session(strings.TrimSpace(sid))
	if !ok {
		return false
	}
	p, ok := m.st.Project(s.ProjectID)
	return ok && !p.Home && m.PaddockOf(p) == ""
}

// homeToolNames are the Home tools CallToolHere runs.
var homeToolNames = func() map[string]bool {
	out := map[string]bool{}
	for _, defs := range [][]map[string]any{homeToolDefs, scheduleToolDefs, homeFollowToolDefs, homeAnswerToolDefs} {
		for _, d := range defs {
			out[d["name"].(string)] = true
		}
	}
	return out
}()
