package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/update"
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

// opsWatch holds the server's subscriptions to package ops's events
// (whose bus is the process's), until unwatchOps.
type opsWatch struct {
	mu     sync.Mutex
	closed bool
	unsub  []func()
	busy   sync.WaitGroup
}

// onOps calls fn with every ops event from now on, while the server
// watches them.
func (s *Server) onOps(fn func(ops.Event)) {
	u := ops.Subscribe(func(e ops.Event) { s.whileWatching(func() { fn(e) }) })
	s.ow.mu.Lock()
	s.ow.unsub = append(s.ow.unsub, u)
	s.ow.mu.Unlock()
}

// whileWatching runs f, unless the server no longer watches ops events;
// unwatchOps waits for it to end.
func (s *Server) whileWatching(f func()) {
	s.ow.mu.Lock()
	if s.ow.closed {
		s.ow.mu.Unlock()
		return
	}
	s.ow.busy.Add(1)
	s.ow.mu.Unlock()
	defer s.ow.busy.Done()
	f()
}

// unwatchOps ends the server's subscriptions to ops events, and waits for
// what they are still doing (an entry in the audit log, an alert's
// delivery). A test's server stops watching when its test ends: the bus
// is the whole test binary's, and its events would otherwise go on into
// that test's folder, after it was deleted.
func (s *Server) unwatchOps() {
	s.ow.mu.Lock()
	s.ow.closed = true
	unsub := s.ow.unsub
	s.ow.unsub = nil
	s.ow.mu.Unlock()
	for _, u := range unsub {
		u()
	}
	s.ow.busy.Wait()
}

// watchOps delivers ops events from now on, and the alerts raised before
// the server was there (while Collie was starting).
func (s *Server) watchOps() {
	for _, e := range ops.Default.Recent() {
		if e.Alert {
			s.deliver(e)
		}
	}
	s.onOps(func(e ops.Event) {
		if e.Alert {
			go s.whileWatching(func() { s.deliver(e) })
		}
	})
}

