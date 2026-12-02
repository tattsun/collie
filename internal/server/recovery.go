package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
)

// Recovery links: an admin helps a user who lost their passkeys by making
// a link that adds a passkey to that user's account. Whoever opens it can
// then sign in as that user, so:
//
//   - When the server has another admin besides the one asking and the
//     user it is for (one for a day or more: not one the asker just made),
//     that admin has to approve it (the approver gets the link). With none,
//     a member's link is made at once, but an admin's (or a recent
//     admin's: demoting them first doesn't help) can only be made on the
//     server (`collie link`): otherwise one admin could take over the
//     other unseen.
//   - The user is told: by a notification when the link is made and when
//     it is used, and by a notice in Collie until they acknowledge it. The
//     passkey stays marked with who made and approved its link.
//   - All of it goes to the audit log.

func (s *Server) recoveryRoutes() {
	mx := s.mux
	mx.HandleFunc("POST /api/admin/users/{id}/link", s.userDeviceLink)
	mx.HandleFunc("POST /api/admin/recoveries/{id}/approve", s.approveRecovery)
	mx.HandleFunc("DELETE /api/admin/recoveries/{id}", s.declineRecovery)
	mx.HandleFunc("POST /api/me/passkeys/{id}/seen", s.ackPasskey)
}

func (s *Server) userName(uid string) string {
	if u, ok := s.users.User(uid); ok {
		return u.Name
	}
	return ""
}

// userDeviceLink lets an admin help a user who lost their passkeys.
func (s *Server) userDeviceLink(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	me := current(r)
	target, found := s.users.User(r.PathValue("id"))
	if !found {
		fail(w, auth.ErrNotFound)
		return
	}
	if target.ID == me.ID {
		httpError(w, http.StatusBadRequest, "for yourself, use Account → Add another device, or run `collie link` on the server")
		return
	}
	if approvers := s.users.RecoveryApprovers(me.ID, target.ID); len(approvers) > 0 {
		req, err := s.users.RequestRecovery(target.ID, me.ID)
		if err != nil {
			fail(w, err)
			return
		}
		s.record(r, s.userEntry(target.ID, audit.Entry{Action: audit.RecoveryRequest, Scope: audit.ScopeUsers,
			Target: "recovery:" + req.ID}))
		var names []string
		for _, a := range approvers {
			names = append(names, a.Name)
			s.pushUser(a.ID, "recovery-approval")
		}
		s.pushSecurity()
		writeJSON(w, map[string]any{"pending": true, "approvers": names})
		return
	}
	if target.AdminLike() {
		httpError(w, http.StatusForbidden, "a recovery link for an admin needs another admin to approve it, and there is none: make it on the server with `collie link --user "+target.Name+"`")
		return
	}
	// Without another admin to approve because they lost their admin
	// rights lately: as if they still had them.
	for _, u := range s.users.Users() {
		if u.ID != me.ID && u.ID != target.ID && !u.Admin && u.AdminLike() {
			httpError(w, http.StatusForbidden, "another admin was demoted in the last 7 days, so a recovery link needs a second admin, and there is none: make it on the server with `collie link --user "+target.Name+"`")
			return
		}
	}
	s.makeRecoveryLink(w, r, target, me.ID, "")
}

// makeRecoveryLink makes the link (asked for by by, approved by approver)
// and answers with it.
func (s *Server) makeRecoveryLink(w http.ResponseWriter, r *http.Request, target auth.User, by, approver string) {
	secret, err := s.users.CreateInvite(auth.Invite{UserID: target.ID, CreatedBy: by, ApprovedBy: approver,
		Kind: auth.KindRecovery, Note: "recovery"}, auth.LinkTTL)
	if err != nil {
		fail(w, err)
		return
	}
	e := s.userEntry(target.ID, audit.Entry{Action: audit.RecoveryLink, Scope: audit.ScopeUsers,
		Detail: map[string]any{"by": s.userName(by)}})
	if approver != "" {
		e.Detail["approvedBy"] = s.userName(approver)
	}
	s.record(r, e)
	s.pushUser(target.ID, "recovery-link")
	s.pushSecurity()
	writeJSON(w, map[string]any{"url": s.inviteURL(r, secret), "expiresIn": int(auth.LinkTTL.Seconds())})
}

func (s *Server) approveRecovery(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	me := current(r)
	req, err := s.users.TakeRecovery(r.PathValue("id"), me.ID, true)
	if err != nil {
		fail(w, err)
		return
	}
	target, found := s.users.User(req.UserID)
	if !found {
		fail(w, auth.ErrNotFound)
		return
	}
	s.record(r, s.userEntry(target.ID, audit.Entry{Action: audit.RecoveryApprove, Scope: audit.ScopeUsers,
		Target: "recovery:" + req.ID, Detail: map[string]any{"requestedBy": s.userName(req.RequestedBy)}}))
	s.makeRecoveryLink(w, r, target, req.RequestedBy, me.ID)
}

// declineRecovery declines a request (another admin), or withdraws it (the
// admin who asked).
func (s *Server) declineRecovery(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	req, err := s.users.TakeRecovery(r.PathValue("id"), current(r).ID, false)
	if err != nil {
		fail(w, err)
		return
	}
	s.record(r, s.userEntry(req.UserID, audit.Entry{Action: audit.RecoveryDecline, Scope: audit.ScopeUsers,
		Target: "recovery:" + req.ID, Detail: map[string]any{"requestedBy": s.userName(req.RequestedBy)}}))
	s.pushSecurity()
	ok(w)
}

