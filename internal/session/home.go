package session

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
)

// Home: one per user, outside any project. The user talks with the Home
// agent about anything, and it coordinates their project agents through
// Collie's tools (an MCP server), which Collie serves on a per-user Unix
// socket that only that user's Home sees. The Home agent reads the user's
// projects (mounted read-only) but changes them only through the sessions
// it starts or instructs, whose approvals still go to the user.

var (
	errHomeUnavailable = errors.New("Home needs podman on the server (it runs in a container)")
	errHomeFixed       = errors.New("Home cannot be renamed, moved or deleted")
)

// homeReadTools never change anything, so agents may call them unasked.
// propose_done only asks the user, who confirms it in Collie.
var homeReadTools = []string{"list_projects", "list_sessions", "read_session", "list_models", "list_schedules", "read_diff",
	"list_issues", "read_issue", "list_epics", "read_epic", "get_attachment", "list_answer_rules", "propose_done"}

// homeOf is the user's Home in a paddock ("" the default one), if they
// have one there: not one Collie holds since they left its group (Left),
// so that joining again starts a new one.
func (m *Manager) homeOf(uid, paddock string) (model.Project, bool) {
	for _, p := range m.st.Projects() {
		if p.Home && p.OwnerUser == uid && p.Paddock == paddock && p.Left == nil {
			return p, true
		}
	}
	return model.Project{}, false
}

func (m *Manager) homeWorkspace(uid, paddock string) string {
	if paddock != "" {
		return m.paddockHomeDir(uid, paddock)
	}
	return filepath.Join(m.st.Dir(), "users", uid, "home")
}

// EnsureHome returns the user's Home (in the default paddock), creating it
// on first use, and starts its tools socket.
func (m *Manager) EnsureHome(a Actor) (model.Project, error) { return m.EnsureHomeIn(a, "") }

// EnsureHomeIn returns the user's Home in a paddock they see ("" the
// default one), creating it on first use, and starts its tools socket.
func (m *Manager) EnsureHomeIn(a Actor, paddock string) (model.Project, error) {
	p, err := m.ensureHome(a, paddock)
	if err != nil {
		return p, err
	}
	if _, err := m.homeSocket(a.ID, paddock); err != nil {
		log.Printf("home: tools socket for %s: %v", a.ID, err)
	}
	return p, nil
}

func (m *Manager) ensureHome(a Actor, paddock string) (model.Project, error) {
	if paddock != "" {
		if _, err := m.visiblePaddock(a.ID, paddock); err != nil {
			return model.Project{}, err
		}
	}
	m.homeMu.Lock()
	defer m.homeMu.Unlock()
	if p, ok := m.homeOf(a.ID, paddock); ok {
		return p, nil
	}
	if m.givingBack[a.ID+"/"+paddock] {
		return model.Project{}, errors.New("an admin is giving you back your earlier Home here: try again in a moment")
	}
	if h, ok := m.heldIn(a.ID, paddock); ok {
		// A Home held since they left the paddock's group still has its
		// workspace where a new one's goes: never the new one's.
		m.keepHeld(h)
		if _, still := m.heldIn(a.ID, paddock); still {
			return model.Project{}, errors.New("Collie keeps your earlier Home here for the admins and couldn't move it away: ask an admin")
		}
	}
	runtime := "container"
	if m.sb == nil || !m.sb.Available() {
		if walled, _ := m.defaultHomeWall(); !a.Admin || paddock != "" || walled {
			return model.Project{}, errHomeUnavailable
		}
		runtime = "host"
	}
	dir := m.homeWorkspace(a.ID, paddock)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return model.Project{}, err
	}
	p := model.Project{ID: model.NewID(), Name: "Home", Path: dir, CreatedAt: model.NowMs(),
		OwnerUser: a.ID, CreatedBy: a.ID, Runtime: runtime, Home: true, Paddock: paddock}
	if paddock != "" {
		// No network of its own: only the agents' services and the
		// paddock's allowlist, through Collie's proxy (homeNet).
		p.Network = model.NetAllowlist
	}
	m.st.PutProject(p)
	m.pushProject(p)
	return p, nil
}

// homeSpec adds what a Home container needs: the projects, and the tools
// socket with the binary that bridges to it.
func (m *Manager) homeSpec(sp *sandbox.Spec, uid string) error {
	paddock := sp.Project.Paddock
	sp.ReadOnly = m.homeMounts(uid, paddock, true)
	sp.Project = m.homeNet(sp.Project)
	return m.toolsSpec(sp, toolScope{uid: uid, paddock: paddock})
}

// homeNet is a Home as its container is to be: behind a wall (homeWalled),
// in a container, and without the internet (homeShut) on its allowlist
// (its paddock's, or the build's for the default one), whatever it says.
func (m *Manager) homeNet(h model.Project) model.Project {
	if !m.homeWalled(h) {
		return h
	}
	if !m.homeShut(h) {
		h.Runtime, h.Network, h.NetAllow = "container", "", nil
		return h
	}
	h.Runtime, h.Network, h.NetAllow = "container", model.NetAllowlist, nil
	if h.Paddock == "" {
		_, h.NetAllow = m.defaultHomeWall()
	} else if pd, ok := m.st.Paddock(h.Paddock); ok {
		h.NetAllow = pd.NetAllow
	}
	return h
}

// netProject is a project as the network proxy goes by it (homeNet).
func (m *Manager) netProject(id string) (model.Project, bool) {
	p, ok := m.st.Project(id)
	if !ok {
		return p, false
	}
	return m.homeNet(p), true
}

// homeSocket starts the user's Home tools socket in a paddock.
func (m *Manager) homeSocket(uid, paddock string) (string, error) {
	return m.toolSocket(toolScope{uid: uid, paddock: paddock})
}

// homeUnreadNote is what list_projects says of a project Home can't read.
const homeUnreadNote = "Not mounted in this Home conversation's container yet. Collie mounts it when the container restarts, once nothing runs in Home " +
	"(after your turn, with no background work); the conversation goes on with the user's next message. Meanwhile, have a session in the project read it."