// deliver shows an alert to admins: in the banner of open pages, and as a
// push to their devices where Collie isn't open, unless they are using
// Collie (the banner tells them; see pushAway).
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
		s.pushAway(u, push.Message{TTL: 24 * time.Hour, Urgency: "high", Topic: "ops-" + e.Kind}, func(lang string) []byte {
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

// pushAway is pushTo for news an open page shows in its banner: nothing
// goes out while the user is using Collie on some device (see
// notifySession), as the banner there tells them.
//
// Pushes about the security of the user's account (pushUser) never hold
// back like this: whoever is using Collie under their account may be the
// person those warn about.
func (s *Server) pushAway(u auth.User, msg push.Message, payload func(lang string) []byte) {
	if s.m.Hub().Presence(u.ID).Active {
		return
	}
	s.pushTo(u, msg, payload)
}

// restartInfo is what everyone is told of a coming restart for an
// update: its phase (scheduled: at a set time; restarting: now) and, when
// scheduled, the time (nil: none coming).
func (s *Server) restartInfo() map[string]any {
	up := s.opt.Updater
	if up == nil {
		return nil
	}
	st := up.Status()
	switch st.Phase {
	case update.PhaseScheduled:
		return map[string]any{"phase": st.Phase, "at": st.RestartAt, "version": st.Latest}
	case update.PhaseRestarting:
		return map[string]any{"phase": st.Phase, "version": st.Latest}
	}
	return nil
}

// announceRestart tells everyone, on open pages and with a push, when
// Collie restarts for an update an admin scheduled; and shows them the
// restart itself.
func (s *Server) announceRestart() {
	info := s.restartInfo()
	key := ""
	if info != nil {
		key = fmt.Sprint(info["phase"], info["at"])
	}
	s.restartMu.Lock()
	changed := key != s.restartSeen
	s.restartSeen = key
	s.restartMu.Unlock()
	if !changed {
		return
	}
	s.pushAlerts()
	if info == nil || info["phase"] != update.PhaseScheduled {
		return
	}
	at, _ := info["at"].(int64)
	mins := max(1, int((time.Until(time.UnixMilli(at))+30*time.Second)/time.Minute))
	ops.Emit(ops.Event{Kind: "update.scheduled", Attrs: map[string]any{"at": at, "version": info["version"]},
		Text: fmt.Sprintf("Collie restarts for an update in %d minutes", mins)})
	for _, u := range s.users.Users() {
		if u.Disabled {
			continue
		}
		s.pushAway(u, push.Message{TTL: 10 * time.Minute, Urgency: "high", Topic: "collie-restart"}, func(lang string) []byte {
			return mustJSON(pushPayload{Status: "system", Kind: "update.scheduled", N: mins, Lang: lang})
		})
	}
}

// opsStatus is the server's state a user's page shows: for admins the
// alerts and the disks, for everyone whether the disk is too full to
// start anything and a coming restart.
func (s *Server) opsStatus(admin bool) map[string]any {
	out := map[string]any{"diskFull": s.opt.Disk.FullErr() != nil}
	if r := s.restartInfo(); r != nil {
		out["restart"] = r
	}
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
	s.onOps(func(e ops.Event) {
		switch e.Kind {
		case "disk.ok", "disk.warn", "disk.full":
			go s.whileWatching(s.pushAlerts)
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

// settingsView is what admins see of the server's settings in Settings, with
// the defaults filled in.
func (s *Server) settingsView() map[string]any {
	v := settingsOf(s.m.Store().Settings())
	v["defaultKeepScheduleRuns"], v["adminGroups"] = model.DefaultKeepScheduleRuns, s.users.Settings().AdminGroups
	if sb := s.containerLimits(); sb != nil {
		// What an empty field means, and what the fields can't go beyond.
		mem, cpus := sb.Machine()
		v["serverLimits"] = sb.ServerLimits()
		v["machine"] = map[string]any{"memory": mem, "cpus": cpus}
	}
	return v
}

// settingsOf is what st says, by the names a change of them has.
func settingsOf(st model.Settings) map[string]any {
	return map[string]any{"keepScheduleRuns": st.ScheduleRunsKept(), "archiveDays": st.ArchiveDays, "maxContainers": st.MaxContainers,
		"room": st.RoomOn(), "metricsPublic": st.MetricsPublic, "name": st.Name,
		"containerMemory": st.ContainerMemory, "containerCpus": st.ContainerCPUs, "containerPids": st.ContainerPids}
}

// isAsWas says whether everything in was, which a page showed, is still so
// in now.
func isAsWas(was, now map[string]any) bool {
	for k, v := range was {
		a, _ := json.Marshal(v)
		if b, _ := json.Marshal(now[k]); !bytes.Equal(a, b) {
			return false
		}
	}
	return true
}

// containerLimits is the sandbox whose default limits admins set, or nil
// where there are no containers (the desktop app).
func (s *Server) containerLimits() *sandbox.Manager {
	if s.opt.Desktop {
		return nil
	}
	return s.m.Sandbox()
}

// limitsReq is what a settings change asks of the default limits of
// containers ("", 0: the server's).
type limitsReq struct {
	Memory *string `json:"containerMemory"`
	CPUs   *string `json:"containerCpus"`
	Pids   *int    `json:"containerPids"`
}

func (l *limitsReq) any() bool { return l.Memory != nil || l.CPUs != nil || l.Pids != nil }

// check trims the fields and says what is wrong with them, of those given.
func (l *limitsReq) check(sb *sandbox.Manager) error {
	if !l.any() {
		return nil
	}
	if sb == nil {
		return errors.New("this Collie has no containers")
	}
	var want sandbox.Limits
	for _, f := range []struct {
		v   *string
		out *string
	}{{l.Memory, &want.Memory}, {l.CPUs, &want.CPUs}} {
		if f.v != nil {
			*f.v = strings.TrimSpace(*f.v)
			*f.out = *f.v
		}
	}
	if l.Pids != nil {
		want.Pids = *l.Pids
	}
	return sb.CheckDefaultLimits(want)
}

// apply puts the change in x.
func (l *limitsReq) apply(x *model.Settings) {
	if l.Memory != nil {
		x.ContainerMemory = *l.Memory
	}
	if l.CPUs != nil {
		x.ContainerCPUs = *l.CPUs
	}
	if l.Pids != nil {
		x.ContainerPids = *l.Pids
	}
}

// limitsChange is what the default limits' change was, for the audit log
// (nil if none): the fields changed, and each one's value and what it was
// ("", 0: the server's).
func limitsChange(before, after model.Settings) map[string]any {
	d := map[string]any{}
	var changed []string
	if before.ContainerMemory != after.ContainerMemory {
		changed = append(changed, "memory")
		d["memory"], d["memoryWas"] = after.ContainerMemory, before.ContainerMemory
	}
	if before.ContainerCPUs != after.ContainerCPUs {
		changed = append(changed, "cpus")
		d["cpus"], d["cpusWas"] = after.ContainerCPUs, before.ContainerCPUs
	}
	if before.ContainerPids != after.ContainerPids {
		changed = append(changed, "pids")
		d["pids"], d["pidsWas"] = after.ContainerPids, before.ContainerPids
	}
	if len(changed) == 0 {
		return nil
	}
	d["containerLimits"] = changed
	return d
}

// withoutLimits is st without the default limits of containers, whose
// changes the audit log has in entries of their own.
func withoutLimits(st model.Settings) model.Settings {
	st.ContainerMemory, st.ContainerCPUs, st.ContainerPids = "", "", 0
	return st
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	writeJSON(w, s.settingsView())
}

// maxDays bounds day counts in the settings (about 10 years).
const maxDays = 3650

// maxNameLen bounds the server's name, in characters: it has to fit a
// browser tab and the list's header.
const maxNameLen = 40

// serverName is the name an admin gave the server, trimmed, or why it
// can't be one.
func serverName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxNameLen {
		return "", fmt.Errorf("keep the server's name to %d characters", maxNameLen)
	}
	if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", errors.New("the server's name can't have line breaks or control characters")
	}
	return s, nil
}

var errSettingsChanged = errors.New("this was changed on another device meanwhile")

func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		// KeepScheduleRuns: how many runs keep their sessions (0: all).
		KeepScheduleRuns *int `json:"keepScheduleRuns"`
		ArchiveDays      *int `json:"archiveDays"` // 0: never
		// MaxContainers: running project containers per person (0: no limit).
		MaxContainers *int `json:"maxContainers"`
		// AdminGroups: only admins can create groups.
		AdminGroups *bool `json:"adminGroups"`
		// Room: the room shows for those who haven't chosen (the default),
		// or not.
		Room *bool `json:"room"`
		// MetricsPublic: everyone sees the server's metrics, or only
		// admins (the default).
		MetricsPublic *bool `json:"metricsPublic"`
		// Name: what the web UI calls the server ("": Collie).
		Name *string `json:"name"`
		// The default limits of project containers.
		limitsReq
		// Was, if given, is what some of these were on the page: with
		// something else there by now, nothing is changed.
		Was map[string]any `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := req.limitsReq.check(s.containerLimits()); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name != nil {
		n, err := serverName(*req.Name)
		if err != nil {
			httpError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.Name = &n
	}
	if req.KeepScheduleRuns != nil && (*req.KeepScheduleRuns < 0 || *req.KeepScheduleRuns > 1000) {
		httpError(w, http.StatusBadRequest, "keep between 1 and 1000 runs, or 0 for all of them")
		return
	}
	if req.ArchiveDays != nil && (*req.ArchiveDays < 0 || *req.ArchiveDays > maxDays) {
		httpError(w, http.StatusBadRequest, "give a number of days between 1 and 3650, or 0 for never")
		return
	}
	if req.MaxContainers != nil && (*req.MaxContainers < 0 || *req.MaxContainers > 100) {
		httpError(w, http.StatusBadRequest, "allow between 1 and 100 containers per person, or 0 for no limit")
		return
	}
	changed := false
	before := s.m.Store().Settings()
	after := s.m.Store().UpdateSettings(func(x *model.Settings) {
		if changed = !isAsWas(req.Was, settingsOf(*x)); changed {
			return
		}
		if req.KeepScheduleRuns != nil {
			x.KeepScheduleRuns = *req.KeepScheduleRuns
			if x.KeepScheduleRuns == 0 {
				x.KeepScheduleRuns = -1 // all
			}
		}
		if req.ArchiveDays != nil {
			x.ArchiveDays = *req.ArchiveDays
		}
		if req.MaxContainers != nil {
			x.MaxContainers = *req.MaxContainers
		}
		if req.Room != nil {
			x.NoRoom = !*req.Room
		}
		if req.MetricsPublic != nil {
			x.MetricsPublic = *req.MetricsPublic
		}
		if req.Name != nil {
			x.Name = *req.Name
		}
		req.limitsReq.apply(x)
	})
	if changed {
		changedSince(w, errSettingsChanged, s.settingsView())
		return
	}
	if d := limitsChange(before, after); d != nil {
		// Each container applies them at its next restart, as a
		// project's own limits.
		s.m.ContainerLimitsChanged()
		s.record(r, audit.Entry{Action: audit.SettingsServer, Scope: audit.ScopeSystem, Detail: d})
	}
	if after.RoomOn() != before.RoomOn() {
		// Open pages show it (or stop) at once.
		s.m.Hub().Broadcast(map[string]any{"t": "roomDefault", "on": after.RoomOn()})
	}
	if after.MetricsPublic != before.MetricsPublic {
		s.m.Hub().Broadcast(map[string]any{"t": "metricsPublic", "on": after.MetricsPublic})
	}
	if after.Name != before.Name {
		s.m.Hub().Broadcast(map[string]any{"t": "serverName", "name": after.Name})
	}
	if req.AdminGroups != nil && *req.AdminGroups != s.users.Settings().AdminGroups {
		if _, err := s.users.SetSettings(func(st *auth.Settings) { st.AdminGroups = *req.AdminGroups }); err != nil {
			fail(w, err)
			return
		}
		s.record(r, audit.Entry{Action: audit.SettingsServer, Scope: audit.ScopeSystem, Detail: map[string]any{"adminGroups": *req.AdminGroups}})
	}
	if withoutLimits(after) != withoutLimits(before) {
		ops.Emit(ops.Event{Kind: "settings.changed", Actor: current(r).ID,
			Attrs: map[string]any{"keepScheduleRuns": after.ScheduleRunsKept(), "archiveDays": after.ArchiveDays, "maxContainers": after.MaxContainers, "room": after.RoomOn(),
				"metricsPublic": after.MetricsPublic, "name": after.Name},
			Text: "Changed the server settings"})
	}
	writeJSON(w, s.settingsView())
}
