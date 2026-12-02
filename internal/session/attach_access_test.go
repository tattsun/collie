package session

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Uploads and attached files are fetched only by those who can see the
// session that holds them; before they are sent, only by whoever uploaded
// them. Their random names are no key.
func TestAttachmentsOnlyForThoseWhoSeeThem(t *testing.T) {
	m := newHomeTestManager(t)
	access := fakeAccess{"team": {"alice": "owner", "bob": "member"}}
	m.SetAccess(access)
	work := t.TempDir()
	m.st.PutProject(model.Project{ID: "pt", Name: "team", Path: work, OwnerGroup: "team"})
	m.st.PutProject(model.Project{ID: "pa", Name: "mine", Path: t.TempDir(), OwnerUser: "alice"})
	m.st.PutSession(model.Session{ID: "shared", ProjectID: "pt", Owner: "alice", Shared: true})
	m.st.PutSession(model.Session{ID: "private", ProjectID: "pt", Owner: "alice"})
	m.st.PutSession(model.Session{ID: "personal", ProjectID: "pa", Owner: "alice"})

	img, err := m.SaveUploadBy("alice", tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	f, err := m.SaveFileBy("alice", "brief.pdf", strings.NewReader("%PDF-1.7"))
	if err != nil {
		t.Fatal(err)
	}
	// Not sent yet: only alice.
	if !m.UploadVisible("alice", img) || !m.FileVisible("alice", f.ID) {
		t.Fatal("the uploader can't fetch her own upload")
	}
	if m.UploadVisible("bob", img) || m.FileVisible("bob", f.ID) || m.UploadVisible("", img) {
		t.Fatal("someone else fetched an unsent upload")
	}
	// Nobody else can send it, either (they'd see it in their session).
	if err := m.ownUnsent("bob", []string{img}, nil); !errors.Is(err, errImageTaken) {
		t.Fatalf("bob sent alice's unsent image: %v", err)
	}
	if err := m.ownUnsent("bob", nil, []model.File{f}); !errors.Is(err, errFileTaken) {
		t.Fatalf("bob sent alice's unsent file: %v", err)
	}
	if err := m.ownUnsent("alice", []string{img}, []model.File{f}); err != nil {
		t.Fatalf("alice can't send her own: %v", err)
	}

	cases := []struct {
		sid       string
		bobSeesIt bool
	}{{"private", false}, {"personal", false}, {"shared", true}}
	for _, c := range cases {
		img, _ := m.SaveUploadBy("alice", tinyPNG)
		f, _ := m.SaveFileBy("alice", "brief.pdf", strings.NewReader("%PDF-1.7"))
		if err := m.claimSent(c.sid, []string{img}, []model.File{f}); err != nil {
			t.Fatal(err)
		}
		if !m.UploadVisible("alice", img) || !m.FileVisible("alice", f.ID) {
			t.Errorf("%s: alice can't fetch what she sent", c.sid)
		}
		if m.UploadVisible("bob", img) != c.bobSeesIt || m.FileVisible("bob", f.ID) != c.bobSeesIt {
			t.Errorf("%s: bob fetches it: %v, want %v", c.sid, m.UploadVisible("bob", img), c.bobSeesIt)
		}
		if m.UploadVisible("carol", img) || m.FileVisible("carol", f.ID) {
			t.Errorf("%s: an outsider fetched it", c.sid)
		}
		if c.bobSeesIt {
			// Removed from the group: gone for him.
			delete(access["team"], "bob")
			if m.UploadVisible("bob", img) || m.FileVisible("bob", f.ID) {
				t.Errorf("%s: a removed member still fetches it", c.sid)
			}
			access["team"]["bob"] = "member"
		}
	}

	// What an agent showed (show_media, screenshots) is its session's.
	shot := m.blob("private", tinyPNG)
	if !m.UploadVisible("alice", shot) || m.UploadVisible("bob", shot) {
		t.Error("an agent's image in alice's own session")
	}
	// An upload from before owners were kept, never sent: nobody.
	old, _ := m.SaveUpload(tinyPNG)
	if m.UploadVisible("alice", old) {
		t.Error("an ownerless unsent upload")
	}
	// The owner's note goes with the upload.
	p, _ := m.UploadPath(img)
	m.removeUpload(img)
	if _, err := os.Stat(p + ownerExt); !os.IsNotExist(err) {
		t.Errorf("owner file left behind: %v", err)
	}
}