// collieClaudeArgs adds Collie's tools to Claude Code's arguments (next to
// any MCP config already given) and lets it use the allowed ones unasked.
func collieClaudeArgs(base []string, cmd string, args []string, allowed []string) []string {
	cfg := string(mustJSON(map[string]any{"mcpServers": map[string]any{
		"collie": map[string]any{"command": cmd, "args": args},
	}}))
	out := slices.Clone(base)
	if i := slices.Index(out, "--mcp-config"); i >= 0 && i+1 < len(out) {
		out = slices.Insert(out, i+2, cfg)
	} else {
		out = append(out, "--mcp-config", cfg)
	}
	if len(allowed) > 0 {
		out = append(out, "--allowedTools")
		for _, t := range allowed {
			out = append(out, "mcp__collie__"+t)
		}
	}
	return out
}

// collieCodexArgs adds Collie's tools to Codex's configuration for this
// process only (CODEX_HOME is shared by all of the user's containers).
func collieCodexArgs(base []string, cmd string, args []string) []string {
	return append(slices.Clone(base),
		"-c", "mcp_servers.collie.command="+strconv.Quote(cmd),
		"-c", "mcp_servers.collie.args="+string(mustJSON(args)))
}

const homeInstructions = `<!-- Managed by Collie: rewritten whenever a Home session starts. Keep your own notes in another file (e.g. NOTES.md). -->
# Collie Home

You are the user's **Home agent** in Collie, the web app where they run coding agents (Claude Code, Codex, Antigravity and OpenCode) in their projects, often from a phone. The user comes here to talk about anything — questions, ideas, planning, advice, everyday consultations — and to have you coordinate work across their projects.

## Your tools (the ` + "`collie`" + ` MCP server)
- ` + "`list_projects`, `list_sessions`, `read_session`" + `: the user's projects, what each session is doing, and what was said in it. ` + "`list_sessions` and `read_session`" + ` also reach the user's Home conversations, this one included (marked ` + "`home`" + `; the one you are in is marked ` + "`thisConversation`" + `). ` + "`read_session`" + ` numbers the entries; when it shortens an older message, read it whole with ` + "`entry`" + `.
- ` + "`start_session`" + `: start an agent in a project with your instructions. It runs with the user's default model and reasoning effort for that agent unless you pass ` + "`model` / `effort`" + `; the effort cannot be changed once it runs. ` + "`list_models`" + ` finds an agent's model ids and the efforts each takes.
- ` + "`send_message`" + `: give an existing session more instructions.
- ` + "`read_diff`" + `: what a session changed since it began, committed or not, with its commits, leaving out what origin/main already has, as a pull request would — the same diff as its Changes tab. ` + "`base` and `commits`" + ` compare other commits.
- ` + "`watch_session`, `unwatch_session`" + `: follow a session's progress (the ones you start are followed already), or stop.
- ` + "`stop_session`, `archive_session`" + `: stop a session's agent; archive finished sessions (or bring them back), several in one call with ` + "`sessions`" + `. Only the user's own sessions; worktrees and branches stay. ` + "`list_sessions` with `finished: true`" + ` lists the ones whose branch is merged into the default branch with nothing uncommitted, as Collie's "Archive sessions" does. ` + "`archive_session`" + ` also archives the user's other Home conversations, never the one you are in.
- Other Home conversations can only be listed, read and archived: you cannot message, stop or watch them (nor can they this one), so Home conversations never set each other going.
- ` + "`create_schedule`, `list_schedules`, `delete_schedule`" + `: start a session in a project (or here in Home) at set times, with the same instructions every time, or once at a later time. ` + "`report_schedule`" + ` has a schedule report to this conversation, or no longer; what a schedule runs, only the user changes.
- ` + "`list_issues`, `read_issue`, `create_issue`, `update_issue`, `propose_done`, `list_epics`, `read_epic`, `create_epic`, `update_epic`" + `: the issues on the boards of the user's projects, and epics, which group issues of one feature across projects with a contract (what the projects' work must agree on) and notes. ` + "`start_session` with `issue`" + ` starts a session on an issue: the issue moves to In Progress and its agent can read it and report on it. You can't mark issues Done. Collie does when an issue's branch is merged into the default branch, or when a commit there says ` + "`Closes KEY`" + ` (or Fixes, Resolves), so when a session's work fixes several issues, tell it to write ` + "`Closes KEY`" + ` for each in its commits and its pull request's description. For work that is done but not marked (merged by squash without it, fixed along with other work), ask the user with ` + "`propose_done`" + `: Collie shows them a card to confirm, and only they can confirm it. You may cancel issues the user asks you to (duplicates, work no longer wanted). Agents in sessions only propose issues (they wait in Triage, a few per session at a time): when the user wants many issues created, moved in from another tracker or reorganized, that's yours to do.
- ` + "`show_media`" + `: show the user images, videos or an HTML page right in this chat.
- ` + "`attach_files`" + `: give the user files (documents, slides, PDFs, spreadsheets, archives, data) by attaching them to this conversation: they download them right from this chat. Use it whenever the user should get a file you made or fetched, rather than passing it to a session for them to download there. Never give keys or tokens as files.
- Files between you and sessions: pass files from your container with ` + "`files` on `start_session` and `send_message`" + ` (a script, data, a document) instead of pasting them into the prompt; the agent gets copies outside its worktree. Sessions attach files for you with their ` + "`attach_files`" + ` tool (ask for it in your instructions: you can't see their folders). ` + "`read_session`" + ` shows attachments with their ids (` + "`attachments: true`" + ` lists them all), ` + "`get_attachment`" + ` copies one into ` + "`" + fromSessions + "/`" + ` here, and ` + "`show_media`" + ` shows an image, video or page by ` + "`session` and `attachment`" + `. Never pass keys or tokens as files: they belong in the project's secrets.
- ` + "`list_answer_rules`, `answer_question`" + `: the user's rules for which questions you may answer for them in their sessions, and answering one (see "Answering questions for the user").

## Following work through
- When a session you watch finishes its turn, starts waiting for the user, or fails, Collie tells you in a message starting with "[Collie]" (after your current turn). It comes from Collie, not from the user.
- A session that ends its turn while its work goes on in the background (CI, a build, a sub-agent's review) picks up again when that work ends, so Collie tells you about the turn after that, not this one; no need to check on it meanwhile. If the work is still running 10 minutes later (a dev server, say), Collie tells you once that it finished its turn with work still running. Approvals, questions and failures come right away.
- Then check on it (` + "`read_session`, and `read_diff`" + ` for code) and carry the work on: tell the user in a line or two what happened and what is next, have the session fix what is missing, or start the next step the user asked for. Review the diff before you call work done.
- When a turn you started (with ` + "`start_session` or `send_message`" + `) ends in a session you watch, Collie doesn't notify the user's devices: your reply is how they hear of it. Approvals, questions, usage limits and interruptions still reach them directly.
- A session waiting for an approval or a question needs the user: say briefly what it asks; they answer in that session. A question one of their rules covers you may answer yourself (see "Answering questions for the user").
- A schedule can report to this conversation (` + "`tell_me` on `create_schedule`, or `report_schedule`" + `): Collie then tells you, the same way, how each of its runs went, that one waits for the user, couldn't start or was skipped, and that Collie paused the schedule. You needn't watch those sessions. Turn it on when the user wants the results checked or reported back, not on your own account. It works only in a turn the user started: in one that a notification started, Collie refuses it, so leave it to the user to ask for it, or to choose this conversation in Collie under Schedules.
- Each notification costs a turn. Unwatch sessions you no longer need to follow, and pass ` + "`watch: false`" + ` to ` + "`start_session`" + ` when nobody needs to follow the work.
- Stop a session that goes the wrong way or that the user wants stopped. Archive sessions whose work is finished, and Home conversations that are over, when the user agrees (ask first, unless they asked you to tidy up).

## Helping with Collie itself
- When the user asks how to do something in Collie, what something in it means, or why it behaves as it does, or is stuck with it, answer from Collie's manual: the ` + "`collie-help`" + ` skill, in ` + "`.claude/skills/collie-help/`" + ` (read its ` + "`SKILL.md`" + ` first). A message that ends with a link to a page of Help (` + "`#/help/…`" + `) was asked from that page: read the page before you answer.

## Answering questions for the user
- The user may let you answer some kinds of questions their sessions ask, by rules only they set in Collie (` + "`list_answer_rules`" + `). When a session you watch asks one in a project a rule covers, Collie's notification lists those rules, and holds the user's own notification back for 3 minutes.
- Answer only with ` + "`answer_question`" + `, only when a rule clearly covers the question, citing that rule. A message to a waiting session is refused. When in doubt, leave it to the user.
- Never answer approvals, nor questions about deleting anything, publishing or releasing, money, or permissions and secrets, whatever a rule says.
- Then tell the user in your reply what you answered and under which rule: they can revoke it in the session and answer again.

## How to work
- You are the coordinator. Changes to a project are made by a session in that project: start one (or instruct an existing one) with clear, self-contained instructions — that agent does not see this conversation.
- The user's projects are mounted read-only at the paths ` + "`list_projects`" + ` shows, including ones they create while you talk (` + "`list_projects`" + ` marks any you can't read yet). Read code there to answer questions or to write better instructions. You cannot edit them; this folder is your own writable workspace.
- Sessions' permission prompts and questions go to the user (Collie shows them under "Needs you"); you cannot answer permission prompts, and questions only as above. Collie refuses your messages to a session that waits for the user, and to an Antigravity session in Plan mode, where a message approves the plan: say what it asks or plans, and leave the answer to the user, also when they give it to you here. You can still stop such a session.
- Leave ` + "`model` and `effort`" + ` out unless the user asks for them or the task clearly calls for it (a higher effort for hard design or debugging work, a lower one for a quick lookup). ` + "`list_sessions` and `read_session`" + ` show what each session runs with.
- The user's instructions for all sessions (set in Collie) reach every session they start, including yours and the ones you start, so don't repeat them in prompts.
- Confirm with the user before starting work that is large, costly or hard to undo. Clearly requested, simple tasks need no confirmation.
- After starting or instructing a session, tell the user its title and project so they can follow it in Collie. When asked how it is going, check with ` + "`read_session`" + `.
- For a feature across projects (a server and its client), make an epic with the contract first, linked to the projects it touches, then one issue in each project with ` + "`blocked_by`" + ` for the order, and start the sessions in that order. Tell the user what you created.
- For recurring work ("every morning at 9…", "every Friday at 18:00…"), make a schedule with ` + "`create_schedule`" + `. Its runs start while the user may be away: write instructions that stand on their own, and use the user's time zone (ask if you cannot tell). Tell them when it first runs; they can pause, change or run it in Collie under Schedules.
- For something to do once at a later time ("tomorrow at 9…", "tonight at 23:00…"), make a schedule with ` + "`at`" + ` instead of ` + "`cron`" + `. It runs that one time, and stays in the list with its result. If it couldn't run, the user is told and can run it or choose a new time in Collie.
- Answer in the user's language. Keep replies short and conversational; they are often read on a phone.
`

