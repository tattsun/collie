package server

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/push"
)

// Web Push: browsers register here to hear about the user's sessions while
// Collie is closed (internal/push sends, web/public/sw.js shows them).

func (s *Server) pushRoutes() {
	mx := s.mux
	mx.HandleFunc("GET /api/push", s.pushInfo)
	mx.HandleFunc("POST /api/push/subscriptions", s.pushSubscribe)
	mx.HandleFunc("POST /api/push/unsubscribe", s.pushUnsubscribe)
	mx.HandleFunc("POST /api/push/test", s.pushTest)
}

const errNoPush = "notifications are not available on this server"

// pushPayload is all a notification carries: no conversation content, no
// tool input.
type pushPayload struct {
	SID     string `json:"sid,omitempty"`
	Project string `json:"project,omitempty"`
	Title   string `json:"title,omitempty"`
	// Status: approval | question | done | error, aws-signin (an
	// account's AWS sign-in ended; Title is the account's name), test,
	// bedtime (the user's bedtime ended and N sessions need them),
	// system (Kind says what happened, see package ops; N is a number it
	// shows), schedule (Kind: failed | missed | paused, about the Schedule with
	// Title), comment (Kind: comment | reply | mention, a comment By
	// someone in the session), or notice (another build's news: Title,
	// Body, URL, Tag; see Notify).
	Status   string `json:"status"`
	Kind     string `json:"kind,omitempty"`
	N        int    `json:"n,omitempty"`
	Schedule string `json:"schedule,omitempty"`
	// Reason says more about an error: "limit" when the turn failed on
	// the plan's usage limit.
	Reason string `json:"reason,omitempty"`
	// Continues (reason "limit"): Collie goes on with the session by
	// itself once the limit resets, then (unix ms).
	Continues int64 `json:"continues,omitempty"`
	// By is who wrote a comment: their display name.
	By   string `json:"by,omitempty"`
	Body string `json:"body,omitempty"`
	URL  string `json:"url,omitempty"`
	Tag  string `json:"tag,omitempty"`
	Lang string `json:"lang,omitempty"`
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func pushLang(l string) string {
	if l == "ja" {
		return "ja"
	}
	return "en"
}

// pushContact is the VAPID subject: the address Collie is opened at, if
// it is an https: one ("" lets the push package use a mailto: stand-in).
func (s *Server) pushContact(r *http.Request) string {
	if u, err := url.Parse(s.opt.PublicURL); err == nil && u.Scheme == "https" && u.Host != "" {
		return "https://" + u.Host
	}
	// Already checked to be this server's own origin (sameOrigin).
	if o := r.Header.Get("Origin"); strings.HasPrefix(o, "https://") {
		return o
	}
	return ""
}

func (s *Server) pushInfo(w http.ResponseWriter, r *http.Request) {
	if s.opt.Push == nil {
		httpError(w, http.StatusNotFound, errNoPush)
		return
	}
	writeJSON(w, map[string]any{"key": s.opt.Push.PublicKey()})
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	ps := s.opt.Push
	if ps == nil {
		httpError(w, http.StatusNotFound, errNoPush)
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Lang string `json:"lang"`
		// Replaces is the endpoint the browser had before renewing its
		// subscription (sent by the service worker, which knows no language).
		Replaces string `json:"replaces"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := current(r)
	sessHash, _ := r.Context().Value(sessKey).(string)
	old, renewed := push.Subscription{}, false
	if req.Replaces != "" && req.Replaces != req.Endpoint {
		old, renewed = ps.Get(u.ID, req.Replaces)
	}
	if req.Lang == "" && renewed {
		req.Lang = old.Lang
	}
	sub, err := ps.Add(push.Subscription{UserID: u.ID, Session: sessHash, Endpoint: req.Endpoint,
		P256dh: req.Keys.P256dh, Auth: req.Keys.Auth, Contact: s.pushContact(r), Lang: pushLang(req.Lang)})
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	if renewed {
		ps.Remove(u.ID, old.Endpoint)
	}
	writeJSON(w, map[string]any{"id": sub.ID})
}

func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if s.opt.Push == nil {
		httpError(w, http.StatusNotFound, errNoPush)
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.opt.Push.Remove(current(r).ID, req.Endpoint)
	ok(w)
}

// pushTest sends a test notification to the calling browser, and reports
// what the push service said.
func (s *Server) pushTest(w http.ResponseWriter, r *http.Request) {
	ps := s.opt.Push
	if ps == nil {
		httpError(w, http.StatusNotFound, errNoPush)
		return
	}
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	sub, found := ps.Get(current(r).ID, req.Endpoint)
	if !found {
		httpError(w, http.StatusNotFound, "this device is not registered for notifications")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// Asked for now: also at bedtime.
	err := ps.Send(ctx, sub, push.Message{Payload: mustJSON(pushPayload{Status: "test", Lang: sub.Lang}),
		TTL: 10 * time.Minute, Urgency: "high", Asked: true})
	if err != nil {
		httpError(w, http.StatusBadGateway, err.Error())
		return
	}
	ok(w)
}

func sessionPayload(sess model.Session, project, event, lang string) []byte {
	p := pushPayload{SID: sess.ID, Project: clipRunes(project, 80), Title: clipRunes(sess.Title, 120), Status: event, Lang: lang}
	if event == "error" && sess.Status == model.StatusIdle && sess.Failed == "limit" {
		p.Reason = "limit"
		if sess.AutoContinue != nil {
			p.Continues = sess.ResetsAt
		}
	}
	return mustJSON(p)
}

// notifySession tells a session's owner about it on each of their
// browsers, except where Collie is open in front of them (that page shows
// the notification itself) and browsers whose sign-in has ended.
//
// While they use Collie on some device (session.Hub.Presence), it sends
// nothing to any of them: the page there tells them, with a notification
// of its own (maybeNotify in web/src/store.ts) or, where notifications
// are off, in the list and the title. In that last case approvals and
// questions still go out, so an agent doesn't wait unnoticed. About a
// session that page shows, nothing goes out at all.
func (s *Server) notifySession(sess model.Session, event string) {
	s.NotifySession(sess, "", event)
}

// NotifySession tells a session's owner about it as notifySession does.
// project names the session's project when this server doesn't keep the
// session (a build shows it from elsewhere, see session.Remote): it isn't
// looked up here then, and whoever calls says the owner may see it.
func (s *Server) NotifySession(sess model.Session, project, event string) {
	ps := s.opt.Push
	if ps == nil || sess.Owner == "" {
		return
	}
	subs := ps.ForUser(sess.Owner)
	if len(subs) == 0 {
		return
	}
	u, found := s.users.User(sess.Owner)
	if !found {
		ps.RemoveUser(sess.Owner)
		return
	}
	if u.Disabled {
		return
	}
	if project == "" {
		if !s.m.SessionVisible(u.ID, sess) {
			return
		}
		p, _ := s.m.Store().Project(sess.ProjectID)
		project = p.Name
	}
	msg := push.Message{TTL: 24 * time.Hour, Urgency: "normal", Topic: sess.ID}
	needsThem := event == "approval" || event == "question"
	if needsThem {
		msg.Urgency = "high"
	}
	here := s.m.Hub().Presence(u.ID)
	held := here.Shows(sess.ID) || (here.Active && (!needsThem || here.Notifies))
	for _, sub := range subs {
		if sub.Session != "" && !s.opt.NoAuth && !s.users.SessionValid(sub.Session) {
			ps.Remove(sub.UserID, sub.Endpoint) // signed out (or expired) on that browser
			continue
		}
		if held || s.m.Hub().Foreground(sub.UserID, sub.ID) {
			continue
		}
		m := msg
		m.Payload = sessionPayload(sess, project, event, sub.Lang)
		go func(sub push.Subscription) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := ps.Send(ctx, sub, m); err != nil && !errors.Is(err, push.ErrGone) {
				log.Printf("web push: %v", err)
			}
		}(sub)
	}
}

// notifyComment tells the people a new comment is for (see
// session.Manager.tellComment) on their browsers where Collie isn't open,
// as notifySession does: nothing while they use Collie on some device
// (the page there shows it), and not to those who turned comment
// notifications off. It says who wrote it, in which session, never what.
func (s *Server) notifyComment(sess model.Session, by string, to map[string]string) {
	s.NotifyComment(sess, "", by, to)
}

// NotifyComment tells of a comment as notifyComment does; project is as
// for NotifySession.
func (s *Server) NotifyComment(sess model.Session, project, by string, to map[string]string) {
	ps := s.opt.Push
	if ps == nil {
		return
	}
	author := ""
	if u, found := s.users.User(by); found {
		author = cmp.Or(u.DisplayName, u.Name)
	}
	here := project == ""
	if here {
		p, _ := s.m.Store().Project(sess.ProjectID)
		project = p.Name
	}
	for uid, kind := range to {
		u, found := s.users.User(uid)
		if !found || u.Disabled || (here && !s.m.SessionVisible(uid, sess)) || s.m.SessionPrefs(uid).NoCommentPush {
			continue
		}
		here := s.m.Hub().Presence(uid)
		if here.Shows(sess.ID) || here.Active {
			continue
		}
		s.pushTo(u, push.Message{TTL: 24 * time.Hour, Urgency: "normal", Topic: "comment-" + sess.ID}, func(lang string) []byte {
			return mustJSON(pushPayload{SID: sess.ID, Project: clipRunes(project, 80), Title: clipRunes(sess.Title, 120),
				Status: "comment", Kind: kind, By: clipRunes(author, 60), Lang: lang})
		})
	}
}

// notifySchedule tells a schedule's owner that a run couldn't start or
// that the schedule paused itself, on their browsers where Collie isn't
// open, also while they use Collie elsewhere: the page there doesn't
// show this news. Only the schedule's title goes along, never its
// instructions.
func (s *Server) notifySchedule(sc model.Schedule, event string) {
	p, _ := s.m.Store().Project(sc.ProjectID)
	s.NotifySchedule(sc, p.Name, event)
}

// NotifySchedule tells a schedule's owner that a run couldn't start
// ("failed"; "missed" on their devices when it was to run once and didn't)
// or that it paused ("paused"), as notifySchedule does. project
// names the schedule's project when this server doesn't keep the
// schedule (a build shows it from elsewhere, see session.RemoteSchedules).
func (s *Server) NotifySchedule(sc model.Schedule, project, event string) {
	if s.opt.Push == nil || sc.Owner == "" {
		return
	}
	u, found := s.users.User(sc.Owner)
	if !found || u.Disabled {
		return
	}
	title := sc.Title
	if title == "" {
		title = project
	}
	if event == "failed" && sc.NotRun != "" {
		event = "missed" // it was to run once: no later run makes up for it
	}
	urgency := "normal"
	if event != "failed" {
		urgency = "high"
	}
	s.pushTo(u, push.Message{TTL: 24 * time.Hour, Urgency: urgency, Topic: "schedule-" + sc.ID}, func(lang string) []byte {
		return schedulePayload(sc, title, event, lang)
	})
}

func schedulePayload(sc model.Schedule, title, event, lang string) []byte {
	return mustJSON(pushPayload{Status: "schedule", Kind: event, Schedule: sc.ID, Title: clipRunes(title, 120), Lang: lang})
}
