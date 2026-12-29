package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// The Home agent's schedule tools: the user asks Home for recurring work
// ("every Friday at 18:00, sum up the week's merges") or work at a later
// time ("tomorrow at 9:00, check the deploy") and it sets it up.

var scheduleToolDefs = []map[string]any{
	{
		"name": "create_schedule",
		"description": "Schedule an agent session that starts at set times with the same instructions, e.g. every weekday at 9:00 or every Friday at 18:00 (`cron`), " +
			"or a single time, e.g. tomorrow at 9:00 (`at`). Give one of the two. " +
			"Each run is a new session; its agent does not see this conversation, so make the prompt self-contained. " +
			"Runs never overlap: a time is skipped while the previous run is still going. Returns the schedule and its next run times.",
		"inputSchema": obj(map[string]any{
			"project": prop("string", `Project id or name, or "home" to run it here in Home (e.g. a summary across projects)`),
			"prompt":  prop("string", "Instructions for each run's agent"),
			"cron": prop("string", `When, as a cron expression "minute hour day-of-month month day-of-week": "0 9 * * *" every day at 9:00, `+
				`"0 9 * * 1-5" weekdays at 9:00, "0 18 * * 5" Fridays at 18:00, "30 8 1 * *" the 1st of every month at 8:30. At most every 5 minutes`),
			"at": prop("string", `Instead of cron, to run a single time: the date and time as "2026-12-28T12:05", in the time zone below (no offset), at least 5 minutes from now. `+
				"For work that repeats, use cron rather than a run that schedules the next one"),
			"timezone": prop("string", "IANA time zone of that time, e.g. Asia/Tokyo or America/New_York (default: that of the user's browser, else of their other schedules, else the server's)"),
			"agent":    map[string]any{"type": "string", "enum": agent.Names, "description": "Which agent (default claude)"},
			"mode": prop("string", modeHelp+". "+
				"Runs start while the user may be away; a mode that asks first leaves the run waiting for them"),
			"model":    prop("string", `Model (default: the user's default for that agent at each run). An alias or model id the agent accepts; "default" is the agent's own default`),
			"effort":   prop("string", effortHelp),
			"worktree": prop("boolean", "Each run works on its own git branch and checkout (default: on for git projects, as in Schedules; false works in the project's folder)"),
			"title":    prop("string", "Short name for the schedule and its sessions (default: from the prompt)"),
			"tell_me": prop("boolean", "Collie tells this conversation how each run goes, successes too (default: false). "+
				"Turn it on when the user wants the results checked or reported back; each run then costs you a turn. Only in a turn the user started"),
		}, "project", "prompt"),
	},
	{
		"name": "report_schedule",
		"description": "Have one of the user's schedules report to this conversation, or no longer: Collie then tells you how each of its runs goes (also one going on now), or that it couldn't start or was skipped. " +
			"Turn it on when the user wants the results checked or reported back, and only in a turn the user started. A schedule reports to one conversation at most: this one takes the place of another. " +
			"The schedule itself stays as it is; the user changes it in Collie.",
		"inputSchema": obj(map[string]any{
			"schedule": prop("string", "Schedule id (see list_schedules)"),
			"on":       prop("boolean", "false: stop reporting to this conversation (default: true)"),
		}, "schedule"),
	},
	{
		"name": "list_schedules",
		"description": "List the user's schedules: id, project, when (cron, or `at` for those that run a single time, and time zone), next run, whether paused, and the latest runs with their status and session id (read one with read_session). " +
			"`done`: it ran, and won't again. `didNotRun`: its time passed without a run, and why; the user can run it now or choose a new time in Collie. " +
			"`reportsTo`: the Home conversation Collie tells how its runs go (see report_schedule).",
		"inputSchema": obj(map[string]any{}),
	},
	{
		"name":        "delete_schedule",
		"description": "Delete one of the user's schedules. The sessions it already started are kept.",
		"inputSchema": obj(map[string]any{"schedule": prop("string", "Schedule id (see list_schedules)")}, "schedule"),
	},
}