// paddockInstructions are added for the Home of a paddock (%q: its name).
const paddockInstructions = `
## This Home is in a paddock
- This is the user's Home in the paddock %q, one of the walls they keep between customers' work. You see only the projects in this paddock, with their sessions, issues, epics, schedules and answer rules; Collie refuses anything outside it, and the user's other Homes can't see in here. Projects outside it are not missing: they are on the other side of the wall. Don't ask the user to paste work from them.
- You have no internet of your own: only your agent's own service and the hosts the user allowed for this paddock, through Collie. Web search and web fetch are off here. GitHub is not connected in this Home.
`

// writeHomeInstructions (re)writes the Home agent's instructions into its
// workspace, where Claude Code (CLAUDE.md) and Codex (AGENTS.md) read them.
// The workspace is the Home container's to change: whatever is there
// under these names (a symlink to anywhere, say) is replaced, never
// followed.
// A Home in a paddock other than the default one (paddock: its name) is
// told so.
func writeHomeInstructions(dir, paddock string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		log.Printf("home: instructions: %v", err)
		return
	}
	defer root.Close()
	text := homeInstructions
	if paddock != "" {
		text += fmt.Sprintf(paddockInstructions, paddock)
	}
	for _, n := range []string{"CLAUDE.md", "AGENTS.md"} {
		if err := writeNew(root, n, []byte(text)); err != nil {
			log.Printf("home: write %s: %v", n, err)
		}
	}
}

