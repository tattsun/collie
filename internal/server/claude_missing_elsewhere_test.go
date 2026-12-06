package server

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/session"
)

// Projects shown from another server whose agents there would find no way
// to reach Claude are listed with this server's (also without containers
// here), and a user's pages hear again when that changes.
func TestClaudeMissingElsewhere(t *testing.T) {
	var s *testServer
	missing := []string{"p-far"}
	s = newTestServer(t, Options{ClaudeMissingElsewhere: func(uid string) []string {
		if uid != s.owner {
			return nil
		}
		return slices.Clone(missing)
	}})
	token := header("Authorization", "Bearer the-setup-token")
	var st struct{ ClaudeMissing []string }
	if w := s.do("GET", "/api/state", "", token); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
		t.Fatalf("state: %d", w.Code)
	}
	if !slices.Equal(st.ClaudeMissing, []string{"p-far"}) {
		t.Fatalf("in the state %v", st.ClaudeMissing)
	}

	mine := session.NewClient(s.owner, "", func() {})
	theirs := session.NewClient("someone-else", "", func() {})
	s.m.Hub().Add(mine)
	s.m.Hub().Add(theirs)
	defer s.m.Hub().Remove(mine)
	defer s.m.Hub().Remove(theirs)

	missing = nil
	s.PushClaudeMissing(s.owner)
	select {
	case b := <-mine.Send:
		var m struct {
			T        string
			Projects []string
		}
		if json.Unmarshal(b, &m) != nil || m.T != "claudeMissing" || len(m.Projects) != 0 {
			t.Fatalf("sent %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing sent")
	}
	select {
	case b := <-theirs.Send:
		t.Fatalf("someone else got %s", b)
	default:
	}
}