// callScheduleTool runs a schedule tool; handled is false for other tools.
func (m *Manager) callScheduleTool(tc *toolConn, name string, raw json.RawMessage) (text string, handled bool, err error) {
	a := m.scopeActor(tc.scope)
	switch name {
	case "create_schedule":
		var p struct {
			Project  string `json:"project"`
			Prompt   string `json:"prompt"`
			Cron     string `json:"cron"`
			At       string `json:"at"`
			TZ       string `json:"timezone"`
			Agent    string `json:"agent"`
			Mode     string `json:"mode"`
			Model    string `json:"model"`
			Effort   string `json:"effort"`
			Worktree *bool  `json:"worktree"`
			Title    string `json:"title"`
			TellMe   bool   `json:"tell_me"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", true, err
		}
		tell := ""
		if p.TellMe {
			if tell, err = m.askingConv(tc); err != nil {
				return "", true, err
			}
		}
		text, err = m.toolCreateSchedule(a, p.Project, p.Prompt, p.Cron, p.At, p.TZ, p.Agent, p.Mode, p.Model, p.Effort, p.Title, p.Worktree, tell)
		return text, true, err
	case "report_schedule":
		var p struct {
			Schedule string `json:"schedule"`
			On       *bool  `json:"on"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", true, err
		}
		text, err = m.toolReportSchedule(tc, p.Schedule, p.On == nil || *p.On)
		return text, true, err
	case "list_schedules":
		text, err = m.toolListSchedules(a, tc.conv())
		return text, true, err
	case "delete_schedule":
		var p struct {
			Schedule string `json:"schedule"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", true, err
		}
		sc, err := m.homeSchedule(a, p.Schedule)
		if err == nil {
			err = m.DeleteSchedule(a, sc.ID)
		}
		if errors.Is(err, ErrNotFound) {
			return "", true, fmt.Errorf("no schedule %q (see list_schedules)", p.Schedule)
		}
		if err != nil {
			return "", true, err
		}
		return fmt.Sprintf("Deleted the schedule %q; the sessions it started are kept.", scheduleName(sc)), true, nil
	}
	return "", false, nil
}

// scheduleProject: like workProject, and "home" is the user's Home in the
// paddock of the Home agent asking.
func (m *Manager) scheduleProject(a Actor, ref string) (model.Project, error) {
	p, err := m.workProject(a, ref)
	if err != nil && strings.EqualFold(strings.TrimSpace(ref), "home") {
		if h, ok := m.homeOf(a.ID, a.Paddock); ok {
			return h, nil
		}
	}
	return p, err
}

// homeSchedules are the user's schedules a Home agent sees: those of the
// projects of its paddock, and of its Home there, but those a Home made
// in another paddock (in a project that moved since): their instructions
// were written there.
func (m *Manager) homeSchedules(a Actor) []model.Schedule {
	var out []model.Schedule
	for _, sc := range m.Schedules(a.ID) {
		if m.homeSeesSchedule(a, sc) {
			out = append(out, sc)
		}
	}
	return out
}

func (m *Manager) homeSeesSchedule(a Actor, sc model.Schedule) bool {
	p, ok := m.st.Project(sc.ProjectID)
	return ok && m.reaches(a, p) && (!p.Home || p.OwnerUser == a.ID) && (!sc.FromHome || sc.Paddock == a.Paddock)
}

// homeSchedule is one of homeSchedules, by id.
func (m *Manager) homeSchedule(a Actor, id string) (model.Schedule, error) {
	sc, err := m.ownSchedule(a.ID, id)
	if err != nil {
		return sc, err
	}
	if !m.homeSeesSchedule(a, sc) {
		return model.Schedule{}, ErrNotFound
	}
	return sc, nil
}

// conv is the Home conversation asking ("" if not known).
func (tc *toolConn) conv() string {
	if tc.elsewhere {
		return tc.farConv
	}
	return tc.session
}

// askingConv is the conversation asking, if a schedule may be set to report
// to it now (another server's Home asks there: homeToolWhere).
func (m *Manager) askingConv(tc *toolConn) (string, error) {
	conv := tc.conv()
	switch {
	case tc.elsewhere && m.reportsFar == nil:
		return "", errReportFar
	case conv == "":
		return "", errReportNowhere
	case tc.elsewhere:
		return conv, nil
	}
	return conv, m.mayReportHere(conv)
}

// toolReportSchedule has a schedule report to the conversation asking, or
// no longer. It changes nothing else of the schedule: what it runs is the
// user's.
func (m *Manager) toolReportSchedule(tc *toolConn, id string, on bool) (string, error) {
	a := m.scopeActor(tc.scope)
	sc, err := m.homeSchedule(a, id)
	if err != nil {
		return "", fmt.Errorf("no schedule %q (see list_schedules)", id)
	}
	name, conv := scheduleName(sc), tc.conv()
	if !on {
		switch sc.Tell {
		case "":
			return fmt.Sprintf("The schedule %q reports to no conversation.", name), nil
		case conv:
			none := ""
			if _, err := m.PatchSchedule(a, sc.ID, ScheduleReq{Tell: &none}); err != nil {
				return "", err
			}
			return fmt.Sprintf("The schedule %q no longer reports to this conversation. Its runs go on; the user's devices tell them how they went.", name), nil
		}
		return "", fmt.Errorf("the schedule %q reports to %s, not to this one: the user can change that there, or in Collie under Schedules", name, m.convName(a, sc.Tell))
	}
	if conv, err = m.askingConv(tc); err != nil {
		return "", err
	}
	if sc.Tell == conv {
		return fmt.Sprintf("The schedule %q reports to this conversation already.", name), nil
	}
	if _, err := m.PatchSchedule(a, sc.ID, ScheduleReq{Tell: &conv}); err != nil {
		return "", err
	}
	text := fmt.Sprintf("The schedule %q now reports to this conversation: Collie tells you how each run goes.", name)
	if sc.Tell != "" {
		text += fmt.Sprintf(" It reported to %s until now, and no longer does: tell the user.", m.convName(a, sc.Tell))
	}
	return text, nil
}

// convName names another Home conversation of the user's.
func (m *Manager) convName(a Actor, id string) string {
	if s, ok := m.st.Session(id); ok && m.reachesSession(a, s) {
		return fmt.Sprintf("the conversation %q (%s)", s.Title, id)
	}
	return "another conversation"
}

func (m *Manager) toolCreateSchedule(a Actor, project, prompt, cronExpr, at, tz, agentName, mode, mdl, effort, title string, worktree *bool, tell string) (string, error) {
	p, err := m.scheduleProject(a, project)
	if err != nil {
		return "", err
	}
	if unattendedMode(mode) {
		return "", errors.New("the Home agent cannot schedule sessions without permission checks; the user can make such a schedule in Collie (Schedules)")
	}
	if !p.Isolated() && !a.Admin {
		return "", errHomeHostRun
	}
	given := func(v string) *string { // omitted: the default
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return &v
	}
	if strings.TrimSpace(cronExpr) == "" && strings.TrimSpace(at) == "" {
		return "", errors.New("say when it runs: `cron` for set times, or `at` for a single time")
	}
	wt := worktreeOr(worktree, p)
	req := ScheduleReq{ProjectID: &p.ID, Prompt: &prompt, Cron: given(cronExpr), Once: given(at), Worktree: &wt,
		TZ: given(tz), Agent: given(agentName), Mode: given(mode), Model: given(mdl), Effort: given(effort), Title: given(title), Tell: given(tell), fromHome: true}
	sc, err := m.CreateSchedule(a, req)
	if err != nil {
		return "", err
	}
	out := m.scheduleSummary(a, sc, 3, tell)
	out["note"] = "Tell the user when it first runs. They can pause, change or run it now in Collie (Schedules)."
	if sc.Once != "" {
		out["note"] = "Tell the user when it runs. They can pause, change or run it now in Collie (Schedules)."
	}
	return pretty(out), nil
}

func (m *Manager) toolListSchedules(a Actor, conv string) (string, error) {
	list := []map[string]any{}
	for _, sc := range m.homeSchedules(a) {
		list = append(list, m.scheduleSummary(a, sc, 1, conv))
	}
	if len(list) == 0 {
		return "The user has no schedules.", nil
	}
	return pretty(list), nil
}

func scheduleName(sc model.Schedule) string {
	if sc.Title != "" {
		return sc.Title
	}
	return deriveTitle(sc.Prompt)
}

// What `reportsTo` says besides another conversation's name.
const (
	reportsToThis   = "this conversation"
	reportsToNobody = "nobody: the Home conversation it reported to is archived or gone, or is in another paddock"
)

// scheduleSummary describes a schedule for the Home agent a, in the
// conversation conv, with times in the schedule's time zone.
func (m *Manager) scheduleSummary(a Actor, sc model.Schedule, next int, conv string) map[string]any {
	loc, err := time.LoadLocation(sc.TZ)
	if err != nil {
		loc = time.UTC
	}
	when := func(ms int64) string { return time.UnixMilli(ms).In(loc).Format("Mon 2006-01-02 15:04 MST") }
	project := sc.ProjectID
	if p, ok := m.st.Project(sc.ProjectID); ok {
		project = p.Name
	}
	out := map[string]any{
		"id": sc.ID, "title": scheduleName(sc), "project": project, "agent": sc.Agent, "mode": sc.Mode,
		"timezone": sc.TZ,
	}
	if sc.Once != "" {
		out["at"] = sc.Once
	} else {
		out["cron"] = sc.Cron
	}
	// What its runs start with now (an empty setting follows the user's defaults).
	mdl, effort := m.ResolveModelEffort(sc.Owner, sc.Agent, sc.Model, sc.Effort)
	out["model"], out["effort"] = orDefault(mdl), orDefault(effort)
	if sc.Model == "" && sc.Effort == "" {
		out["modelAndEffort"] = "the user's defaults"
	}
	if sc.Worktree {
		out["worktree"] = true
	}
	if sc.Tell != "" {
		out["reportsTo"] = reportsToThis
		if sc.Tell != conv {
			out["reportsTo"] = m.convName(a, sc.Tell)
		}
		if err := m.checkTell(sc, sc.Tell); err != nil {
			out["reportsTo"] = reportsToNobody
		}
		if sc.Tell != conv && m.reportsFar != nil && m.farConv(sc, sc.Tell) {
			out[tellField] = sc.Tell // (named there: schedulesFar)
		}
	}
	if sc.Paused {
		out["paused"] = true
	} else if sc.Once != "" {
		switch {
		case sc.NextAt != 0:
			out["nextRuns"] = []string{when(sc.NextAt)}
			if sc.Waits {
				out["waits"] = "its time has come; it starts when the run before it ends"
			}
		case sc.NotRun != "":
			out["didNotRun"] = sc.NotRun
		case sc.Done():
			out["done"] = true
		}
	} else if times, err := ScheduleTimes(sc.Cron, sc.TZ, m.now(), next); err == nil {
		var s []string
		for _, t := range times {
			s = append(s, when(t.UnixMilli()))
		}
		out["nextRuns"] = s
	}
	var runs []map[string]any
	for _, r := range sc.Runs[:min(len(sc.Runs), 3)] {
		if s, ok := m.st.Session(r.SessionID); ok && !m.reachesSession(a, s) {
			continue // (not one a Home of another paddock may read)
		}
		x := map[string]any{"at": when(r.At), "status": r.Status, "trigger": r.Trigger}
		if r.SessionID != "" {
			x["session"] = r.SessionID
		}
		if r.Error != "" {
			x["note"] = r.Error
		}
		if r.Count > 1 {
			x["times"] = r.Count
		}
		runs = append(runs, x)
	}
	if len(runs) > 0 {
		out["latestRuns"] = runs
	}
	return out
}