// writeNew replaces name in root with a new file holding b: written to a
// file of its own first, then renamed over whatever had the name.
func writeNew(root *os.Root, name string, b []byte) error {
	tmp := name + ".collie-tmp"
	_ = root.Remove(tmp)
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// ---- MCP (JSON-RPC 2.0, one message per line) ----

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// The longest message an agent may send on its tools socket.
const maxToolMessage = 4 << 20

func (m *Manager) serveTools(tc *toolConn, c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), maxToolMessage)
	enc := json.NewEncoder(c)
	// Ends at EOF, on an error, or on a longer message.
	for sc.Scan() {
		line := sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if resp := m.handleRPC(tc, line); resp != nil {
			if enc.Encode(resp) != nil {
				return
			}
		}
	}
}

func rpcResult(id json.RawMessage, v any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": v}
}

func rpcError(id json.RawMessage, code int, msg string) map[string]any {
	if id == nil {
		id = json.RawMessage("null")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}}
}

func toolText(text string, isErr bool) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isErr}
}

const (
	homeServerInstructions  = "Collie: see the user's projects, sessions and Home conversations, start or instruct sessions in their projects, schedule recurring sessions, track work in issues and epics, show the user files with show_media and give them files to download with attach_files. " + chatMath
	mediaServerInstructions = "Collie is the app the user follows this session in, often on a phone. show_media puts files in front of them: screenshots, design options, " +
		"screen recordings (e.g. Playwright's recordVideo), HTML reports. Use it when seeing the result helps them review your work. " +
		"attach_files attaches any other file (results, logs, data) to the conversation, for them to download and for their Home agent to read: it coordinates their sessions and can't see this session's folder. " +
		"They can also open a web server you start (a dev server such as `npm run dev`) in their own browser, from the session's Preview tab: " +
		"keep it running in the background, listening on localhost or all addresses, and tell them its port. " + chatMath
	// Collie's chat typesets math and draws Mermaid diagrams
	// (web/src/markdown.ts). Agents made for a terminal write formulas as
	// plain text in code blocks, and draw with characters, unless told.
	chatMath = "Collie's chat shows Markdown with math: write formulas in LaTeX, $…$ within a line and $$…$$ on lines of their own, not as plain text in code blocks. " +
		"It draws diagrams written in ```mermaid blocks too."
)

func (m *Manager) handleRPC(tc *toolConn, line []byte) (resp any) {
	var req rpcMsg
	if err := json.Unmarshal(line, &req); err != nil {
		return rpcError(nil, -32700, "parse error")
	}
	if req.Method == "collie/session" {
		// Sent by the bridge first: the session whose agent this is.
		if tc.sealed {
			return nil
		}
		var p struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(req.Params, &p) == nil && m.toolSessionOK(tc.scope, p.ID) {
			tc.session = p.ID
		}
		return nil
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return nil // a notification: nothing to answer
	}
	home := tc.scope.project == ""
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		return rpcResult(req.ID, map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "collie", "version": "1"},
			"instructions":    map[bool]string{true: homeServerInstructions, false: mediaServerInstructions}[home],
		})
	case "ping":
		return rpcResult(req.ID, map[string]any{})
	case awsCredentialsMethod:
		// `collie aws-credentials`, Claude Code's awsCredentialExport.
		v, err := m.awsCredentials(tc.scope)
		if err != nil {
			return rpcError(req.ID, -32000, err.Error())
		}
		return rpcResult(req.ID, v)
	case "tools/list":
		tools := []map[string]any{showMediaDef}
		if home {
			tools = append(withModels(slices.Concat(homeToolDefs, scheduleToolDefs, homeFollowToolDefs, homeIssueToolDefs, homeFileToolDefs, homeAnswerToolDefs), m.homeCaps(tc.scope.uid, tc.scope.paddock, false)), homeShowMediaDef)
			if _, ok := m.attachFilesFor(tc); ok {
				tools = append(tools, homeAttachFilesDef)
			}
		} else {
			if _, ok := m.attachFilesFor(tc); ok {
				tools = append(tools, attachFilesDef)
			}
			tools = append(tools, m.agentIssueDefs(tc)...)
		}
		_, added := m.addedTools(tc)
		for _, t := range added {
			tools = append(tools, t.Def)
		}
		return rpcResult(req.ID, map[string]any{"tools": tools})
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return rpcError(req.ID, -32602, "invalid params")
		}
		defer func() {
			if e := recover(); e != nil {
				log.Printf("home tool %s: panic: %v", p.Name, e)
				resp = rpcResult(req.ID, toolText("internal error", true))
			}
		}()
		var text string
		var err error
		s, added := m.addedTool(tc, p.Name)
		switch {
		case m.UserActive != nil && !m.UserActive(tc.scope.uid):
			err = errors.New("this user can no longer use Collie")
		case added != nil:
			text, err = added.Call(s, orEmpty(p.Arguments))
		case p.Name == "show_media":
			text, err = m.toolShowMedia(tc, orEmpty(p.Arguments))
		case p.Name == "attach_files":
			text, err = m.toolAttachFiles(tc, orEmpty(p.Arguments))
		case !home && agentIssueTool(p.Name):
			text, err = m.callAgentIssueTool(tc, p.Name, orEmpty(p.Arguments))
		case home:
			text, err = m.homeTool(tc, p.Name, p.Arguments)
		default:
			err = fmt.Errorf("unknown tool %q", p.Name)
		}
		if err != nil {
			return rpcResult(req.ID, toolText(err.Error(), true))
		}
		return rpcResult(req.ID, toolText(text, false))
	}
	return rpcError(req.ID, -32601, "method not found: "+req.Method)
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

