package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// A fake GitHub token (the shape the timeline masks).
var fakeToken = "ghp_" + strings.Repeat("aB3", 12)

// homeFilesSetup is an admin's Home on the server (no podman here), one of
// its conversations, and a host-run project with a session.
func homeFilesSetup(t *testing.T) (m *Manager, h model.Project, conv *toolConn, work string) {
	t.Helper()
	m = newHomeTestManager(t)
	m.SetAccess(allAdmins{})
	m.cfg.ClaudeBin = fakeAgent(t, "claude", filepath.Join(t.TempDir(), "started"))
	h, err := m.EnsureHome(Actor{ID: "root", Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	m.st.PutSession(model.Session{ID: "h1", ProjectID: h.ID, Owner: "root", Cwd: h.Path, Agent: "claude", Title: "chat"})
	work = t.TempDir()
	m.st.PutProject(model.Project{ID: "p1", Name: "web", Path: work, OwnerUser: "root"})
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: "root", Cwd: work, Agent: "claude", Title: "bench"})
	return m, h, &toolConn{scope: toolScope{uid: "root"}, session: "h1"}, work
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// userItems are a session's messages from the user (or Home).
func userItems(t *testing.T, m *Manager, sid string) []*model.Item {
	t.Helper()
	items, _, err := m.Items(Actor{ID: "root", Admin: true}, sid, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []*model.Item
	for _, it := range items {
		if it.Kind == model.KindUser {
			out = append(out, it)
		}
	}
	return out
}

// unsentFiles counts the attached files no session holds.
func unsentFiles(t *testing.T, m *Manager) int {
	t.Helper()
	ents, _ := os.ReadDir(m.st.FilesDir())
	n := 0
	for _, e := range ents {
		if c, ok := m.fileClaim(e.Name()); ok && claimOf(c) == "" {
			n++
		}
	}
	return n
}

// Home attaches files from its container to start_session and
// send_message: they go as attached files, which the agent gets copies of
// outside its worktree, and the session shows.
func TestHomeAttachesFiles(t *testing.T) {
	m, h, conv, _ := homeFilesSetup(t)
	script := []byte("#!/bin/sh\nvirsh start test-vm\n")
	writeFile(t, filepath.Join(h.Path, "vm.sh"), script)
	data := filepath.Join(t.TempDir(), "data.csv")
	writeFile(t, data, []byte("a,b\n1,2\n"))

	text, isErr := callOn(t, m, conv, "start_session", map[string]any{"project": "web", "prompt": "Start the VM with the script", "files": []string{"vm.sh", data}, "watch": false})
	if isErr {
		t.Fatalf("start_session: %s", text)
	}
	var started struct{ ID string }
	if err := json.Unmarshal([]byte(text), &started); err != nil || started.ID == "" {
		t.Fatalf("start_session: %s", text)
	}
	msgs := userItems(t, m, started.ID)
	if len(msgs) != 1 || msgs[0].Via != "home" || len(msgs[0].Files) != 2 || msgs[0].Files[0].Name != "vm.sh" || msgs[0].Files[1].Name != "data.csv" {
		t.Fatalf("first message: %+v", msgs)
	}
	f := msgs[0].Files[0]
	if c, _ := m.fileClaim(f.ID); claimOf(c) != started.ID {
		t.Errorf("the file isn't the new session's: %q", claimOf(c))
	}
	// The agent gets a copy outside the project, and its path.
	in, err := m.stageInput(started.ID, queued{agent.Input{Text: "Start the VM with the script"}, msgs[0].Files})
	if err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(m.hostStageDir(started.ID), f.ID, "vm.sh")
	if !strings.Contains(in.Text, "- "+cp+" (") {
		t.Errorf("the agent's message: %q", in.Text)
	}
	if b, _ := os.ReadFile(cp); !bytes.Equal(b, script) {
		t.Errorf("the agent's copy: %q", b)
	}

	// send_message, with a path relative to the workspace in a folder.
	writeFile(t, filepath.Join(h.Path, "notes", "plan.md"), []byte("# plan"))
	if text, isErr := callOn(t, m, conv, "send_message", map[string]any{"session": "s1", "text": "Follow the plan", "files": "notes/plan.md"}); isErr {
		t.Fatalf("send_message: %s", text)
	}
	if msgs := userItems(t, m, "s1"); len(msgs) != 1 || len(msgs[0].Files) != 1 || msgs[0].Files[0].Name != "plan.md" {
		t.Fatalf("message: %+v", msgs)
	}

	// What can't go: nothing is left behind.
	big := filepath.Join(h.Path, "big.bin")
	writeFile(t, big, make([]byte, MaxFile+1))
	bad := map[string]any{
		"missing":     []string{"vm.sh", "nope.txt"},
		"a folder":    []string{"notes"},
		"too large":   []string{big},
		"too many":    slices.Repeat([]string{"vm.sh"}, maxMsgFiles+1),
		"empty path":  []string{" "},
		"not a list":  map[string]any{"x": 1},
		"no such one": []string{"vm.sh"}, // to a session that isn't there
	}
	for name, files := range bad {
		args := map[string]any{"session": "s1", "text": "x", "files": files}
		if name == "no such one" {
			args["session"] = "nope"
		}
		if text, isErr := callOn(t, m, conv, "send_message", args); !isErr {
			t.Errorf("%s: sent: %s", name, text)
		}
		if n := unsentFiles(t, m); n != 0 {
			t.Errorf("%s: %d files left behind", name, n)
		}
	}

	// Only Collie names attached files: Home can't send one of the user's
	// unsent uploads by its id.
	up, err := m.SaveFileBy("root", "draft.txt", strings.NewReader("draft"))
	if err != nil {
		t.Fatal(err)
	}
	if text, isErr := callOn(t, m, conv, "send_message", map[string]any{"session": "s1", "text": "x", attachedFilesArg: []string{up.ID}}); isErr {
		t.Fatalf("send_message: %s", text)
	}
	if msgs := userItems(t, m, "s1"); len(msgs) != 2 || len(msgs[1].Files) != 0 {
		t.Errorf("Home's attached_files went through: %+v", msgs[len(msgs)-1])
	}
	// Nor can another server pass paths.
	if _, _, err := m.CallToolHere("root", "send_message", json.RawMessage(`{"session":"s1","text":"x","files":["vm.sh"]}`)); err == nil {
		t.Error("CallToolHere read files from its own Home")
	}
}

// A session's agent attaches files for the user and Home; Home lists them,
// copies them into its workspace and shows them. The copies go with the
// session.
func TestAttachFilesForHome(t *testing.T) {
	m, h, conv, work := homeFilesSetup(t)
	agentTC := &toolConn{scope: toolScope{uid: "root", project: "p1"}, session: "s1"}
	names := func(tc *toolConn) []string {
		var out []string
		for _, d := range rpcOn(t, m, tc, "tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
			out = append(out, d.(map[string]any)["name"].(string))
		}
		return out
	}
	if got := names(agentTC); !slices.Contains(got, "attach_files") {
		t.Fatalf("the agent's tools: %v", got)
	}
	if got := names(conv); !slices.Contains(got, "attach_files") || !slices.Contains(got, "get_attachment") {
		t.Fatalf("Home's tools: %v", got)
	}

	results := []byte(`{"ops": 1200, "token": "` + fakeToken + `"}` + "\n")
	binary := append([]byte("PK\x03\x04\x00"), fakeToken...)
	writeFile(t, filepath.Join(work, "out", "bench.json"), results)
	writeFile(t, filepath.Join(work, "out", "logs.zip"), binary)
	writeFile(t, filepath.Join(work, "shot.png"), tinyPNG)

	text, isErr := callOn(t, m, agentTC, "attach_files", map[string]any{"files": []string{"out/bench.json", filepath.Join(work, "out", "logs.zip")}, "title": "Bench results"})
	if isErr || !strings.Contains(text, "bench.json") || !strings.Contains(text, "masked secrets in bench.json") || strings.Contains(text, "in logs.zip") {
		t.Fatalf("attach_files: %s", text)
	}
	if text, isErr := callOn(t, m, agentTC, "show_media", map[string]any{"files": []string{"shot.png"}}); isErr {
		t.Fatalf("show_media: %s", text)
	}
	items, _, _ := m.Items(Actor{ID: "root", Admin: true}, "s1", 0, 10)
	if len(items) != 2 || items[0].Kind != model.KindMedia || items[0].Text != "Bench results" || len(items[0].Files) != 2 {
		t.Fatalf("timeline: %+v", items)
	}
	bench, logs := items[0].Files[0], items[0].Files[1]
	shot := items[1].Media[0].ID
	stored := func(f model.File) []byte {
		p, _, ok := m.AttachedFile(f.ID)
		b, err := os.ReadFile(p)
		if !ok || err != nil {
			t.Fatalf("%s not kept: %v", f.Name, err)
		}
		return b
	}
	// Text is masked as the timeline is; other files go as they are.
	if b := stored(bench); bytes.Contains(b, []byte(fakeToken)) || !bytes.Contains(b, []byte(`"ops": 1200`)) || !bytes.Contains(b, []byte(redacted)) {
		t.Errorf("bench.json kept as %q", b)
	}
	if b := stored(logs); !bytes.Equal(b, binary) {
		t.Errorf("logs.zip kept as %q", b)
	}
	if !m.FileVisible("root", bench.ID) {
		t.Error("the user can't download it")
	}
	if line := formatItem(items[0], 1); !strings.Contains(line, "attached files bench.json (id "+bench.ID) || !strings.HasSuffix(line, ": Bench results") {
		t.Errorf("Home sees: %s", line)
	}
	if line := formatItem(items[1], 2); !strings.Contains(line, "shot.png [id "+shot+"]") {
		t.Errorf("Home sees: %s", line)
	}
	for _, bad := range []any{[]string{"missing.txt"}, []string{"out"}, []string{}} {
		if text, isErr := callOn(t, m, agentTC, "attach_files", map[string]any{"files": bad}); !isErr {
			t.Errorf("attached %v: %s", bad, text)
		}
	}
	if text, isErr := callOn(t, m, &toolConn{scope: agentTC.scope}, "attach_files", map[string]any{"files": []string{"shot.png"}}); !isErr {
		t.Errorf("attached for a session Collie doesn't know: %s", text)
	}

	// Home lists them all, newest first.
	text, isErr = callOn(t, m, conv, "read_session", map[string]any{"session": "s1", "attachments": true})
	if isErr {
		t.Fatalf("read_session: %s", text)
	}
	var listed []attachment
	if err := json.Unmarshal([]byte(text[strings.Index(text, "["):]), &listed); err != nil {
		t.Fatalf("read_session: %s: %v", text, err)
	}
	if len(listed) != 3 || listed[0].ID != shot || listed[0].Kind != "image" || listed[0].Entry != 2 || listed[0].By != "agent" ||
		listed[1].ID != bench.ID || listed[1].Name != "bench.json" || listed[1].Kind != "file" || listed[1].Entry != 1 || listed[2].ID != logs.ID {
		t.Errorf("attachments: %s", text)
	}

	// get_attachment copies one into the workspace.
	text, isErr = callOn(t, m, conv, "get_attachment", map[string]any{"session": "s1", "attachment": bench.ID})
	want := filepath.Join(h.Path, fromSessions, "s1", bench.ID, "bench.json")
	if isErr || !strings.Contains(text, want) {
		t.Fatalf("get_attachment: %s", text)
	}
	if b, _ := os.ReadFile(want); !bytes.Equal(b, stored(bench)) {
		t.Errorf("Home's copy: %q", b)
	}
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "s1", "attachment": shot}); isErr || !strings.Contains(text, "shot.png") {
		t.Errorf("get_attachment of an image: %s", text)
	}
	// Only what the session holds.
	other, _ := m.saveSessionFile("h1", "mine.txt", []byte("x"))
	for _, id := range []string{other.ID, strings.Repeat("0", 32), "../../etc/passwd", ""} {
		if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "s1", "attachment": id}); !isErr {
			t.Errorf("got %q: %s", id, text)
		}
	}
	// A link Home left in its workspace isn't followed out of it.
	outside := t.TempDir()
	_ = os.RemoveAll(filepath.Join(h.Path, fromSessions))
	if err := os.Symlink(outside, filepath.Join(h.Path, fromSessions)); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "s1", "attachment": bench.ID}); !isErr {
		t.Errorf("wrote through a link: %s", text)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Errorf("wrote outside the workspace: %v", ents)
	}
	_ = os.Remove(filepath.Join(h.Path, fromSessions))

	// show_media shows an attachment in the Home conversation.
	if text, isErr := callOn(t, m, conv, "show_media", map[string]any{"files": []any{map[string]any{"session": "s1", "attachment": shot, "caption": "from the bench"}}}); isErr {
		t.Fatalf("show_media of an attachment: %s", text)
	}
	hi, _, _ := m.Items(Actor{ID: "root", Admin: true}, "h1", 0, 10)
	if len(hi) != 1 || len(hi[0].Media) != 1 || hi[0].Media[0].Name != "shot.png" || hi[0].Media[0].ID == shot {
		t.Fatalf("Home's timeline: %+v", hi)
	}
	if c, _ := m.uploadClaim(hi[0].Media[0].ID); claimOf(c) != "h1" {
		t.Error("what Home shows isn't its conversation's")
	}
	if text, isErr := callOn(t, m, conv, "show_media", map[string]any{"files": []any{map[string]any{"session": "s1", "attachment": logs.ID}}}); !isErr {
		t.Errorf("showed a zip: %s", text)
	}
	if text, isErr := callOn(t, m, agentTC, "show_media", map[string]any{"files": []any{map[string]any{"session": "s1", "attachment": shot}}}); !isErr {
		t.Errorf("a session's agent showed an attachment by id: %s", text)
	}

	// Deleting the session deletes Home's copies too.
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "s1", "attachment": bench.ID}); isErr {
		t.Fatalf("get_attachment: %s", text)
	}
	if err := m.deleteSession("s1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.Path, fromSessions, "s1")); !os.IsNotExist(err) {
		t.Errorf("Home's copies kept: %v", err)
	}
	if _, _, ok := m.AttachedFile(bench.ID); ok {
		t.Error("the attachment kept")
	}
}

