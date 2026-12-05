package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde\x00\x00\x00\x0cIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

func TestAttachRefs(t *testing.T) {
	img := strings.Repeat("a", 32) + ".png"
	file := strings.Repeat("b", 32)
	text := "see ![shot](/api/uploads/" + img + ") and [spec.pdf](/api/files/" + file + ") and again ![](/api/uploads/" + img + ")" +
		" but not /api/files/" + img + " nor /api/uploads/" + file + " nor /api/uploads/" + img + "x"
	got := attachRefs(text)
	if len(got) != 2 || got[0] != (attachRef{id: img}) || got[1] != (attachRef{file: true, id: file}) {
		t.Fatalf("refs: %+v", got)
	}
}

func TestIssueAttachments(t *testing.T) {
	m := issueSetup(t)
	alice, bob := Actor{ID: "alice"}, Actor{ID: "bob"}
	img, err := m.SaveUploadBy("alice", pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	f, err := m.SaveFileBy("alice", "spec.pdf", strings.NewReader("%PDF-1.4 spec"))
	if err != nil {
		t.Fatal(err)
	}
	desc := "The button is cut off:\n\n![shot](/api/uploads/" + img + ")\n\nSpec: [spec.pdf](/api/files/" + f.ID + ")"
	// Bob can't use what alice uploaded and hasn't used.
	if _, err := m.CreateIssue(bob, IssueReq{ProjectID: ptr("api"), Title: ptr("x"), Description: &desc}); !errors.Is(err, errAttachTaken) {
		t.Fatalf("bob used alice's upload: %v", err)
	}
	if m.UploadVisible("bob", img) || m.FileVisible("bob", f.ID) {
		t.Fatal("bob sees alice's unused upload")
	}
	x, err := m.CreateIssue(alice, IssueReq{ProjectID: ptr("api"), Title: ptr("Cut-off button"), Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	// The issue's now: whoever sees the issue sees them, nobody else.
	if !m.UploadVisible("bob", img) || !m.FileVisible("bob", f.ID) {
		t.Fatal("bob doesn't see the issue's attachments")
	}
	if m.UploadVisible("carol", img) || m.FileVisible("carol", f.ID) {
		t.Fatal("carol sees the issue's attachments")
	}
	// Not sendable in a session: they are the issue's.
	if err := m.claimSent("s9", []string{img}, nil); err == nil {
		t.Fatal("an issue's image was claimed by a session")
	}
	// A comment with an image of bob's own.
	img2, _ := m.SaveUploadBy("bob", pngBytes)
	if _, err := m.PatchIssue(bob, x.ID, IssueReq{Comment: ptr("Also on phones: ![](/api/uploads/" + img2 + ")")}); err != nil {
		t.Fatal(err)
	}
	if !m.UploadVisible("alice", img2) {
		t.Fatal("alice doesn't see the image in bob's comment")
	}
	// Editing the description later, with the same images, still works,
	// and so does a link to something gone.
	gone := strings.Repeat("c", 32) + ".png"
	if _, err := m.PatchIssue(alice, x.ID, IssueReq{Description: ptr(desc + "\n\nold: ![](/api/uploads/" + gone + ")")}); err != nil {
		t.Fatal(err)
	}

	// The agent of a session on the issue gets copies, with their paths.
	m.st.PutSession(model.Session{ID: "s1", ProjectID: "api", Owner: "alice", Issue: x.ID})
	tc := &toolConn{scope: toolScope{uid: "alice", project: "api"}, session: "s1"}
	text, err := m.callAgentIssueTool(tc, "issue_get", []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(m.hostStageDir("s1"), stagedIssues, x.ID)
	for _, want := range []string{filepath.Join(stage, img), filepath.Join(stage, f.ID, "spec.pdf"), filepath.Join(stage, img2), "/api/uploads/" + gone, "copies Collie saved"} {
		if !strings.Contains(text, want) {
			t.Errorf("issue_get lacks %q:\n%s", want, text)
		}
	}
	if b, err := os.ReadFile(filepath.Join(stage, f.ID, "spec.pdf")); err != nil || string(b) != "%PDF-1.4 spec" {
		t.Fatalf("the agent's copy: %q %v", b, err)
	}
	if strings.Contains(text, "/api/uploads/"+img) {
		t.Errorf("issue_get still has the URL:\n%s", text)
	}

	// Kept by the sweep while the issue is there; deleted with it, copies too.
	m.sweepAttachments()
	if !m.UploadVisible("bob", img) {
		t.Fatal("swept while the issue is there")
	}
	if err := m.DeleteIssue(alice, x.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := m.UploadPath(img); pathExists(p) {
		t.Fatal("the image outlived its issue")
	}
	if p, _ := m.UploadPath(img2); pathExists(p) {
		t.Fatal("the comment's image outlived its issue")
	}
	if pathExists(filepath.Join(m.st.FilesDir(), f.ID)) || pathExists(stage) {
		t.Fatal("the file or the agent's copies outlived the issue")
	}
}

func TestIssueAttachmentsSweptWithIssue(t *testing.T) {
	m := issueSetup(t)
	alice := Actor{ID: "alice"}
	img, _ := m.SaveUploadBy("alice", pngBytes)
	x, err := m.CreateIssue(alice, IssueReq{ProjectID: ptr("api"), Title: ptr("x"), Description: ptr("![](/api/uploads/" + img + ")")})
	if err != nil {
		t.Fatal(err)
	}
	// Taken out of the description: kept until the issue goes, then swept.
	if _, err := m.PatchIssue(alice, x.ID, IssueReq{Description: ptr("no image")}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteIssue(alice, x.ID); err != nil {
		t.Fatal(err)
	}
	p, _ := m.UploadPath(img)
	if !pathExists(p) {
		t.Fatal("deleted at once though the issue no longer showed it")
	}
	m.sweepAttachments()
	if pathExists(p) {
		t.Fatal("not swept after its issue was deleted")
	}
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