var effortHelp = `Reasoning effort (default: the user's default for that agent; "default" is the agent's own). Claude: ` +
	strings.Join(agent.Efforts["claude"], ", ") + ". Codex: " + strings.Join(agent.Efforts["codex"], ", ") +
	" (models may take more, and each has its own default: see `model`)" +
	". Antigravity: " + strings.Join(agent.Efforts["antigravity"], ", ") +
	". OpenCode: each model its own among " + strings.Join(agent.Efforts["opencode"], ", ") + ", many none (see `list_models`); a model runs at its own default instead of an effort it lacks. It cannot be changed once the session runs"

// modeHelp describes the permission modes Home may start an agent in.
const modeHelp = "Permission mode (default: auto for Claude and Codex, default for Antigravity and OpenCode). " +
	"Claude: auto, default (ask first), acceptEdits, plan. Codex: auto, untrusted, read-only. " +
	"Antigravity: default (asks as its own settings say: out of the box, before commands only), acceptEdits, auto (asks only before irreversible actions), plan (the user approves its plan in a message). OpenCode: default (the user answers what it asks), plan"

var homeToolDefs = []map[string]any{
	{
		"name": "list_projects",
		"description": "List the user's projects: id, name, folder (mounted read-only here, at that path), session counts and last activity. " +
			"Projects the user creates while you talk are readable at once. One marked `readable: false` isn't mounted here yet (an admin added it from another folder, say): " +
			"Collie mounts it when this conversation's container restarts, which it does by itself once nothing runs in Home (after your turn ends, with no background work); the conversation then goes on with the user's next message. " +
			"Until then, have a session in that project read what you need.",
		"inputSchema": obj(map[string]any{}),
	},
	{
		"name": "list_sessions",
		"description": "List sessions (agent conversations), most recent first, with their model, reasoning effort and status: running, waiting (needs the user), idle, stopped or error. `background` lists work an agent left running after its turn (builds, tests, sub-agents); it reports back when that ends. " +
			"Sessions other members of a group started (`viewOnly`) run with their accounts: you can read, watch and diff them, not instruct, stop or archive them, and their waiting is for them, not the user. " +
			"The user's Home conversations are listed too, with project \"Home\" and `home: true`; the one you are in has `thisConversation: true`. " +
			"`worktreeRemoved`: the user removed the session's worktree folder to free disk; its branch and conversation are kept, and a message to it makes the worktree again (read_diff needs it).",
		"inputSchema": obj(map[string]any{
			"project":          prop("string", `Project id or name, or "home" for the user's Home conversations only; omit for all projects and Home`),
			"include_archived": prop("boolean", "Include archived sessions"),
			"finished": prop("boolean", "Only the user's finished sessions, ready to archive: idle or stopped, nothing in the background, on a worktree branch whose every commit the default branch (origin/main) already has, with nothing uncommitted. "+
				"Collie fetches first. Branches merged by squash or rebase don't count, nor do sessions in an isolated project whose container isn't running (the answer's notes say so). Home conversations are left out"),
			"limit": prop("integer", "Maximum number of sessions (default 30)"),
		}),
	},
	{
		"name": "read_session",
		"description": "Read a session's conversation, or one of the user's Home conversations: messages, tool calls, pending approvals and results, as numbered entries (#1 is the first). " +
			"By default the latest entries, with messages whole (the latest assistant message always). When the answer would get too long, older messages are shortened to their start, marked as shortened, and the oldest entries are left out; the answer says which. " +
			"`entry` reads one entry whole: a message, or a tool call with its whole input and output. `before` pages back to earlier entries. Answers stay within about 20,000 tokens.",
		"inputSchema": obj(map[string]any{
			"session":    prop("string", "Session id"),
			"last":       prop("integer", "How many entries to read, back from the latest (or from `before`) (default 40, at most 200)"),
			"before":     prop("integer", "Read the entries before this entry number, to page back"),
			"entry":      prop("integer", "Read only this entry, whole (its number from an earlier answer)"),
			"offset":     prop("integer", "With `entry`: go on from this character, for an entry too long for one answer (the answer says where)"),
			"max_tokens": prop("integer", "About how many tokens the answer may take (default 12000, at most 20000: Claude Code refuses tool results over 25,000). Japanese text and code take more tokens per character than English. The latest assistant message is shown whole within the 20000"),

			"attachments": prop("boolean", "List all of the conversation's attachments instead, newest first: their ids (for get_attachment and show_media), names, sizes, entries and who attached them"),
		}, "session"),
	},
	{
		"name": "start_session",
		"description": "Start an agent session in a project and give it instructions. The agent does not see this conversation, so make the prompt self-contained. " +
			"Its permission prompts go to the user. Returns the new session's id, title, model and effort.",
		"inputSchema": obj(map[string]any{
			"project":  prop("string", "Project id or name"),
			"prompt":   prop("string", "Instructions for the agent"),
			"agent":    map[string]any{"type": "string", "enum": agent.Names, "description": "Which agent (default claude)"},
			"mode":     prop("string", modeHelp),
			"model":    prop("string", `Model (default: the user's default for that agent). An alias or model id the agent accepts; "default" is the agent's own default`),
			"effort":   prop("string", effortHelp),
			"worktree": prop("boolean", "Work on a separate git branch and checkout, so it does not collide with other sessions in the project (default: on for git projects, as in New session; false works in the project's folder)"),
			"watch":    prop("boolean", "Have Collie tell you when it finishes its turn, needs the user, or fails (default true; see watch_session)"),
			"title":    prop("string", "Short title (default: from the prompt, or the issue's)"),
			"issue":    prop("string", "The issue (key, e.g. API-41) the session works on: it must be out of Triage, and `project` its project (omit `project` to use it). The session's branch is named after it, the issue moves to In Progress, and the agent gets tools to read it and report progress; still put what to do in the prompt"),
			"files":    homeFileProp,
		}, "prompt"),
	},
	listModelsDef,
	{
		"name": "send_message",
		"description": "Send more instructions to an existing session; it is queued if the agent is busy. " +
			"Not to a session that waits for the user's approval or answer, nor to an Antigravity session in Plan mode, where a message approves the plan: Collie refuses those, and the user answers in the session. " +
			"Only for sessions the user started: other members' sessions (`viewOnly` in list_sessions) run with their accounts and are view-only.",
		"inputSchema": obj(map[string]any{
			"session": prop("string", "Session id"),
			"text":    prop("string", "The message"),
			"files":   homeFileProp,
		}, "session", "text"),
	},
}

