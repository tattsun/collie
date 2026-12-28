package session

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// handsOver is keptThere that also hands over what issues hold, and
// farCopies farProjects that hears of deleted issues.
type handsOver struct {
	keptThere
	asked int
}

func (h *handsOver) Attachment(uid string, s model.Session, ref string, w io.Writer) (string, string, error) {
	h.asked++
	id, name, path, err := h.keeper.IssueAttachmentElsewhere(uid, s, ref)
	if err != nil {
		return "", "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return id, name, err
}

type farCopies struct {
	farProjects
	deleted func(id string)
}

func (f *farCopies) IssueDeleted(x model.Issue) { f.deleted(x.ID) }

// The agent of a session elsewhere gets copies of what its issue holds, as
// one here does, but nothing of issues it may not read; the copies go with
// the issue.
func TestIssueAttachmentsElsewhere(t *testing.T) {
	keeper := issueSetup(t)
	runner, _ := newTestManager(t)
	runner.st.PutProject(model.Project{ID: "far", Name: "gpu-work", OwnerGroup: "team"})
	far := &farCopies{farProjects: farProjects{ps: []model.Project{{ID: "far", Name: "gpu-work", OwnerGroup: "team", Elsewhere: &model.Elsewhere{Name: "n1", Issues: true}}}},
		deleted: runner.RemoveIssueCopies}
	keeper.SetIssueProjects(far)
	there := &handsOver{keptThere: keptThere{keeper: keeper}}
	runner.SetIssuesElsewhere(there)
	alice := Actor{ID: "alice"}

	img, _ := keeper.SaveUploadBy("alice", pngBytes)
	f, err := keeper.SaveFileBy("alice", "spec.pdf", strings.NewReader("%PDF-1.4 spec"))
	if err != nil {
		t.Fatal(err)
	}
	desc := "![shot](/api/uploads/" + img + ")\n\n[spec.pdf](/api/files/" + f.ID + ")"
	x, err := keeper.CreateIssue(alice, IssueReq{ProjectID: ptr("far"), Title: ptr("train it"), Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	otherImg, _ := keeper.SaveUploadBy("alice", pngBytes)
	if _, err := keeper.CreateIssue(alice, IssueReq{ProjectID: ptr("api"), Title: ptr("not yours"), Description: ptr("![](/api/uploads/" + otherImg + ")")}); err != nil {
		t.Fatal(err)
	}

	s := model.Session{ID: "fs1aaaaaaa", ProjectID: "far", Owner: "alice", Issue: x.ID, Status: model.StatusIdle}
	runner.st.PutSession(s)
	tc := &toolConn{scope: toolScope{uid: "alice", project: "far"}, session: s.ID}
	text, err := runner.callAgentIssueTool(tc, "issue_get", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(runner.hostStageDir(s.ID), stagedIssues, x.ID)
	for _, want := range []string{filepath.Join(stage, img), filepath.Join(stage, f.ID, "spec.pdf"), "copies Collie saved"} {
		if !strings.Contains(text, want) {
			t.Errorf("issue_get there lacks %q:\n%s", want, text)
		}
	}
	if b, err := os.ReadFile(filepath.Join(stage, f.ID, "spec.pdf")); err != nil || string(b) != "%PDF-1.4 spec" {
		t.Fatalf("the agent's copy: %q %v", b, err)
	}
	// Read again: the copies are there already.
	asked := there.asked
	if again, _ := runner.callAgentIssueTool(tc, "issue_get", []byte(`{}`)); again != text || there.asked != asked {
		t.Fatalf("read again: asked %d more\n%s", there.asked-asked, again)
	}

	// Nothing of another project's issue, nor for another's session.
	if _, _, _, err := keeper.IssueAttachmentElsewhere("alice", s, "/api/uploads/"+otherImg); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another project's image: %v", err)
	}
	if _, _, _, err := keeper.IssueAttachmentElsewhere("carol", model.Session{ID: "c", ProjectID: "far", Owner: "carol"}, "/api/uploads/"+img); err == nil {
		t.Fatal("carol, who doesn't see the project, got its image")
	}

	// Deleted there: the copies here go.
	if err := keeper.DeleteIssue(alice, x.ID); err != nil {
		t.Fatal(err)
	}
	if pathExists(stage) {
		t.Fatal("the agent's copies outlived the issue")
	}
}

// Copies from earlier reads are looked for in the agent's own home only.
func TestStagedBefore(t *testing.T) {
	root := t.TempDir()
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const img, file, linked = "0123456789abcdef.png", "0123456789abcdef", "fedcba9876543210"
	home, elsewhere := filepath.Join(root, "home"), filepath.Join(root, "elsewhere")
	stage := filepath.Join(home, stageDir, stagedIssues)
	write(filepath.Join(stage, "i1", img))
	write(filepath.Join(stage, "i2", file, "brief.pdf"))
	write(filepath.Join(elsewhere, "notes.txt"))
	if err := os.Symlink(elsewhere, filepath.Join(stage, "i1", linked)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stage, "i3", linked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere, "notes.txt"), filepath.Join(stage, "i3", linked, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		r    attachRef
		want string
	}{
		{attachRef{id: img}, stagedIssues + "/i1/" + img},
		{attachRef{id: file, file: true}, stagedIssues + "/i2/" + file + "/brief.pdf"},
		{attachRef{id: linked, file: true}, ""},
		{attachRef{id: linked}, ""},
	} {
		if got, ok := stagedBefore(home, stageDir, c.r); got != c.want || ok != (c.want != "") {
			t.Errorf("home, %+v: %q %v, want %q", c.r, got, ok, c.want)
		}
		if got, _ := stagedBefore(filepath.Join(home, stageDir), ".", c.r); got != c.want {
			t.Errorf("the stage folder, %+v: %q, want %q", c.r, got, c.want)
		}
	}
	// The stage folder itself.
	moved := filepath.Join(root, "moved")
	if err := os.Rename(filepath.Join(home, stageDir), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, filepath.Join(home, stageDir)); err != nil {
		t.Fatal(err)
	}
	if got, ok := stagedBefore(home, stageDir, attachRef{id: img}); ok {
		t.Errorf("found %q outside the home", got)
	}
}
