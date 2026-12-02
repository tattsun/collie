package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
)

// What admins hear about the server (package ops): alerts show as a
// banner until an admin dismisses them, and go to admins' devices as push
// notifications; every event is also logged.

// maxAlerts bounds the alerts kept for the banner.
const maxAlerts = 20

type alerts struct {
	mu   sync.Mutex
	list []ops.Event // newest last, not dismissed
}

func (a *alerts) add(e ops.Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.list {
		if x.ID == e.ID {
			return
		}
	}
	a.list = append(a.list, e)
	if len(a.list) > maxAlerts {
		a.list = append([]ops.Event(nil), a.list[len(a.list)-maxAlerts:]...)
	}
}

// dismiss removes an alert ("all": every one).
func (a *alerts) dismiss(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id == "all" {
		a.list = nil
		return
	}
	for i, x := range a.list {
		if x.ID == id {
			a.list = append(a.list[:i:i], a.list[i+1:]...)
			return
		}
	}
}

func (a *alerts) current() []ops.Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]ops.Event{}, a.list...)
}

// watchOps delivers ops events from now on, and the alerts raised before
// the server was there (while Collie was starting).
func (s *Server) watchOps() {
	for _, e := range ops.Default.Recent() {
		if e.Alert {
			s.deliver(e)
		}
	}
	ops.Subscribe(func(e ops.Event) {
		if e.Alert {
			go s.deliver(e)
		}
	})
}

// deliver shows an alert to admins: in the banner of open pages, and as a
// push to their devices where Collie isn't open.
func (s *Server) deliver(e ops.Event) {
	s.alerts.add(e)
	s.pushAlerts()
	ps := s.opt.Push
	if ps == nil {
		return
	}
	for _, u := range s.users.Users() {
		if !u.Admin || u.Disabled {
			continue
		}
		s.pushTo(u, push.Message{TTL: 24 * time.Hour, Urgency: "high", Topic: "ops-" + e.Kind}, func(lang string) []byte {
			return mustJSON(pushPayload{Status: "system", Kind: e.Kind, N: eventNumber(e), Lang: lang})
		})
	}
}

// eventNumber is the number a push about the event shows (a disk's use).
func eventNumber(e ops.Event) int {
	switch v := e.Attrs["pct"].(type) {
	case float64:
		return int(v + 0.5)
	case int:
		return v
	}
	return 0
}

// pushTo sends a push to every browser of the user's where Collie is not
// open in front of them; payload makes the message in a browser's
// language.
func (s *Server) pushTo(u auth.User, msg push.Message, payload func(lang string) []byte) {
	ps := s.opt.Push
	if ps == nil {
		return
	}
	for _, sub := range ps.ForUser(u.ID) {
		if sub.Session != "" && !s.opt.NoAuth && !s.users.SessionValid(sub.Session) {
			ps.Remove(sub.UserID, sub.Endpoint)
			continue
		}
		if s.m.Hub().Foreground(sub.UserID, sub.ID) {
			continue
		}
		m := msg
		m.Payload = payload(sub.Lang)
		go func(sub push.Subscription) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := ps.Send(ctx, sub, m); err != nil && !errors.Is(err, push.ErrGone) {
				log.Printf("web push: %v", err)
			}
		}(sub)
	}
}

// opsStatus is the server's state a user's page shows: for admins the
// alerts and the disks, for everyone whether the disk is too full to
// start anything.
func (s *Server) opsStatus(admin bool) map[string]any {
	out := map[string]any{"diskFull": s.opt.Disk.FullErr() != nil}
	if admin {
		out["alerts"] = s.alerts.current()
		if s.opt.Disk != nil {
			out["disks"] = s.opt.Disk.Last()
		}
	}
	return out
}

func (s *Server) pushAlerts() {
	s.m.Hub().Each(func(c *session.Client) {
		u, _ := s.users.User(c.UserID)
		c.Enqueue(mustJSON(map[string]any{"t": "ops", "ops": s.opsStatus(u.Admin)}))
	})
}