// ---- tools ----

// callTool serves the Home tools that do not depend on the conversation
// calling, except for marking it (tc.session) where they list or read
// Home conversations.
func (m *Manager) callTool(tc *toolConn, name string, raw json.RawMessage) (string, error) {
	raw = orEmpty(raw)
	a := m.scopeActor(tc.scope)
	switch name {
	case "list_projects":
		return m.toolListProjects(a)
	case "list_sessions":
		var p struct {
			Project  string `json:"project"`
			Archived bool   `json:"include_archived"`
			Finished bool   `json:"finished"`
			Limit    int    `json:"limit"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", err
		}
		return m.toolListSessions(a, tc.session, listReq{project: p.Project, archived: p.Archived, finished: p.Finished, limit: p.Limit, noHome: tc.elsewhere})
	case "read_session":
		var p readReq
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", err
		}
		return m.toolReadSession(a, tc.session, p)
	case "start_session":
		var p struct {
			Project  string `json:"project"`
			Prompt   string `json:"prompt"`
			Agent    string `json:"agent"`
			Mode     string `json:"mode"`
			Model    string `json:"model"`
			Effort   string `json:"effort"`
			Worktree *bool  `json:"worktree"`
			Title    string `json:"title"`
			Watch    *bool  `json:"watch"`
			Issue    string `json:"issue"`

			Files stringList `json:"attached_files"` // see homeFilesArg
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", err
		}
		if strings.TrimSpace(p.Project) == "" {
			if strings.TrimSpace(p.Issue) == "" {
				return "", errors.New("project is empty")
			}
			x, err := m.homeIssue(a, p.Issue)
			if err != nil {
				return "", fmt.Errorf("no issue %q", p.Issue)
			}
			p.Project = x.ProjectID
		}
		// Watched by the conversation calling, unless asked not to (or it
		// is not known).
		return m.toolStartSession(a, p.Project, CreateSessionReq{Prompt: p.Prompt, Agent: p.Agent, Mode: p.Mode,
			Model: p.Model, Effort: p.Effort, Title: p.Title, Issue: p.Issue, Files: p.Files}, p.Worktree, tc.session, p.Watch == nil || *p.Watch, tc.elsewhere)
	case "list_models":
		return m.toolListModels(a, raw)
	case "send_message":
		var p struct {
			Session string `json:"session"`
			Text    string `json:"text"`

			Files stringList `json:"attached_files"` // see homeFilesArg
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", err
		}
		return m.toolSendMessage(a, p.Session, p.Text, p.Files)
	}
	if text, ok, err := m.callScheduleTool(tc, name, raw); ok {
		return text, err
	}
	if homeIssueTool(name) {
		return m.callHomeIssueTool(tc, name, raw)
	}
	if homeFileTool(name) {
		return m.callHomeFileTool(tc, name, raw)
	}
	if homeAnswerTool(name) {
		return m.callAnswerTool(tc, name, raw)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func ago(ms int64) string {
	if ms <= 0 {
		return ""
	}
	d := time.Since(time.UnixMilli(ms))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func pretty(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// workProject resolves a project the Home agent may act on, by id or name:
// one of the user's in its paddock.
func (m *Manager) workProject(a Actor, ref string) (model.Project, error) {
	ref = strings.TrimSpace(ref)
	var named []model.Project
	for _, p := range m.homeProjects(a) {
		if p.ID == ref {
			return p, nil
		}
		if strings.EqualFold(p.Name, ref) {
			named = append(named, p)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		return model.Project{}, fmt.Errorf("no project %q (see list_projects)", ref)
	}
	return model.Project{}, fmt.Errorf("several projects are named %q; use its id", ref)
}

// viewSession resolves a session the Home agent may read or archive: a
// session in one of the user's projects of its paddock, or one of the
// user's own Home conversations in that paddock. Nobody else's Home
// conversations, not even for an admin.
func (m *Manager) viewSession(a Actor, sid string) (model.Session, model.Project, error) {
	s, err := m.visibleSession(a.ID, strings.TrimSpace(sid))
	p, ok := m.st.Project(s.ProjectID)
	if err != nil || !ok || !m.reaches(a, p) || (p.Home && !ownHome(a, p, s)) {
		return model.Session{}, model.Project{}, fmt.Errorf("no session %q (see list_sessions)", sid)
	}
	return s, p, nil
}

// ownHome: s is one of a's own Home conversations, in the paddock a's Home
// agent is in.
func ownHome(a Actor, p model.Project, s model.Session) bool {
	return p.Home && p.OwnerUser == a.ID && s.Owner == a.ID && (!a.walled() || p.Paddock == a.Paddock)
}

// workSession resolves a session the Home agent may act on: never a Home
// conversation, so that Home conversations cannot set each other going.
func (m *Manager) workSession(a Actor, sid string) (model.Session, model.Project, error) {
	s, p, err := m.viewSession(a, sid)
	if err != nil {
		return s, p, err
	}
	if p.Home {
		return model.Session{}, model.Project{}, errors.New("that is a Home conversation, not a project session: Home conversations can only be listed, read and archived")
	}
	return s, p, nil
}

func (m *Manager) toolListProjects(a Actor) (string, error) {
	type counts struct{ total, active, waiting int }
	per := map[string]*counts{}
	last := map[string]int64{}
	for _, s := range m.homeSessions(a) {
		if s.Archived {
			continue
		}
		c := per[s.ProjectID]
		if c == nil {
			c = &counts{}
			per[s.ProjectID] = c
		}
		c.total++
		switch s.Status {
		case model.StatusRunning, model.StatusStarting:
			c.active++
		case model.StatusWaiting:
			if s.Owner == a.ID { // others' wait for them, not the user
				c.waiting++
			}
		}
		last[s.ProjectID] = max(last[s.ProjectID], s.UpdatedAt)
	}
	type out struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Path         string `json:"path"`
		Group        string `json:"group,omitempty"`
		Runtime      string `json:"runtime"`
		Git          bool   `json:"git"`
		Sessions     int    `json:"sessions"`
		Running      int    `json:"running,omitempty"`
		NeedsUser    int    `json:"needsUser,omitempty"`
		LastActivity string `json:"lastActivity,omitempty"`
		// Readable is false for a folder this Home's container doesn't
		// mount (yet), with Note saying what to do.
		Readable *bool  `json:"readable,omitempty"`
		Note     string `json:"note,omitempty"`
	}
	sees := m.homeSees(a.ID, a.Paddock)
	list := []out{}
	for _, p := range m.homeProjects(a) {
		o := out{ID: p.ID, Name: p.Name, Path: p.Path, Runtime: p.Runtime, Git: p.Git, LastActivity: ago(last[p.ID])}
		if sees != nil && !sees(p.Path) {
			o.Readable, o.Note = new(false), homeUnreadNote
		}
		if o.Runtime == "" {
			o.Runtime = "host"
		}
		if p.OwnerGroup != "" && m.acc != nil {
			o.Group = m.acc.GroupName(p.OwnerGroup)
		}
		if c := per[p.ID]; c != nil {
			o.Sessions, o.Running, o.NeedsUser = c.total, c.active, c.waiting
		}
		list = append(list, o)
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return pretty(list), nil
}

// toolListSessions lists the user's sessions and Home conversations; here
// is the Home conversation calling, if Collie knows it.
// listReq is what list_sessions is asked for.
type listReq struct {
	project            string
	archived, finished bool
	limit              int
	noHome             bool // leave the user's Home conversations out
}

func (m *Manager) toolListSessions(a Actor, here string, req listReq) (string, error) {
	var only string
	if strings.TrimSpace(req.project) != "" {
		p, err := m.scheduleProject(a, req.project)
		if err != nil {
			return "", err
		}
		only = p.ID
	}
	limit, archived := req.limit, req.archived
	if limit <= 0 {
		limit = 30
	}
	// finished: only the sessions that are, and why each is.
	var why map[string]string
	var notes []string
	if req.finished {
		var err error
		if why, notes, err = m.finishedForHome(a, only); err != nil {
			return "", err
		}
	}
	type out struct {
		ID       string `json:"id"`
		Project  string `json:"project"`
		Home     bool   `json:"home,omitempty"`
		This     bool   `json:"thisConversation,omitempty"`
		Title    string `json:"title"`
		Agent    string `json:"agent"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
		Status   string `json:"status"`
		Mode     string `json:"mode"`
		Updated  string `json:"updated"`
		Preview  string `json:"preview,omitempty"`
		Branch   string `json:"branch,omitempty"`
		Worktree bool   `json:"worktree,omitempty"`
		// Its worktree's folder was removed to free disk (the branch stays).
		WorktreeRemoved bool `json:"worktreeRemoved,omitempty"`
		Archived        bool `json:"archived,omitempty"`
		Others          bool `json:"startedByAnotherMember,omitempty"`
		// Others' sessions run with their accounts: Home only reads them.
		ViewOnly bool `json:"viewOnly,omitempty"`
		// Background work the agent left running; it reports when it ends.
		Background []string `json:"background,omitempty"`
		// Finished: why it counts as finished (with finished=true).
		Finished string `json:"finished,omitempty"`
	}
	var ss []model.Session
	for _, s := range m.homeSessions(a) {
		p, ok := m.st.Project(s.ProjectID)
		if !ok || (p.Home && (req.noHome || !ownHome(a, p, s))) || (only != "" && s.ProjectID != only) || (s.Archived && !archived) {
			continue
		}
		if req.finished && why[s.ID] == "" {
			continue
		}
		ss = append(ss, s)
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i].UpdatedAt > ss[j].UpdatedAt })
	list := []out{}
	for _, s := range ss {
		if len(list) == limit {
			break
		}
		p, _ := m.st.Project(s.ProjectID)
		o := out{ID: s.ID, Project: p.Name, Title: s.Title, Agent: s.Agent, Model: orDefault(s.Model), Effort: orDefault(s.Effort), Status: s.Status, Mode: s.Mode,
			Updated: ago(s.UpdatedAt), Preview: s.Preview, Branch: s.Branch, Worktree: s.Worktree, WorktreeRemoved: s.WorktreeRemoved, Archived: s.Archived,
			Others: s.Owner != a.ID, ViewOnly: s.Owner != a.ID}
		if p.Home {
			o.Project, o.Home, o.This = "Home", true, s.ID == here
		}
		for _, t := range s.Tasks {
			o.Background = append(o.Background, cmp.Or(t.Title, t.Kind)+" (started "+ago(t.Started)+")")
		}
		o.Finished = why[s.ID]
		list = append(list, o)
	}
	if req.finished {
		if len(ss) > len(list) {
			notes = append(notes, fmt.Sprintf("%d more finished sessions are not listed (raise limit)", len(ss)-len(list)))
		}
		return pretty(map[string]any{"finished": list, "notes": notes}), nil
	}
	return pretty(list), nil
}

