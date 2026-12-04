package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/ops"
)

// Alerts reach admins' pages (members see only whether the disk is too
// full to start anything), and an admin dismisses them for everyone.
func TestAlertsAndSettingsAreForAdmins(t *testing.T) {
	s := newTestServer(t, Options{})
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	admin, member := signIn(s.owner), signIn(bob.ID)
	e := ops.Emit(ops.Event{Kind: "test.alert", Level: ops.Error, Alert: true, Text: "something broke"})
	alertsOf := func(as reqOpt) []ops.Event {
		t.Helper()
		var st struct {
			Ops struct {
				Alerts   []ops.Event `json:"alerts"`
				DiskFull bool        `json:"diskFull"`
			} `json:"ops"`
		}
		w := s.do("GET", "/api/state", "", as)
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st.Ops.Alerts
	}
	var found bool
	for deadline := time.Now().Add(5 * time.Second); !found && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for _, a := range alertsOf(admin) {
			found = found || a.ID == e.ID
		}
	}
	if !found {
		t.Fatal("the admin doesn't see the alert")
	}
	if a := alertsOf(member); len(a) != 0 {
		t.Fatalf("a member sees alerts: %+v", a)
	}
	if w := s.do("POST", "/api/admin/alerts/"+e.ID+"/dismiss", "", member); w.Code != http.StatusForbidden {
		t.Fatalf("member dismissed: %d", w.Code)
	}
	if w := s.do("POST", "/api/admin/alerts/"+e.ID+"/dismiss", "", admin); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}
	for _, a := range alertsOf(admin) {
		if a.ID == e.ID {
			t.Fatal("still shown after dismissing")
		}
	}

	if w := s.do("GET", "/api/admin/storage", "", member); w.Code != http.StatusForbidden {
		t.Fatalf("member storage: %d", w.Code)
	}
	w := s.do("PATCH", "/api/admin/settings", `{"keepScheduleRuns":0,"archiveDays":30}`, admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"archiveDays":30`) || !strings.Contains(w.Body.String(), `"keepScheduleRuns":0`) {
		t.Fatalf("settings: %d %s", w.Code, w.Body.String())
	}
	if st := s.m.Store().Settings(); st.ScheduleRunsKept() != 0 || st.ArchiveDays != 30 {
		t.Fatalf("stored %+v", st)
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"archiveDays":-1}`, admin); w.Code != http.StatusBadRequest {
		t.Fatalf("negative days: %d", w.Code)
	}
	// The room for everyone: on by default; only admins turn it off, and
	// pages learn it.
	state := func() any {
		u, _ := s.users.User(bob.ID)
		return s.stateFor(u, false)["roomDefault"]
	}
	if state() != true {
		t.Fatal("the room isn't on by default")
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"room":false}`, member); w.Code != http.StatusForbidden {
		t.Fatalf("member turned the room off: %d", w.Code)
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"room":false}`, admin); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"room":false`) {
		t.Fatalf("room: %d %s", w.Code, w.Body.String())
	}
	if st := s.m.Store().Settings(); st.RoomOn() || st.ArchiveDays != 30 {
		t.Fatalf("stored %+v", st)
	}
	if state() != false {
		t.Fatal("the page's state doesn't say the room is off")
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"room":true}`, admin); w.Code != http.StatusOK || state() != true {
		t.Fatalf("room back on: %d %s", w.Code, w.Body.String())
	}
	w = s.do("GET", "/api/admin/storage", "", admin)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"running"`) {
		t.Fatalf("storage: %d %s", w.Code, w.Body.String())
	}
}

// /healthz answers without sign-in, and only "ok" or "not ok".
func TestHealthz(t *testing.T) {
	s := newTestServer(t, Options{})
	fresh := func() {
		s.health.mu.Lock()
		s.health.at = time.Time{}
		s.health.mu.Unlock()
	}
	fresh()
	w := s.do("GET", "/healthz", "")
	if w.Code != http.StatusOK || w.Body.String() != "ok\n" {
		t.Fatalf("healthy: %d %q", w.Code, w.Body.String())
	}
	ops.RegisterCheck("test-broken", func(context.Context) error { return errors.New("secret detail") })
	defer ops.RegisterCheck("test-broken", nil)
	fresh()
	w = s.do("GET", "/healthz", "")
	if w.Code != http.StatusServiceUnavailable || w.Body.String() != "not ok\n" || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("broken: %d %q", w.Code, w.Body.String())
	}
}