// In a group project, Home reaches the attachments of the sessions its
// user may see: their own, and the shared ones of other members.
func TestHomeAttachmentsFollowSessionVisibility(t *testing.T) {
	m := newHomeTestManager(t)
	access := fakeAccess{"team": {"alice": "owner", "bob": "member"}}
	m.SetAccess(access)
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: t.TempDir(), OwnerGroup: "team", Runtime: "container"})
	bobHome := t.TempDir()
	m.st.PutProject(model.Project{ID: "hb", Name: "Home", Path: bobHome, OwnerUser: "bob", Home: true, Runtime: "container"})
	m.st.PutSession(model.Session{ID: "shared", ProjectID: "pt", Owner: "alice", Shared: true})
	m.st.PutSession(model.Session{ID: "private", ProjectID: "pt", Owner: "alice"})
	attach := func(sid string) model.File {
		f, err := m.saveSessionFile(sid, "result.csv", []byte("a,b"))
		if err != nil {
			t.Fatal(err)
		}
		r, _ := m.runtime(sid)
		r.sinkPut(&model.Item{ID: "m-" + model.NewID(), Kind: model.KindMedia, Files: []model.File{f}, Done: true})
		return f
	}
	shared, private := attach("shared"), attach("private")

	text, isErr := call(t, m, "bob", "read_session", map[string]any{"session": "shared", "attachments": true})
	if isErr || !strings.Contains(text, shared.ID) {
		t.Errorf("bob's Home lists the shared session's attachments: %s", text)
	}
	if text, isErr := call(t, m, "bob", "get_attachment", map[string]any{"session": "shared", "attachment": shared.ID}); isErr {
		t.Errorf("bob's Home copies from a shared session: %s", text)
	}
	if text, isErr := call(t, m, "bob", "get_attachment", map[string]any{"session": "private", "attachment": private.ID}); !isErr {
		t.Errorf("bob's Home copied from alice's private session: %s", text)
	}
	if _, _, err := m.SessionAttachmentHere("bob", "private", private.ID); err == nil {
		t.Error("another server's Home got alice's private attachment for bob")
	}
	if p, name, err := m.SessionAttachmentHere("bob", "shared", shared.ID); err != nil || name != "result.csv" || !strings.HasPrefix(p, m.st.FilesDir()) {
		t.Errorf("SessionAttachmentHere: %q %q %v", p, name, err)
	}
	// Removed from the group: gone for him.
	delete(access["team"], "bob")
	if text, isErr := call(t, m, "bob", "get_attachment", map[string]any{"session": "shared", "attachment": shared.ID}); !isErr {
		t.Errorf("a removed member's Home copied it: %s", text)
	}
}

