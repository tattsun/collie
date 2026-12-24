package session

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// toolNames are the tools tc's agent is offered.
func toolNames(t *testing.T, m *Manager, tc *toolConn) []string {
	t.Helper()
	var out []string
	for _, d := range rpcOn(t, m, tc, "tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
		out = append(out, d.(map[string]any)["name"].(string))
	}
	return out
}

// toolDef is the definition of tool name tc's agent is offered (nil if
// none).
func toolDef(t *testing.T, m *Manager, tc *toolConn, name string) map[string]any {
	t.Helper()
	for _, d := range rpcOn(t, m, tc, "tools/list", nil)["result"].(map[string]any)["tools"].([]any) {
		if def := d.(map[string]any); def["name"] == name {
			return def
		}
	}
	return nil
}

// lastFiles are the files of a conversation's latest item that has some.
func lastFiles(t *testing.T, m *Manager, uid, sid string) (*model.Item, []model.File) {
	t.Helper()
	items, _, err := m.Items(Actor{ID: uid}, sid, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(items) - 1; i >= 0; i-- {
		if len(items[i].Files) > 0 {
			return items[i], items[i].Files
		}
	}
	return nil, nil
}

// storedFile is what Collie keeps of an attached file.
func storedFile(t *testing.T, m *Manager, f model.File) []byte {
	t.Helper()
	p, _, ok := m.AttachedFile(f.ID)
	if !ok {
		t.Fatalf("%s isn't kept", f.Name)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// heldBy counts the attached files sid holds.
func heldBy(t *testing.T, m *Manager, sid string) int {
	t.Helper()
	ents, _ := os.ReadDir(m.st.FilesDir())
	n := 0
	for _, e := range ents {
		if c, ok := m.fileClaim(e.Name()); ok && claimOf(c) == sid {
			n++
		}
	}
	return n
}

// Home gives the user files: attach_files attaches them to the Home
// conversation, where the user downloads them. They are that
// conversation's, like a session's attachments, and go with it.
func TestHomeGivesTheUserFiles(t *testing.T) {
	m, h, conv, _ := homeFilesSetup(t)
	m.st.PutSession(model.Session{ID: "h2", ProjectID: h.ID, Owner: "root", Cwd: h.Path, Agent: "claude", Title: "other chat"})

	def := toolDef(t, m, conv, "attach_files")
	if def == nil || !strings.Contains(def["description"].(string), "download right from this chat") || strings.Contains(def["description"].(string), "this session's folder") {
		t.Fatalf("Home's attach_files: %v", def)
	}
	files := def["inputSchema"].(map[string]any)["properties"].(map[string]any)["files"].(map[string]any)
	if !strings.Contains(files["description"].(string), "relative to your workspace") || files["maxItems"] != float64(maxMsgFiles) {
		t.Errorf("Home's attach_files files: %v", files)
	}
	agentTC := &toolConn{scope: toolScope{uid: "root", project: "p1"}, session: "s1"}
	if d := toolDef(t, m, agentTC, "attach_files"); d == nil || !strings.Contains(d["description"].(string), "this session's folder") {
		t.Errorf("a session's attach_files: %v", d)
	}

	slides := append([]byte("PK\x03\x04\x14\x00"), bytes.Repeat([]byte{0, 1, 2}, 100)...)
	writeFile(t, filepath.Join(h.Path, "out", "deck.pptx"), slides)
	writeFile(t, filepath.Join(h.Path, "notes.md"), []byte("# Notes\ntoken: "+fakeToken+"\n"))

	text, isErr := callOn(t, m, conv, "attach_files", map[string]any{"files": []string{"out/deck.pptx", filepath.Join(h.Path, "notes.md")}, "title": "The deck"})
	if isErr || !strings.Contains(text, "deck.pptx") || !strings.Contains(text, "download them from this chat") || !strings.Contains(text, "masked secrets in notes.md") {
		t.Fatalf("attach_files: %s", text)
	}
	it, got := lastFiles(t, m, "root", "h1")
	if it == nil || it.Kind != model.KindMedia || it.Text != "The deck" || len(got) != 2 || got[0].Name != "deck.pptx" || got[1].Name != "notes.md" {
		t.Fatalf("Home's timeline: %+v", it)
	}
	deck, notes := got[0], got[1]
	if b := storedFile(t, m, deck); !bytes.Equal(b, slides) {
		t.Errorf("deck.pptx kept as %q", b)
	}
	if b := storedFile(t, m, notes); bytes.Contains(b, []byte(fakeToken)) || !bytes.Contains(b, []byte(redacted)) {
		t.Errorf("notes.md kept as %q", b)
	}
	for _, f := range got {
		if c, _ := m.fileClaim(f.ID); claimOf(c) != "h1" {
			t.Errorf("%s isn't the conversation's: %q", f.Name, claimOf(c))
		}
		if !m.FileVisible("root", f.ID) {
			t.Errorf("the user can't download %s", f.Name)
		}
		if m.FileVisible("alice", f.ID) {
			t.Errorf("someone else can download %s", f.Name)
		}
	}

	// The user's other Home conversations see them, as any attachment.
	h2 := homeConn("root", "h2")
	text, isErr = callOn(t, m, h2, "read_session", map[string]any{"session": "h1", "attachments": true})
	if isErr || !strings.Contains(text, deck.ID) || !strings.Contains(text, notes.ID) {
		t.Errorf("read_session of the conversation: %s", text)
	}
	if text, isErr := callOn(t, m, h2, "get_attachment", map[string]any{"session": "h1", "attachment": deck.ID}); isErr || !strings.Contains(text, "deck.pptx") {
		t.Errorf("get_attachment from the conversation: %s", text)
	}

	// Nothing is attached for a conversation Collie doesn't know, nor for
	// a session on Home's socket.
	for _, tc := range []*toolConn{{scope: conv.scope}, {scope: conv.scope, session: "s1"}} {
		if slices.Contains(toolNames(t, m, tc), "attach_files") {
			t.Errorf("attach_files offered to %q on Home's socket", tc.session)
		}
		if text, isErr := callOn(t, m, tc, "attach_files", map[string]any{"files": []string{"notes.md"}}); !isErr {
			t.Errorf("attached for %q on Home's socket: %s", tc.session, text)
		}
	}
	// Nor in a sealed one (as for sessions).
	sealed, _ := m.st.Session("h1")
	sealed.Sealed = true
	m.st.PutSession(sealed)
	if slices.Contains(toolNames(t, m, conv), "attach_files") {
		t.Error("attach_files offered to a sealed conversation")
	}
	if text, isErr := callOn(t, m, conv, "attach_files", map[string]any{"files": []string{"notes.md"}}); !isErr {
		t.Errorf("attached in a sealed conversation: %s", text)
	}
	sealed.Sealed = false
	m.st.PutSession(sealed)
	if text, isErr := callOn(t, m, &toolConn{scope: conv.scope, session: "h1", sealed: true}, "attach_files", map[string]any{"files": []string{"notes.md"}}); !isErr {
		t.Errorf("attached on a sealed socket: %s", text)
	}

	// show_media points to it for what it doesn't show.
	text, isErr = callOn(t, m, conv, "show_media", map[string]any{"files": []string{"out/deck.pptx"}})
	if !isErr || !strings.Contains(text, "attach_files") {
		t.Errorf("show_media of slides: %s", text)
	}
	if d := toolDef(t, m, conv, "show_media"); d == nil || !strings.Contains(d["description"].(string), "use attach_files") {
		t.Errorf("Home's show_media: %v", d)
	}
	if text, isErr := callOn(t, m, &toolConn{scope: agentTC.scope}, "show_media", map[string]any{"files": []string{filepath.Join(h.Path, "out", "deck.pptx")}}); !isErr || strings.Contains(text, "attach_files") {
		t.Errorf("show_media for a session Collie doesn't know: %s", text)
	}

	// The instructions say so.
	if !strings.Contains(homeInstructions, "`attach_files`: give the user files") || !strings.Contains(homeServerInstructions, "attach_files") {
		t.Error("Home isn't told about attach_files")
	}

	// They go with the conversation.
	if err := m.deleteSession("h1", false); err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		if _, _, ok := m.AttachedFile(f.ID); ok {
			t.Errorf("%s kept after its conversation was deleted", f.Name)
		}
	}
}

// attach_files in Home reads paths as the files Home passes to sessions
// do, with the same limits: what one takes the other takes, and what one
// refuses the other refuses, leaving nothing behind.
func TestHomeAttachFilesReadsAsSendMessage(t *testing.T) {
	m, h, conv, _ := homeFilesSetup(t)
	outside := t.TempDir()
	writeFile(t, filepath.Join(h.Path, "notes", "plan.md"), []byte("# plan"))
	writeFile(t, filepath.Join(outside, "far.txt"), []byte("far away"))
	writeFile(t, filepath.Join(filepath.Dir(h.Path), "up.txt"), []byte("one up"))
	if err := os.Symlink(filepath.Join(outside, "far.txt"), filepath.Join(h.Path, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "gone.txt"), filepath.Join(h.Path, "dangling.txt")); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(h.Path, "big.bin")
	writeFile(t, big, make([]byte, MaxFile+1))

	cases := []struct {
		name  string
		files []string
		ok    bool
	}{
		{"relative, in a folder", []string{"notes/plan.md"}, true},
		{"absolute", []string{filepath.Join(h.Path, "notes", "plan.md")}, true},
		{"spaces around", []string{"  notes/plan.md "}, true},
		{"out of the workspace", []string{"../up.txt"}, true},
		{"absolute, elsewhere", []string{filepath.Join(outside, "far.txt")}, true},
		{"a link", []string{"link.txt"}, true},
		{"a dangling link", []string{"dangling.txt"}, false},
		{"a folder", []string{"notes"}, false},
		{"missing", []string{"notes/plan.md", "nope.txt"}, false},
		{"too large", []string{big}, false},
		{"too many", slices.Repeat([]string{"notes/plan.md"}, maxMsgFiles+1), false},
		{"empty path", []string{" "}, false},
	}
	for _, c := range cases {
		sent, mine := heldBy(t, m, "s1"), heldBy(t, m, "h1")
		sendText, sendErr := callOn(t, m, conv, "send_message", map[string]any{"session": "s1", "text": c.name, "files": c.files})
		attachText, attachErr := callOn(t, m, conv, "attach_files", map[string]any{"files": c.files})
		if sendErr == c.ok || attachErr == c.ok {
			t.Errorf("%s: send_message failed %v (%s), attach_files failed %v (%s); want ok %v", c.name, sendErr, sendText, attachErr, attachText, c.ok)
			continue
		}
		if !c.ok {
			if heldBy(t, m, "s1") != sent || heldBy(t, m, "h1") != mine || unsentFiles(t, m) != 0 {
				t.Errorf("%s: files left behind", c.name)
			}
			continue
		}
		_, a := lastFiles(t, m, "root", "s1")
		_, b := lastFiles(t, m, "root", "h1")
		if len(a) != len(b) {
			t.Fatalf("%s: %d files sent, %d attached", c.name, len(a), len(b))
		}
		for i := range a {
			if a[i].Name != b[i].Name || !bytes.Equal(storedFile(t, m, a[i]), storedFile(t, m, b[i])) {
				t.Errorf("%s: sent %s, attached %s", c.name, a[i].Name, b[i].Name)
			}
		}
	}
}

// A paddock's Home gives its user files that stay in the paddock: no Home
// of the default paddock or of another paddock lists, copies or shows
// them, no session's agent shows them, and no other server's Home gets
// them; only the Home conversations of that paddock's Home reach them.
func TestHomeGivenFilesStayInThePaddock(t *testing.T) {
	m := paddockFixture(t)
	f := withPodman(t, m)
	f.set("state", "running")
	// The container's head reads the server's files (the workspace is at
	// the same path in it).
	f.set("inside", `case "$*" in *" head -c "*) for a; do last=$a; done; cat "$last"; exit 0 ;; esac`)
	m.st.PutPaddock(model.Paddock{ID: "pdB", Name: "Bravo", OwnerUser: "alice"})
	hB := model.Project{ID: "hB", Name: "Home", Path: t.TempDir(), OwnerUser: "alice", Home: true, Runtime: "container", Paddock: "pdB", Network: model.NetAllowlist}
	m.st.PutProject(hB)
	m.st.PutSession(model.Session{ID: "home-b", ProjectID: "hB", Owner: "alice", Cwd: hB.Path, Title: "bravo chat", Status: model.StatusIdle})
	hA, _ := m.st.Project("hA")
	acmeChat, _ := m.st.Session("home-acme")
	acmeChat.Cwd = hA.Path
	m.st.PutSession(acmeChat)
	m.st.PutSession(model.Session{ID: "home-acme2", ProjectID: "hA", Owner: "alice", Cwd: hA.Path, Title: "acme too", Status: model.StatusIdle})

	acme := acmeConn()
	writeFile(t, filepath.Join(hA.Path, "report.pdf"), []byte("%PDF-1.7\nfor Acme only\n"))
	writeFile(t, filepath.Join(hA.Path, "chart.png"), tinyPNG)
	if !slices.Contains(toolNames(t, m, acme), "attach_files") {
		t.Fatal("the Acme Home isn't offered attach_files")
	}
	text, isErr := callOn(t, m, acme, "attach_files", map[string]any{"files": []string{"report.pdf", "chart.png"}, "title": "For Acme"})
	if isErr {
		t.Fatalf("attach_files in the Acme Home: %s", text)
	}
	_, got := lastFiles(t, m, "alice", "home-acme")
	if len(got) != 2 || got[0].Name != "report.pdf" || got[1].Name != "chart.png" {
		t.Fatalf("the Acme conversation: %+v", got)
	}
	report, chart := got[0], got[1]
	if !bytes.Equal(storedFile(t, m, report), []byte("%PDF-1.7\nfor Acme only\n")) {
		t.Errorf("report.pdf kept as %q", storedFile(t, m, report))
	}
	if !m.FileVisible("alice", report.ID) || m.FileVisible("bob", report.ID) {
		t.Error("the download isn't alice's alone")
	}

	// Inside the paddock: the Acme Home's other conversation reaches them.
	acme2 := &toolConn{scope: acme.scope, session: "home-acme2"}
	if text, isErr := callOn(t, m, acme2, "read_session", map[string]any{"session": "home-acme", "attachments": true}); isErr || !strings.Contains(text, report.ID) {
		t.Errorf("the Acme Home can't list them: %s", text)
	}
	if text, isErr := callOn(t, m, acme2, "get_attachment", map[string]any{"session": "home-acme", "attachment": report.ID}); isErr {
		t.Errorf("the Acme Home can't copy one: %s", text)
	}
	if text, isErr := callOn(t, m, acme2, "show_media", map[string]any{"files": []any{map[string]any{"session": "home-acme", "attachment": chart.ID}}}); isErr {
		t.Errorf("the Acme Home can't show one: %s", text)
	}

	// Outside it: the default paddock's Home and the Bravo Home.
	for who, tc := range map[string]*toolConn{"default Home": homeConn("alice", "h1"), "Bravo Home": {scope: toolScope{uid: "alice", paddock: "pdB"}, session: "home-b"}} {
		text, _ := callOn(t, m, tc, "list_sessions", map[string]any{})
		if hasID(text, "home-acme") {
			t.Errorf("%s lists the Acme conversation: %s", who, text)
		}
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"read_session", map[string]any{"session": "home-acme", "attachments": true}},
			{"read_session", map[string]any{"session": "home-acme"}},
			{"get_attachment", map[string]any{"session": "home-acme", "attachment": report.ID}},
			{"get_attachment", map[string]any{"session": "home-acme", "attachment": chart.ID}},
			{"show_media", map[string]any{"files": []any{map[string]any{"session": "home-acme", "attachment": chart.ID}}}},
		} {
			text, isErr := callOn(t, m, tc, c.tool, c.args)
			if !isErr || strings.Contains(text, report.ID) || strings.Contains(text, "for Acme only") {
				t.Errorf("%s: %s %v went through: %s", who, c.tool, c.args, text)
			}
		}
		// Nor does an Acme conversation get attached to through its socket.
		other := &toolConn{scope: tc.scope, session: "home-acme"}
		if slices.Contains(toolNames(t, m, other), "attach_files") {
			t.Errorf("%s's socket offers attach_files for the Acme conversation", who)
		}
		if text, isErr := callOn(t, m, other, "attach_files", map[string]any{"files": []string{filepath.Join(hA.Path, "report.pdf")}}); !isErr {
			t.Errorf("%s's socket attached to the Acme conversation: %s", who, text)
		}
	}
	for _, sid := range []string{"h1", "home-b"} {
		s, _ := m.st.Session(sid)
		pr, _ := m.st.Project(s.ProjectID)
		if _, err := os.Stat(filepath.Join(pr.Path, fromSessions, "home-acme")); !os.IsNotExist(err) {
			t.Errorf("a copy reached the workspace of %s's Home: %v", sid, err)
		}
		if _, got := lastFiles(t, m, "alice", sid); len(got) > 0 {
			t.Errorf("files reached %s: %+v", sid, got)
		}
	}

	// A session's agent in the paddock doesn't show them by id.
	beta := &toolConn{scope: toolScope{uid: "alice", project: "pb"}, session: "sess-beta"}
	if text, isErr := callOn(t, m, beta, "show_media", map[string]any{"files": []any{map[string]any{"session": "home-acme", "attachment": chart.ID}}}); !isErr {
		t.Errorf("a session's agent showed one: %s", text)
	}
	// Another server's Home (a default paddock's) gets nothing of a Home
	// conversation here: not the Acme one's, nor the default one's.
	if _, _, err := m.SessionAttachmentHere("alice", "home-acme", report.ID); err == nil {
		t.Error("another server's Home got the Acme Home's file")
	}
	h1File, err := m.saveSessionFile("h1", "mine.txt", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := m.runtime("h1")
	r.sinkPut(&model.Item{ID: "m-" + model.NewID(), Kind: model.KindMedia, Files: []model.File{h1File}, Done: true})
	if text, isErr := callOn(t, m, homeConn("alice", "h2"), "get_attachment", map[string]any{"session": "h1", "attachment": h1File.ID}); isErr {
		t.Fatalf("the default Home can't copy its own: %s", text)
	}
	if _, _, err := m.SessionAttachmentHere("alice", "h1", h1File.ID); err == nil {
		t.Error("another server's Home got a file of the default Home's conversation")
	}
	if _, _, err := m.CallToolHere("alice", "attach_files", json.RawMessage(`{"files":["x"]}`)); err == nil {
		t.Error("CallToolHere ran attach_files")
	}
}