// watchDisk re-sends the server's state when a disk's level changes.
func (s *Server) watchDisk() {
	ops.Subscribe(func(e ops.Event) {
		switch e.Kind {
		case "disk.ok", "disk.warn", "disk.full":
			go s.pushAlerts()
		}
	})
}

func (s *Server) opsRoutes() {
	mx := s.mux
	mx.HandleFunc("POST /api/admin/alerts/{id}/dismiss", s.dismissAlert)
	mx.HandleFunc("GET /api/admin/storage", s.storage)
	mx.HandleFunc("POST /api/admin/storage/scan", s.storageScan)
	mx.HandleFunc("POST /api/admin/storage/leftovers/delete", s.deleteLeftover)
	mx.HandleFunc("GET /api/admin/settings", s.getSettings)
	mx.HandleFunc("PATCH /api/admin/settings", s.patchSettings)
}

func (s *Server) dismissAlert(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	s.alerts.dismiss(r.PathValue("id"))
	go s.pushAlerts()
	ok(w)
}

func (s *Server) storageView() map[string]any {
	rep, running := s.m.StorageReport()
	out := map[string]any{"running": running, "report": rep, "settings": s.settingsView()}
	if s.opt.Disk != nil {
		out["disks"] = s.opt.Disk.Check()
	}
	return out
}

func (s *Server) storage(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	writeJSON(w, s.storageView())
}

func (s *Server) storageScan(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	s.m.StartStorageScan()
	writeJSON(w, s.storageView())
}

func (s *Server) deleteLeftover(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		Path    string `json:"path"`
		Confirm string `json:"confirm"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.m.DeleteLeftover(actor(r), req.Path, req.Confirm); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, s.storageView())
}

// settingsView is what Admin → Storage shows of the settings, with the
// defaults filled in.
func (s *Server) settingsView() map[string]any {
	st := s.m.Store().Settings()
	return map[string]any{"keepScheduleRuns": st.ScheduleRunsKept(), "archiveDays": st.ArchiveDays,
		"defaultKeepScheduleRuns": model.DefaultKeepScheduleRuns}
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	writeJSON(w, s.settingsView())
}

// maxDays bounds day counts in the settings (about 10 years).
const maxDays = 3650

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		// KeepScheduleRuns: how many runs keep their sessions (0: all).
		KeepScheduleRuns *int `json:"keepScheduleRuns"`
		ArchiveDays      *int `json:"archiveDays"` // 0: never
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.KeepScheduleRuns != nil && (*req.KeepScheduleRuns < 0 || *req.KeepScheduleRuns > 1000) {
		httpError(w, http.StatusBadRequest, "keep between 1 and 1000 runs, or 0 for all of them")
		return
	}
	if req.ArchiveDays != nil && (*req.ArchiveDays < 0 || *req.ArchiveDays > maxDays) {
		httpError(w, http.StatusBadRequest, "give a number of days between 1 and 3650, or 0 for never")
		return
	}
	before := s.m.Store().Settings()
	after := s.m.Store().UpdateSettings(func(x *model.Settings) {
		if req.KeepScheduleRuns != nil {
			x.KeepScheduleRuns = *req.KeepScheduleRuns
			if x.KeepScheduleRuns == 0 {
				x.KeepScheduleRuns = -1 // all
			}
		}
		if req.ArchiveDays != nil {
			x.ArchiveDays = *req.ArchiveDays
		}
	})
	if after != before {
		ops.Emit(ops.Event{Kind: "settings.changed", Actor: current(r).ID,
			Attrs: map[string]any{"keepScheduleRuns": after.ScheduleRunsKept(), "archiveDays": after.ArchiveDays},
			Text:  "Changed the clean-up settings"})
	}
	writeJSON(w, s.settingsView())
}
