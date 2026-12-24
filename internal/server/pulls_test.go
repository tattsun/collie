package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// Over the API too, the failed checks aren't sent to a session that waits
// for its owner: a message would decline what it asks.
func TestSendFailedChecksOfAWaitingSession(t *testing.T) {
	s := newTestServer(t, Options{})
	s.m.Store().PutProject(model.Project{ID: "p", Name: "app", Path: t.TempDir(), OwnerUser: s.owner, Runtime: "container"})
	send := func(status string) string {
		t.Helper()
		s.m.Store().PutSession(model.Session{ID: "s", ProjectID: "p", Owner: s.owner, Agent: "claude", Cwd: t.TempDir(), Status: status})
		secret, err := s.users.NewSession(s.owner, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		w := s.do("POST", "/api/sessions/s/pr/send-failed", "", cookie(sessionCookie, secret))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if got := send(model.StatusWaiting); !strings.Contains(got, "waits for your approval or answer") {
		t.Errorf("while it waits: %s", got)
	}
	if got := send(model.StatusIdle); !strings.Contains(got, "no open pull request") {
		t.Errorf("otherwise: %s", got)
	}
}