func (s *Server) ackPasskey(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if err := s.users.AckPasskey(u.ID, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.RecoveryNoticeOK, Scope: audit.ScopeUsers, Target: "passkey:" + r.PathValue("id")})
	s.pushSecurity()
	ok(w)
}

// ---- alerts: what a user is shown above everything else ----

// notice is something about the user's own account they should know.
type notice struct {
	// Kind: "recovery-used" (a passkey someone else's link added, until
	// they acknowledge it) or "recovery-link" (an admin's link for them
	// is open).
	Kind     string `json:"kind"`
	Passkey  string `json:"passkey,omitempty"`
	Name     string `json:"name,omitempty"` // the passkey's
	Via      string `json:"via,omitempty"`
	By       string `json:"by,omitempty"`       // the admin who made the link (name)
	Approved string `json:"approved,omitempty"` // the admin who approved it (name)
	At       int64  `json:"at"`
	Expires  int64  `json:"expires,omitempty"`
}

// pendingRecovery is a recovery link waiting for a second admin.
type pendingRecovery struct {
	ID              string `json:"id"`
	User            string `json:"user"`
	UserName        string `json:"userName"`
	RequestedBy     string `json:"requestedBy"`
	RequestedByName string `json:"requestedByName"`
	CreatedAt       int64  `json:"createdAt"`
	ExpiresAt       int64  `json:"expiresAt"`
}

type securityAlerts struct {
	Notices []notice `json:"notices"`
	// Admins only:
	Recoveries []pendingRecovery `json:"recoveries,omitempty"`
	Firewall   *firewallState    `json:"firewall,omitempty"`
}

func (s *Server) securityFor(u auth.User) securityAlerts {
	out := securityAlerts{Notices: []notice{}}
	for _, p := range u.Passkeys {
		if p.Via != "" && !p.Seen {
			out.Notices = append(out.Notices, notice{Kind: "recovery-used", Passkey: p.ID, Name: p.Name, Via: p.Via,
				By: s.userName(p.By), Approved: s.userName(p.Approved), At: p.CreatedAt})
		}
	}
	for _, inv := range s.users.Invites() {
		if k := inv.LinkKind(); inv.UserID == u.ID && (k == auth.KindRecovery || k == auth.KindServer) {
			out.Notices = append(out.Notices, notice{Kind: "recovery-link", Via: inv.PasskeyOrigin().Via, By: s.userName(inv.CreatedBy),
				Approved: s.userName(inv.ApprovedBy), At: inv.CreatedAt, Expires: inv.ExpiresAt})
		}
	}
	if u.Admin {
		for _, x := range s.users.Recoveries() {
			out.Recoveries = append(out.Recoveries, pendingRecovery{ID: x.ID, User: x.UserID, UserName: s.userName(x.UserID),
				RequestedBy: x.RequestedBy, RequestedByName: s.userName(x.RequestedBy), CreatedAt: x.CreatedAt, ExpiresAt: x.ExpiresAt})
		}
		sort.Slice(out.Recoveries, func(i, j int) bool { return out.Recoveries[i].CreatedAt < out.Recoveries[j].CreatedAt })
		if fw := s.firewall.state(); fw.Checked {
			out.Firewall = &fw
		}
	}
	return out
}

// pushSecurity sends everyone signed in their security alerts again.
func (s *Server) pushSecurity() {
	s.m.Hub().Each(func(c *session.Client) {
		if u, ok := s.users.User(c.UserID); ok {
			c.Enqueue(mustJSON(map[string]any{"t": "security", "security": s.securityFor(u)}))
		}
	})
}

// pushUser sends a notification about the user's account (status: what
// it is about; it carries nothing else) to all of their browsers.
func (s *Server) pushUser(uid, status string) {
	ps := s.opt.Push
	if ps == nil {
		return
	}
	for _, sub := range ps.ForUser(uid) {
		if sub.Session != "" && !s.opt.NoAuth && !s.users.SessionValid(sub.Session) {
			ps.Remove(sub.UserID, sub.Endpoint)
			continue
		}
		m := push.Message{TTL: 24 * time.Hour, Urgency: "high", Topic: status, Payload: mustJSON(pushPayload{Status: status, Lang: sub.Lang})}
		go func(sub push.Subscription) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := ps.Send(ctx, sub, m); err != nil && !errors.Is(err, push.ErrGone) {
				log.Printf("web push: %v", err)
			}
		}(sub)
	}
}

// pushAdmins sends a notification to every admin.
func (s *Server) pushAdmins(status string) {
	for _, u := range s.users.Users() {
		if u.Admin && !u.Disabled {
			s.pushUser(u.ID, status)
		}
	}
}

// ---- what audit entries say ----

// envKeys are the names an environment text sets (never the values).
func envKeys(text string) []string {
	keys := []string{}
	for k := range sandbox.ParseEnv(text) {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// pluginNames are the plugins a set turns on or off, and its marketplaces.
func pluginNames(set sandbox.PluginSet) map[string]any {
	on, off, markets := []string{}, []string{}, []string{}
	for k, v := range set.EnabledPlugins {
		if v {
			on = append(on, k)
		} else {
			off = append(off, k)
		}
	}
	for k := range set.ExtraKnownMarketplaces {
		markets = append(markets, k)
	}
	slices.Sort(on)
	slices.Sort(off)
	slices.Sort(markets)
	return map[string]any{"on": on, "off": off, "marketplaces": markets}
}
