package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tattsun/collie/internal/model"
)

// The desktop app asks whether to keep the machine awake: yes while an
// agent works on a turn, not while it waits for the user. Only the desktop
// app's Collie answers, and only to someone signed in.
func TestDesktopAwake(t *testing.T) {
	tok := header("Authorization", "Bearer the-setup-token")
	s := newTestServer(t, Options{Desktop: true})
	awake := func() bool {
		t.Helper()
		w := s.do("GET", "/api/desktop/awake", "", tok)
		var got struct {
			Awake *bool `json:"awake"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil || got.Awake == nil {
			t.Fatalf("GET /api/desktop/awake: %d %s (%v)", w.Code, w.Body, err)
		}
		return *got.Awake
	}
	if awake() {
		t.Error("awake with no sessions")
	}
	st := s.m.Store()
	st.PutSession(model.Session{ID: "s1", ProjectID: "p1", Owner: s.owner, Status: model.StatusWaiting})
	if awake() {
		t.Error("awake while the only session waits for the user")
	}
	st.UpdateSession("s1", func(x *model.Session) { x.Status = model.StatusRunning })
	if !awake() {
		t.Error("not awake while an agent works")
	}
	if w := s.do("GET", "/api/desktop/awake", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("without the token: %d, want 401", w.Code)
	}
	if w := newTestServer(t, Options{}).do("GET", "/api/desktop/awake", "", tok); w.Code != http.StatusNotFound {
		t.Errorf("Collie on a server: %d, want 404", w.Code)
	}
}