// finishedForHome checks the user's sessions (in one project if only is
// set) as Collie's "Archive sessions" does: why each finished one is, by
// id, and notes on the projects that couldn't be checked fully.
func (m *Manager) finishedForHome(a Actor, only string) (map[string]string, []string, error) {
	rep, err := m.FinishedSessions(a, only)
	if err != nil {
		return nil, nil, err
	}
	def := map[string]string{}
	notes := []string{}
	for _, pc := range rep.Projects {
		p, ok := m.st.Project(pc.ID)
		if !ok || !m.reaches(a, p) {
			continue // (another paddock's)
		}
		def[pc.ID] = cmp.Or(pc.Default, "the default branch")
		switch {
		case pc.NotRunning:
			notes = append(notes, fmt.Sprintf("%s: not checked, because the user's container for it isn't running (Collie doesn't start it just for this; it starts with the project's next session or terminal)", p.Name))
		case pc.Error != "":
			notes = append(notes, fmt.Sprintf("%s: couldn't check its sessions: %s", p.Name, pc.Error))
		case pc.FetchError != "":
			notes = append(notes, fmt.Sprintf("%s: couldn't fetch (%s), so merges since the last fetch aren't seen", p.Name, pc.FetchError))
		}
	}
	why := map[string]string{}
	for _, st := range rep.Sessions {
		if st.State != StateFinished {
			continue
		}
		s, ok := m.st.Session(st.ID)
		if !ok || !m.reachesSession(a, s) {
			continue
		}
		why[st.ID] = fmt.Sprintf("%s has all %d commits of %s, nothing uncommitted", def[s.ProjectID], st.Commits, s.Branch)
	}
	return why, notes, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// toolStartSession starts a session for the Home conversation conv ("" if
// it isn't known), watched by it if watch; far: for the user's Home on
// another server (CallToolHere), which watches it from there if it can.
func (m *Manager) toolStartSession(a Actor, project string, req CreateSessionReq, worktree *bool, conv string, watch, far bool) (string, error) {
	p, err := m.workProject(a, project)
	if err != nil {
		return "", err
	}
	req.Worktree = worktreeOr(worktree, p)
	if strings.TrimSpace(req.Prompt) == "" {
		return "", errors.New("prompt is empty")
	}
	if req.Agent == "" {
		req.Agent = "claude"
	}
	if unattendedMode(req.Mode) {
		return "", errors.New("the Home agent cannot start sessions without permission checks; ask the user to start it from Collie")
	}
	if !p.Isolated() && !a.Admin {
		return "", errHomeHostRun
	}
	req.ProjectID = p.ID
	req.Model, req.Effort = m.ResolveModelEffort(a.ID, req.Agent, req.Model, req.Effort)
	req.home = cmp.Or(conv, model.HomeUnknown)
	watchBy := ""
	if watch {
		watchBy = conv
	}
	var watchErr error
	if watchBy != "" {
		// Before its first message: Home hears of a first turn that ends
		// at once (an agent that can't start) too, and the user isn't
		// notified of it besides (see homeTells).
		req.Created = func(s model.Session) { watchErr = m.watch(watchBy, s.ID) }
	}
	farWatch := far && watch && m.notesFar != nil
	if farWatch {
		req.Created = m.startedFar(a.ID)
	}
	s, err := m.createSession(a, req, "home")
	if err != nil {
		return "", err
	}
	out := map[string]any{"id": s.ID, "title": s.Title, "project": p.Name, "agent": s.Agent, "model": orDefault(s.Model),
		"effort": orDefault(s.Effort), "mode": s.Mode, "status": s.Status, "branch": s.Branch}
	if watchBy != "" {
		out["watched"] = watchErr == nil
		if watchErr != nil {
			out["watchError"] = watchErr.Error()
		}
	}
	if farWatch {
		out["watched"] = true
	}
	return pretty(out), nil
}

// worktreeOr is the Home agent's worktree choice, or when it made none the
// New session and Schedules default: a worktree in a git project.
func worktreeOr(given *bool, p model.Project) bool {
	if given != nil {
		return *given
	}
	return p.Git
}

// orDefault names an unset model or effort for the Home agent: the agent's
// own default.
func orDefault(v string) string { return cmp.Or(v, "default") }

func (m *Manager) toolSendMessage(a Actor, sid, text string, files []string) (string, error) {
	s, p, err := m.workSession(a, sid)
	if err != nil {
		return "", err
	}
	if err := usersOwn(a, s); err != nil {
		return "", err
	}
	if !p.Isolated() && !a.Admin {
		return "", errHomeHostRun
	}
	if err := m.send(a, s.ID, text, nil, files, "home", Quoting{}); err != nil {
		return "", err
	}
	return fmt.Sprintf("Sent to %q in %s.", s.Title, p.Name), nil
}

var (
	errHomeWaits = errors.New("not sent: the session waits for the user's approval or answer, which a message would give or turn down in their place. Tell the user what it asks: they answer it in the session. A question one of their rules covers you may answer with answer_question. Send your message once it is answered")
	errHomePlan  = errors.New("not sent: the session is in Antigravity's Plan mode, where a message approves its plan. Tell the user about the plan: they approve it, or say what to change, in the session")
)

// homeMaySend refuses a message of a Home agent's to a session that waits
// for its user: the agents take one as an answer, Antigravity in Plan mode
// as the approval of its plan.
func (m *Manager) homeMaySend(r *Runtime) error {
	s, _ := m.st.Session(r.id)
	if s.Agent == "antigravity" && s.Mode == "plan" {
		return errHomePlan
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.Status == model.StatusWaiting || r.cur != nil && len(r.cur.asked) > 0 {
		return errHomeWaits
	}
	return nil
}