// filesRemote is a toolsRemote that also carries files, as a build would:
// what Home attaches is uploaded to the other server as the user.
type filesRemote struct {
	toolsRemote
	here *Manager
}

func (r *filesRemote) CallToolWithFiles(a Actor, tool string, args json.RawMessage) (string, bool, error) {
	var o map[string]json.RawMessage
	_ = json.Unmarshal(args, &o)
	var ids, there []string
	_ = json.Unmarshal(o[attachedFilesArg], &ids)
	for _, id := range ids {
		p, f, ok := r.here.AttachedFile(id)
		if !ok || !r.here.FileVisible(a.ID, id) {
			return "", true, fmt.Errorf("no file %s", id)
		}
		fh, _ := os.Open(p)
		g, err := r.other.SaveFileBy(a.ID, f.Name, fh)
		fh.Close()
		if err != nil {
			return "", true, err
		}
		there = append(there, g.ID)
	}
	o[attachedFilesArg] = mustJSON(there)
	return r.other.CallToolHere(a.ID, tool, mustJSON(o))
}

func (r *filesRemote) SessionAttachment(a Actor, sid, id string, w io.Writer) (string, bool, error) {
	if _, ok := r.other.st.Session(sid); !ok {
		return "", false, nil
	}
	p, name, err := r.other.SessionAttachmentHere(a.ID, sid, id)
	if err != nil {
		return "", true, err
	}
	fh, err := os.Open(p)
	if err != nil {
		return "", true, err
	}
	defer fh.Close()
	_, err = io.Copy(w, fh)
	return name, true, err
}

// Sessions on another server: files reach them, and their attachments
// Home, only through a build that carries them; without, Home is told.
func TestHomeFilesElsewhere(t *testing.T) {
	m, h, conv, _ := homeFilesSetup(t)
	writeFile(t, filepath.Join(h.Path, "vm.sh"), []byte("#!/bin/sh\n"))

	far, _ := newTestManager(t)
	far.toolLn = map[string]net.Listener{}
	far.st.PutProject(model.Project{ID: "fp", Name: "beta", Path: t.TempDir(), OwnerUser: "root", Runtime: "container"})
	far.st.PutSession(model.Session{ID: "f1", ProjectID: "fp", Owner: "root", Title: "far work", Status: model.StatusIdle})
	farFile, err := far.saveSessionFile("f1", "bench.json", []byte(`{"ops":1}`))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := far.runtime("f1")
	r.sinkPut(&model.Item{ID: "m-x", Kind: model.KindMedia, Files: []model.File{farFile}, Done: true})

	// A build that doesn't carry files.
	m.SetRemote(&toolsRemote{other: far})
	if text, isErr := callOn(t, m, conv, "send_message", map[string]any{"session": "f1", "text": "x", "files": []string{"vm.sh"}}); !isErr || !strings.Contains(text, "another server") {
		t.Errorf("files to a session elsewhere: %s", text)
	}
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "f1", "attachment": farFile.ID}); !isErr || !strings.Contains(text, "another server") {
		t.Errorf("get_attachment elsewhere: %s", text)
	}
	if n := unsentFiles(t, m); n != 0 {
		t.Errorf("%d files left behind", n)
	}
	// Without files, the message still goes.
	if text, isErr := callOn(t, m, conv, "send_message", map[string]any{"session": "f1", "text": "hello"}); isErr {
		t.Errorf("send_message elsewhere: %s", text)
	}

	// One that does.
	m.SetRemote(&filesRemote{toolsRemote: toolsRemote{other: far}, here: m})
	if text, isErr := callOn(t, m, conv, "send_message", map[string]any{"session": "f1", "text": "Run it", "files": []string{"vm.sh"}}); isErr {
		t.Fatalf("send_message with files elsewhere: %s", text)
	}
	var got *model.Item
	for range 100 {
		items, _, _ := far.Items(Actor{ID: "root"}, "f1", 0, 10)
		for _, it := range items {
			if it.Kind == model.KindUser && it.Text == "Run it" {
				got = it
			}
		}
		if got != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got == nil || len(got.Files) != 1 || got.Files[0].Name != "vm.sh" {
		t.Fatalf("the message there: %+v", got)
	}
	if n := unsentFiles(t, m); n != 0 {
		t.Errorf("%d files left behind here", n)
	}
	text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "f1", "attachment": farFile.ID})
	want := filepath.Join(h.Path, fromSessions, "f1", farFile.ID, "bench.json")
	if isErr || !strings.Contains(text, want) || !strings.Contains(text, "another server") {
		t.Fatalf("get_attachment elsewhere: %s", text)
	}
	if b, _ := os.ReadFile(want); string(b) != `{"ops":1}` {
		t.Errorf("Home's copy: %q", b)
	}
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "f1", "attachment": strings.Repeat("0", 32)}); !isErr {
		t.Errorf("got a missing attachment: %s", text)
	}
	if text, isErr := callOn(t, m, conv, "get_attachment", map[string]any{"session": "../x", "attachment": farFile.ID}); !isErr {
		t.Errorf("an odd session id: %s", text)
	}
	// get_attachment isn't one of the tools another server runs here.
	if _, _, err := far.CallToolHere("root", "get_attachment", json.RawMessage(`{"session":"f1","attachment":"`+farFile.ID+`"}`)); err == nil {
		t.Error("CallToolHere ran get_attachment")
	}
}

// read_session names the attachments of each entry, by id.
func TestReadSessionNamesAttachments(t *testing.T) {
	f := model.File{ID: strings.Repeat("a", 32), Name: "brief.pdf", Size: 2048}
	img := strings.Repeat("b", 32) + ".png"
	user := formatItem(&model.Item{Kind: model.KindUser, Text: "look", Images: []string{img}, Files: []model.File{f}}, 3)
	if !strings.Contains(user, "[1 image(s): ids "+img+"]") || !strings.Contains(user, "[attached: brief.pdf (id "+f.ID+", 2 KB)]") {
		t.Errorf("user message: %s", user)
	}
	tool := formatItem(&model.Item{Kind: model.KindTool, Tool: &model.Tool{Name: "Screenshot"}, Images: []string{img}}, 4)
	if !regexp.MustCompile(`\[1 image\(s\): ids b+\.png\]`).MatchString(tool) {
		t.Errorf("tool: %s", tool)
	}
}
