package server

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/session"
	"github.com/tattsun/collie/internal/update"
)

func (s *Server) authRoutes() {
	mx := s.mux
	// sign-in (public)
	mx.HandleFunc("GET /api/auth/status", s.authStatus)
	mx.HandleFunc("POST /api/auth/login/begin", s.loginBegin)
	mx.HandleFunc("POST /api/auth/login/finish", s.loginFinish)
	mx.HandleFunc("GET /api/auth/invite", s.inviteInfo)
	mx.HandleFunc("POST /api/auth/invite/begin", s.offOnDesktop(s.inviteBegin))
	mx.HandleFunc("POST /api/auth/invite/finish", s.offOnDesktop(s.inviteFinish))
	mx.HandleFunc("POST /api/auth/logout", s.logout)
	mx.HandleFunc("POST /api/login", s.legacyLogin)
	// re-verification before sensitive changes (signed in)
	mx.HandleFunc("POST /api/auth/verify/begin", s.verifyBegin)
	mx.HandleFunc("POST /api/auth/verify/finish", s.verifyFinish)

	// the signed-in user
	mx.HandleFunc("GET /api/me", s.me)
	mx.HandleFunc("PATCH /api/me", s.patchMe)
	mx.HandleFunc("POST /api/me/passkeys/begin", s.offOnDesktop(s.addPasskeyBegin))
	mx.HandleFunc("POST /api/me/passkeys/finish", s.offOnDesktop(s.addPasskeyFinish))
	mx.HandleFunc("PATCH /api/me/passkeys/{id}", s.renamePasskey)
	mx.HandleFunc("DELETE /api/me/passkeys/{id}", s.deletePasskey)
	mx.HandleFunc("POST /api/me/link", s.offOnDesktop(s.myDeviceLink))
	mx.HandleFunc("POST /api/me/signout-others", s.signoutOthers)
	mx.HandleFunc("DELETE /api/me/sessions/{id}", s.signoutDevice)
	mx.HandleFunc("GET /api/me/env", s.getMyEnv)
	mx.HandleFunc("PUT /api/me/env", s.putMyEnv)
	s.claudeRoutes(mx)
	s.codexRoutes(mx)
	s.agentSignInRoutes(mx)

	mx.HandleFunc("GET /api/settings/tools", s.toolLevels)

	// profiles: "global" (admins) or "me"
	mx.HandleFunc("GET /api/profile/{scope}/files", s.profileFiles)
	mx.HandleFunc("GET /api/profile/{scope}/file", s.profileRead)
	mx.HandleFunc("PUT /api/profile/{scope}/file", s.profileWrite)
	mx.HandleFunc("DELETE /api/profile/{scope}/file", s.profileDelete)

	// groups
	mx.HandleFunc("POST /api/groups", s.createGroup)
	mx.HandleFunc("POST /api/groups/{id}/members", s.setMember)
	mx.HandleFunc("DELETE /api/groups/{id}/members/{uid}", s.removeMember)
	mx.HandleFunc("DELETE /api/groups/{id}", s.deleteGroup)

	// administration
	mx.HandleFunc("GET /api/admin/users", s.adminUsers)
	mx.HandleFunc("GET /api/admin/containers", s.adminContainers)
	mx.HandleFunc("POST /api/admin/invites", s.offOnDesktop(s.createInvite))
	mx.HandleFunc("DELETE /api/admin/invites/{hash}", s.revokeInvite)
	mx.HandleFunc("PATCH /api/admin/users/{id}", s.patchUser)
	mx.HandleFunc("DELETE /api/admin/users/{id}", s.deleteUser)
	mx.HandleFunc("GET /api/admin/users/{id}/offboarding", s.offboardingPreview)
	mx.HandleFunc("POST /api/admin/users/{id}/transfer", s.transferUser)
	s.recoveryRoutes() // (the user's recovery link too)
	mx.HandleFunc("POST /api/admin/containers/kill", s.killContainer)
	mx.HandleFunc("GET /api/shared/env", s.getSharedEnv)
	mx.HandleFunc("PUT /api/shared/env", s.putSharedEnv)
	mx.HandleFunc("POST /api/sandbox/build", s.buildImage)
	mx.HandleFunc("GET /api/admin/images", s.listImages)
	mx.HandleFunc("PATCH /api/admin/images", s.setDefaultImage)
	mx.HandleFunc("POST /api/admin/images", s.putImage)
	mx.HandleFunc("PUT /api/admin/images/{id}", s.putImage)
	mx.HandleFunc("DELETE /api/admin/images/{id}", s.deleteImage)
	mx.HandleFunc("POST /api/admin/images/{id}/build", s.rebuildImage)
	mx.HandleFunc("POST /api/admin/update/check", s.updateCheck)
	mx.HandleFunc("POST /api/admin/update/apply", s.updateApply)
	mx.HandleFunc("POST /api/admin/update/cancel", s.updateCancel)
	mx.HandleFunc("PATCH /api/admin/update/settings", s.updateSettings)
}

// ---- sign-in ----

// offOnDesktop turns h off in the desktop app (Options.Desktop): what
// would add a passkey (and so turn the app's sign-in with the setup token
// off) or bring in someone else.
func (s *Server) offOnDesktop(h http.HandlerFunc) http.HandlerFunc {
	if !s.opt.Desktop {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request) {
		httpError(w, http.StatusForbidden, "the desktop app signs you in by itself: passkeys, invitations and sign-in links are for Collie on a server")
	}
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	rp, rpErr := s.relyingParty(r)
	st := map[string]any{
		"passkeys": s.users.PasskeysExist(),
		"noAuth":   s.opt.NoAuth,
		"desktop":  s.opt.Desktop,
		"rpId":     rp.ID,
		// The sign-in page says which server it is.
		"name": s.m.Store().Settings().Name,
	}
	if rpErr != nil {
		st["rpError"] = rpErr.Error()
	}
	if u := current(r); u.ID != "" {
		legacy, _ := r.Context().Value(legacyKey).(bool)
		st["user"] = userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin}
		st["legacy"] = legacy
	}
	writeJSON(w, st)
}

func (s *Server) loginBegin(w http.ResponseWriter, r *http.Request) {
	rp, err := s.relyingParty(r)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	opts, id, err := s.pk.BeginLogin(rp, limitKey(clientIP(r)))
	if err != nil {
		beginFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "options": opts})
}

func beginFailed(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrBusy) {
		w.Header().Set("Retry-After", "60")
		httpError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	httpError(w, 500, err.Error())
}

func shortAgent(r *http.Request) string {
	ua := r.UserAgent()
	switch {
	case strings.Contains(ua, "iPhone"):
		return "iPhone"
	case strings.Contains(ua, "iPad"):
		return "iPad"
	case strings.Contains(ua, "Android"):
		return "Android"
	case strings.Contains(ua, "Macintosh"):
		return "Mac"
	case strings.Contains(ua, "Windows"):
		return "Windows"
	case strings.Contains(ua, "Linux"):
		return "Linux"
	}
	return "Browser"
}

func (s *Server) loginFinish(w http.ResponseWriter, r *http.Request) {
	u, err := s.pk.FinishLogin(r.URL.Query().Get("c"), r)
	if err != nil {
		s.authFailed(r, "passkey sign-in", err)
		time.Sleep(300 * time.Millisecond)
		httpError(w, 401, err.Error())
		return
	}
	if !s.startSession(w, r, u) {
		return
	}
	writeJSON(w, userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin})
}

// startSession signs u in on this device (after a passkey check).
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u auth.User) bool {
	ip := clientIP(r)
	secret, err := s.users.NewSignIn(u.ID, shortAgent(r), ip, s.secureCookies(r))
	if err != nil {
		httpError(w, 500, err.Error())
		return false
	}
	s.setSessionCookie(w, r, secret)
	log.Printf("auth: %s signed in from %s (%s)", u.Name, ip, shortAgent(r))
	if _, x, ok := s.users.LookupSession(secret); ok {
		s.opt.Audit.Record(audit.Entry{Action: audit.SignIn, Scope: audit.ScopeUsers, Actor: u.ID, ActorName: u.Name,
			IP: ip, Device: x.ID(), Agent: x.Agent})
	}
	return true
}

func (s *Server) verifyBegin(w http.ResponseWriter, r *http.Request) {
	rp, err := s.relyingParty(r)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	opts, id, err := s.pk.BeginVerify(rp, current(r))
	if err != nil {
		beginFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "options": opts})
}

func (s *Server) verifyFinish(w http.ResponseWriter, r *http.Request) {
	h, _ := r.Context().Value(sessKey).(string)
	if h == "" {
		ok(w) // setup token / --no-auth: there is no passkey to check
		return
	}
	u := current(r)
	if err := s.pk.FinishVerify(r.URL.Query().Get("c"), u.ID, r); err != nil {
		s.authFailed(r, "passkey check by "+u.Name, err)
		time.Sleep(300 * time.Millisecond)
		httpError(w, 401, err.Error())
		return
	}
	if err := s.users.MarkVerified(h); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	// Every sign-in cookie, of both names: one a preview page planted for
	// a narrower path comes first, and the real one must not stay valid
	// behind it.
	cs := append(r.CookiesNamed(hostSessionCookie), r.CookiesNamed(sessionCookie)...)
	for _, c := range cs {
		if u, x, ok := s.users.LookupSession(c.Value); ok {
			s.users.DeleteSession(x.Hash)
			s.m.Hub().KillSession("", x.Hash)
			if c.Name == hostSessionCookie || !x.HostCookie {
				s.opt.Audit.Record(audit.Entry{Action: audit.SignOut, Scope: audit.ScopeUsers, Actor: u.ID, ActorName: u.Name,
					IP: clientIP(r), Device: x.ID(), Agent: x.Agent})
			}
		}
	}
	s.clearSessionCookies(w, r)
	ok(w)
}

// legacyLogin accepts the access token only until passkeys are set up.
func (s *Server) legacyLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if s.users.PasskeysExist() {
		httpError(w, http.StatusForbidden, "token sign-in is disabled: sign in with a passkey")
		return
	}
	if !s.opt.NoAuth && !s.tokenOK(strings.TrimSpace(req.Token)) {
		s.authFailed(r, "setup token", nil)
		time.Sleep(500 * time.Millisecond)
		httpError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: legacyCookie, Value: strings.TrimSpace(req.Token), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600,
		Secure: isHTTPS(r),
	})
	log.Printf("auth: signed in with the setup token from %s", clientIP(r))
	ok(w)
}

// ---- invitations & device links ----

func (s *Server) inviteURL(r *http.Request, secret string) string {
	origin := ""
	if rp, err := s.relyingParty(r); err == nil {
		origin = rp.Origin
	}
	return origin + "/?invite=" + secret
}

func (s *Server) inviteInfo(w http.ResponseWriter, r *http.Request) {
	inv, found := s.users.Invite(r.URL.Query().Get("code"))
	if !found {
		s.authFailed(r, "invite link", nil)
		httpError(w, 404, "this link is invalid, expired or was already used")
		return
	}
	res := map[string]any{"kind": "new", "admin": inv.Admin, "expiresAt": inv.ExpiresAt}
	// The groups the new user joins, by name (the invite page says so).
	names := []string{}
	for gid := range inv.Groups {
		if g, found := s.users.Group(gid); found {
			names = append(names, g.Name)
		}
	}
	sort.Strings(names)
	res["groups"] = names
	if inv.UserID != "" {
		u, _ := s.users.User(inv.UserID)
		res["kind"] = "device"
		res["user"] = userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName}
	}
	writeJSON(w, res)
}

func (s *Server) inviteBegin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code        string `json:"code"`
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
		Passkey     string `json:"passkey"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	inv, found := s.users.Invite(req.Code)
	if !found {
		s.authFailed(r, "invite link", nil)
		httpError(w, 404, "this link is invalid, expired or was already used")
		return
	}
	rp, err := s.relyingParty(r)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	c := auth.Ceremony{Invite: req.Code, Name: req.Passkey}
	if inv.UserID != "" {
		u, ok := s.users.User(inv.UserID)
		if !ok {
			httpError(w, 404, "user not found")
			return
		}
		c.User = u
	} else {
		name := strings.ToLower(strings.TrimSpace(req.Name))
		if !auth.ValidName(name) {
			httpError(w, 400, "user name: 1-32 of a-z 0-9 - _")
			return
		}
		if _, taken := s.users.UserByName(name); taken {
			httpError(w, 400, "that user name is taken")
			return
		}
		display := strings.TrimSpace(req.DisplayName)
		if display == "" {
			display = name
		}
		c.User = auth.User{Handle: auth.NewHandle(), Name: name, DisplayName: display, Admin: inv.Admin}
		c.NewUser = true
	}
	opts, id, err := s.pk.BeginRegistration(rp, c)
	if err != nil {
		beginFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "options": opts})
}

func (s *Server) inviteFinish(w http.ResponseWriter, r *http.Request) {
	c, cred, err := s.pk.FinishRegistration(r.URL.Query().Get("c"), r)
	if err != nil {
		s.authFailed(r, "invite passkey", err)
		httpError(w, 400, err.Error())
		return
	}
	if c.Invite == "" {
		httpError(w, 400, "not an invitation")
		return
	}
	inv, err := s.users.ConsumeInvite(c.Invite)
	if err != nil {
		s.authFailed(r, "invite link", err)
		httpError(w, 400, err.Error())
		return
	}
	uid := inv.UserID
	via := inv.LinkKind()
	if c.NewUser {
		via = "invite"
		u, err := s.users.CreateUserWithHandle(c.User.Name, c.User.DisplayName, inv.Admin, c.User.Handle)
		if err != nil {
			httpError(w, 400, err.Error())
			return
		}
		uid = u.ID
		if sb := s.m.Sandbox(); sb != nil {
			_ = sb.SeedPersonal(u.ID, u.Name, u.DisplayName)
		}
		s.joinInviteGroups(u, inv)
	}
	origin := inv.PasskeyOrigin()
	if err := s.users.AddPasskeyFrom(uid, *cred, c.Name, origin); err != nil {
		httpError(w, 500, err.Error())
		return
	}
	_ = s.users.SetRP(c.RP.ID, c.RP.Origin)
	u, _ := s.users.User(uid)
	e := audit.Entry{Action: audit.PasskeyAdd, Scope: audit.ScopeUsers, Actor: u.ID, ActorName: u.Name, IP: clientIP(r),
		Agent: shortAgent(r), Target: "passkey:" + credID(cred), Detail: map[string]any{"name": c.Name, "via": via}}
	if origin.By != "" {
		e.Detail["by"] = s.userName(origin.By)
	}
	if origin.Approved != "" {
		e.Detail["approvedBy"] = s.userName(origin.Approved)
	}
	if c.NewUser {
		e.Action, e.Detail = audit.InviteUse, map[string]any{"admin": inv.Admin, "invitedBy": s.userName(inv.CreatedBy)}
	}
	s.opt.Audit.Record(e)
	if origin.Via != "" {
		// The account's owner hears of it on every device they have.
		s.pushUser(uid, "recovery-used")
		s.pushSecurity()
	}
	if !s.startSession(w, r, u) {
		return
	}
	writeJSON(w, userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin})
}

// joinInviteGroups adds a user who signed up with an invite to the groups
// the admin chose for it (those deleted since are skipped).
func (s *Server) joinInviteGroups(u auth.User, inv auth.Invite) {
	for gid, role := range inv.Groups {
		if err := s.users.SetMember(gid, u.ID, role); err != nil {
			log.Printf("invite: %s joining group %s: %v", u.Name, gid, err)
		}
	}
}
func credID(c *webauthn.Credential) string { return base64.RawURLEncoding.EncodeToString(c.ID) }

// ---- the signed-in user ----

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	sessHash, _ := r.Context().Value(sessKey).(string)
	type pk struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		CreatedAt int64  `json:"createdAt"`
		LastUsed  int64  `json:"lastUsed,omitempty"`
		// How it was added, if not by the user: via a recovery link (by an
		// admin, approved by another) or a link made on the server.
		Via      string `json:"via,omitempty"`
		By       string `json:"by,omitempty"`
		Approved string `json:"approved,omitempty"`
	}
	pks := []pk{}
	for _, p := range u.Passkeys {
		pks = append(pks, pk{p.ID, p.Name, p.CreatedAt, p.LastUsed, p.Via, s.userName(p.By), s.userName(p.Approved)})
	}
	sessions := []map[string]any{}
	for _, x := range s.users.Sessions(u.ID) {
		sessions = append(sessions, map[string]any{"id": x.ID(), "current": x.Hash == sessHash, "createdAt": x.CreatedAt,
			"lastSeen": x.LastSeen, "agent": x.Agent, "ip": x.IP, "lastIp": x.LastIP})
	}
	codex := false
	if sb := s.m.Sandbox(); sb != nil {
		codex = sb.CodexLoggedIn(u.ID)
	}
	accounts := 0
	if sb := s.m.Sandbox(); sb != nil {
		if v, err := sb.Accounts(u.ID); err == nil {
			accounts = len(v.Accounts)
		}
	}
	writeJSON(w, map[string]any{
		"user":     userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin},
		"passkeys": pks, "sessions": sessions,
		"codexLoggedIn":  codex,
		"codex":          s.codexStatus(u.ID),
		"antigravity":    s.antigravityStatus(u.ID),
		"opencode":       s.openCodeStatus(u.ID),
		"claudeAccounts": accounts,
	})
}

func (s *Server) patchMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName *string `json:"displayName"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if _, err := s.users.UpdateUser(current(r).ID, req.DisplayName, nil, nil); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

// addPasskeyBegin adds a passkey to the signed-in user. During bootstrap
// (signed in with the legacy token) this registers the first passkey.
func (s *Server) addPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	if !s.verified(w, r) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = decode(r, &req)
	rp, err := s.relyingParty(r)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	opts, id, err := s.pk.BeginRegistration(rp, auth.Ceremony{User: current(r), Name: req.Name})
	if err != nil {
		beginFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "options": opts})
}

func (s *Server) addPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	c, cred, err := s.pk.FinishRegistration(r.URL.Query().Get("c"), r)
	if err != nil {
		httpError(w, 400, err.Error())
		return
	}
	u := current(r)
	if c.User.ID != u.ID || c.Invite != "" {
		httpError(w, 400, "mismatched request")
		return
	}
	if err := s.users.AddPasskey(u.ID, *cred, c.Name); err != nil {
		httpError(w, 500, err.Error())
		return
	}
	_ = s.users.SetRP(c.RP.ID, c.RP.Origin)
	s.record(r, audit.Entry{Action: audit.PasskeyAdd, Scope: audit.ScopeUsers, Target: "passkey:" + credID(cred),
		Detail: map[string]any{"name": c.Name, "via": "account"}})
	// The setup token stops working now: move to a passkey session.
	if legacy, _ := r.Context().Value(legacyKey).(bool); legacy && !s.opt.NoAuth {
		if !s.startSession(w, r, u) {
			return
		}
	}
	ok(w)
}

func (s *Server) renamePasskey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.users.RenamePasskey(current(r).ID, r.PathValue("id"), req.Name); err != nil {
		fail(w, err)
		return
	}
	ok(w)
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	if !s.verified(w, r) {
		return
	}
	u := current(r)
	name := ""
	for _, p := range u.Passkeys {
		if p.ID == r.PathValue("id") {
			name = p.Name
		}
	}
	if err := s.users.RemovePasskey(u.ID, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.PasskeyRemove, Scope: audit.ScopeUsers, Target: "passkey:" + r.PathValue("id"),
		Detail: map[string]any{"name": name}})
	s.pushSecurity()
	ok(w)
}

// myDeviceLink makes a one-time link to add a passkey from another device.
func (s *Server) myDeviceLink(w http.ResponseWriter, r *http.Request) {
	if !s.verified(w, r) {
		return
	}
	secret, err := s.users.CreateInvite(auth.Invite{UserID: current(r).ID, CreatedBy: current(r).ID, Kind: auth.KindDevice, Note: "device"}, auth.LinkTTL)
	if err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.DeviceLink, Scope: audit.ScopeUsers})
	writeJSON(w, map[string]any{"url": s.inviteURL(r, secret), "expiresIn": int(auth.LinkTTL.Seconds())})
}

func (s *Server) signoutOthers(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	h, _ := r.Context().Value(sessKey).(string)
	s.users.DeleteUserSessions(u.ID, h)
	s.m.Hub().Each(func(c *session.Client) {
		if c.UserID == u.ID && c.SessionHash != h {
			c.Kill()
		}
	})
	s.record(r, audit.Entry{Action: audit.SignOutOthers, Scope: audit.ScopeUsers})
	ok(w)
}

// signoutDevice signs one of your devices out.
func (s *Server) signoutDevice(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	var gone auth.Session
	for _, x := range s.users.Sessions(u.ID) {
		if x.ID() == r.PathValue("id") {
			gone = x
		}
	}
	h, err := s.users.DeleteUserSession(u.ID, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	s.m.Hub().KillSession("", h)
	s.record(r, audit.Entry{Action: audit.SignOutDevice, Scope: audit.ScopeUsers,
		Detail: map[string]any{"device": gone.ID(), "agent": gone.Agent, "ip": gone.LastIP}})
	ok(w)
}

func (s *Server) getMyEnv(w http.ResponseWriter, r *http.Request) {
	env, err := s.m.UserEnv(current(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"env": env})
}

// putMyEnv needs a recent passkey check: the environment reaches every
// one of the user's agents, and would keep working for whoever set it
// after their device is signed out (a token of theirs, a proxy for the
// agents' traffic).
func (s *Server) putMyEnv(w http.ResponseWriter, r *http.Request) {
	if !s.verified(w, r) {
		return
	}
	var req struct {
		Env string `json:"env"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.SetUserEnv(current(r).ID, req.Env); err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing(current(r).ID)
	s.record(r, audit.Entry{Action: audit.EnvPersonal, Scope: audit.ScopePersonal, Detail: map[string]any{"keys": sandbox.EnvKeys(req.Env)}})
	ok(w)
}

// ---- profiles ----

func (s *Server) profileDir(w http.ResponseWriter, r *http.Request) (string, bool) {
	sb := s.m.Sandbox()
	if sb == nil {
		httpError(w, 400, "isolation is not available")
		return "", false
	}
	switch r.PathValue("scope") {
	case "global":
		if !requireAdmin(w, r) {
			return "", false
		}
		_ = sandbox.SeedShared(sb.SharedPath())
		return sb.SharedPath(), true
	case "me":
		u := current(r)
		_ = sb.SeedPersonal(u.ID, u.Name, u.DisplayName)
		return sb.PersonalDir(u.ID), true
	}
	httpError(w, 404, "not found")
	return "", false
}

func (s *Server) profileFiles(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.profileDir(w, r)
	if !ok {
		return
	}
	files, err := sandbox.ListProfile(dir)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, files)
}

func (s *Server) profileRead(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.profileDir(w, r)
	if !ok {
		return
	}
	content, err := sandbox.ReadProfileFile(dir, r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"content": content})
}

// profileEntry is the audit entry for a change to a profile's file.
func profileEntry(r *http.Request, deleted bool) audit.Entry {
	e := audit.Entry{Action: audit.SettingsPersonal, Scope: audit.ScopePersonal,
		Detail: map[string]any{"path": r.URL.Query().Get("path")}}
	if r.PathValue("scope") == "global" {
		e.Action, e.Scope = audit.SettingsGlobal, audit.ScopeSystem
	}
	if deleted {
		e.Detail["deleted"] = true
	}
	return e
}

// profileWrite and profileDelete need a recent passkey check: the global
// profile reaches every user's agents, and a personal one (settings.json's
// hooks and env, MCP servers) runs commands in all of the user's
// containers, also after the device that set it is signed out.
func (s *Server) profileWrite(w http.ResponseWriter, r *http.Request) {
	dir, found := s.profileDir(w, r)
	if !found || !s.verified(w, r) {
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := sandbox.WriteProfileFile(dir, r.URL.Query().Get("path"), req.Content); err != nil {
		fail(w, err)
		return
	}
	s.claudeMissingSoon() // settings.json may give Claude Code its key (apiKeyHelper)
	s.record(r, profileEntry(r, false))
	ok(w)
}

func (s *Server) profileDelete(w http.ResponseWriter, r *http.Request) {
	dir, found := s.profileDir(w, r)
	if !found || !s.verified(w, r) {
		return
	}
	if err := sandbox.DeleteProfilePath(dir, r.URL.Query().Get("path")); err != nil {
		fail(w, err)
		return
	}
	s.claudeMissingSoon()
	s.record(r, profileEntry(r, true))
	ok(w)
}

// ---- groups ----

func (s *Server) canManageGroup(r *http.Request, gid string) bool {
	u := current(r)
	return u.Admin || s.users.Role(gid, u.ID) == auth.RoleOwner
}

// asAdmin reports whether a change to a group is made by an admin who is
// not one of its owners (admins can manage every group, even make
// themselves its owner): the audit log says so.
func (s *Server) asAdmin(r *http.Request, gid string) bool {
	u := current(r)
	return u.Admin && s.users.Role(gid, u.ID) != auth.RoleOwner
}

// canCreateGroups: anyone, unless admins have kept that to themselves.
func (s *Server) canCreateGroups(u auth.User) bool {
	return u.Admin || !s.users.Settings().AdminGroups
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	if !s.canCreateGroups(current(r)) {
		httpError(w, http.StatusForbidden, "only admins can create groups on this server")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	g, err := s.users.CreateGroup(strings.ToLower(strings.TrimSpace(req.Name)), current(r).ID)
	if err != nil {
		fail(w, err)
		return
	}
	s.record(r, s.groupEntry(g.ID, audit.Entry{Action: audit.GroupCreate}))
	writeJSON(w, groupInfo{ID: g.ID, Name: g.Name, Members: g.Members, MyRole: auth.RoleOwner})
}

func (s *Server) setMember(w http.ResponseWriter, r *http.Request) {
	gid := r.PathValue("id")
	if !s.canManageGroup(r, gid) {
		fail(w, forbiddenOr404(s.users.Role(gid, current(r).ID) != ""))
		return
	}
	// Who is in a group decides who keeps its files and secrets: a stolen
	// session must not add its own accounts there to stay in.
	if !s.verified(w, r) {
		return
	}
	var req struct {
		User string `json:"user"` // user name or id
		Role string `json:"role"`
		// Was: what they were on the page ("": not in the group).
		Was *string `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	u, found := s.users.UserByName(strings.ToLower(strings.TrimSpace(req.User)))
	if !found {
		if u, found = s.users.User(req.User); !found {
			httpError(w, 404, "no such user")
			return
		}
	}
	if req.Role == "" {
		req.Role = auth.RoleMember
	}
	byAdmin := s.asAdmin(r, gid)
	var err error
	if req.Was != nil {
		err = s.users.SetMemberFrom(gid, u.ID, req.Role, *req.Was)
	} else {
		err = s.users.SetMember(gid, u.ID, req.Role)
	}
	if errors.Is(err, auth.ErrRoleChanged) {
		changedSince(w, err, s.users.Role(gid, u.ID))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	e := s.groupEntry(gid, s.userEntry(u.ID, audit.Entry{Action: audit.GroupMember, Detail: map[string]any{"role": req.Role}}))
	if byAdmin {
		e.Detail["asAdmin"] = true
	}
	s.record(r, e)
	ok(w)
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	gid, uid := r.PathValue("id"), r.PathValue("uid")
	me := current(r)
	if in := s.users.Role(gid, me.ID) != ""; !s.canManageGroup(r, gid) && (uid != me.ID || !in) { // anyone in it may leave
		fail(w, forbiddenOr404(in))
		return
	}
	if uid != me.ID && !s.verified(w, r) {
		return
	}
	byAdmin := uid != me.ID && s.asAdmin(r, gid)
	if err := s.users.SetMember(gid, uid, ""); err != nil {
		fail(w, err)
		return
	}
	// Their Homes in the group's paddocks are held for the admins, and
	// what else they had there goes, before the answer (EnforceAccess does
	// it too, for every other way someone leaves).
	s.m.SettleLeavers()
	e := s.groupEntry(gid, s.userEntry(uid, audit.Entry{Action: audit.GroupMemberRemove, Detail: map[string]any{}}))
	if uid == me.ID {
		e.Detail["left"] = true
	}
	if byAdmin {
		e.Detail["asAdmin"] = true
	}
	s.record(r, e)
	ok(w)
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	gid := r.PathValue("id")
	if !s.canManageGroup(r, gid) {
		fail(w, forbiddenOr404(s.users.Role(gid, current(r).ID) != ""))
		return
	}
	if n := len(s.m.GroupProjects(gid)); n > 0 {
		httpError(w, 400, "delete or move the group's projects first")
		return
	}
	// Its paddocks go with it, and every member's Home there: a check, as
	// for deleting a paddock. An admin who isn't in it doesn't see whether it
	// has any, and isn't told by being asked, or not: they always are.
	if (s.m.GroupPaddocks(gid) > 0 || s.users.Role(gid, current(r).ID) == "") && !s.verified(w, r) {
		return
	}
	e := s.groupEntry(gid, audit.Entry{Action: audit.GroupDelete, Detail: map[string]any{}})
	if s.asAdmin(r, gid) {
		e.Detail["asAdmin"] = true
	}
	if err := s.m.DeleteGroup(gid, func() error { return s.users.DeleteGroup(gid) }); err != nil {
		fail(w, err)
		return
	}
	s.record(r, e)
	if sb := s.m.Sandbox(); sb != nil {
		sb.RemoveGroup(gid)
	}
	ok(w)
}

// ---- administration ----

// adminUsers is everyone who has an account here, and the invitations and
// links that aren't used yet.
func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	type adminUser struct {
		userInfo
		Disabled  bool  `json:"disabled,omitempty"`
		Passkeys  int   `json:"passkeys"`
		CreatedAt int64 `json:"createdAt"`
		LastSeen  int64 `json:"lastSeen,omitempty"`
	}
	users := []adminUser{}
	for _, u := range s.users.Users() {
		users = append(users, adminUser{userInfo{ID: u.ID, Name: u.Name, DisplayName: u.DisplayName, Admin: u.Admin}, u.Disabled, len(u.Passkeys), u.CreatedAt, u.LastSeen})
	}
	invites := []map[string]any{}
	for _, inv := range s.users.Invites() {
		invites = append(invites, map[string]any{"hash": inv.Hash, "admin": inv.Admin, "userId": inv.UserID, "note": inv.Note, "expiresAt": inv.ExpiresAt,
			"groups": inv.Groups})
	}
	writeJSON(w, map[string]any{"users": users, "invites": invites})
}

// adminContainers is every container and what it uses, with the names of
// its project and of whose it is: admins do not see what is in them. (It
// asks podman about each of those that run.)
func (s *Server) adminContainers(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	projects := map[string]string{}
	for _, p := range s.m.AllProjects() {
		owner := ""
		if p.OwnerGroup != "" {
			if g, ok := s.users.Group(p.OwnerGroup); ok {
				owner = "group " + g.Name
			}
		} else if u, ok := s.users.User(p.OwnerUser); ok {
			owner = u.Name
		}
		projects[p.ID] = p.Name + " (" + owner + ")"
	}
	containers := []map[string]any{}
	if sb := s.m.Sandbox(); sb != nil {
		for _, c := range sb.All() {
			u, _ := s.users.User(c.UserID)
			containers = append(containers, map[string]any{"projectId": c.ProjectID, "userId": c.UserID, "project": projects[c.ProjectID],
				"user": u.Name, "running": c.Running, "outdated": c.Outdated, "mem": c.Mem, "cpu": c.CPU, "pids": c.Pids, "limitsEnforced": c.LimitsEnforced})
		}
	}
	writeJSON(w, map[string]any{"containers": containers})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		Admin bool   `json:"admin"`
		Note  string `json:"note"`
		// Groups the new user joins: group id → "member" or "owner".
		Groups map[string]string `json:"groups"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	for gid, role := range req.Groups {
		if _, found := s.users.Group(gid); !found {
			httpError(w, 400, "no such group")
			return
		}
		if role != auth.RoleMember && role != auth.RoleOwner {
			httpError(w, 400, "role must be owner or member")
			return
		}
	}
	if len(req.Groups) == 0 {
		req.Groups = nil
	}
	secret, err := s.users.CreateInvite(auth.Invite{Admin: req.Admin, Note: req.Note, Groups: req.Groups, CreatedBy: current(r).ID}, auth.InviteTTL)
	if err != nil {
		fail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.InviteCreate, Scope: audit.ScopeUsers, Detail: map[string]any{"admin": req.Admin}})
	writeJSON(w, map[string]any{"url": s.inviteURL(r, secret), "expiresIn": int(auth.InviteTTL.Seconds())})
}

func (s *Server) revokeInvite(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var inv auth.Invite
	for _, x := range s.users.Invites() {
		if x.Hash == r.PathValue("hash") {
			inv = x
		}
	}
	if err := s.users.RevokeInvite(r.PathValue("hash")); err != nil {
		fail(w, err)
		return
	}
	kind := inv.LinkKind()
	if kind == "" {
		kind = "invite"
	}
	e := audit.Entry{Action: audit.InviteRevoke, Scope: audit.ScopeUsers, Detail: map[string]any{"kind": kind, "admin": inv.Admin}}
	if inv.UserID != "" {
		e = s.userEntry(inv.UserID, e)
	}
	s.record(r, e)
	ok(w)
}

func (s *Server) patchUser(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		Admin       *bool   `json:"admin"`
		Disabled    *bool   `json:"disabled"`
		DisplayName *string `json:"displayName"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	uid := r.PathValue("id")
	before, _ := s.users.User(uid)
	was := before
	u, err := s.users.UpdateUser(uid, req.DisplayName, req.Admin, req.Disabled)
	if err != nil {
		fail(w, err)
		return
	}
	if u.Admin != was.Admin {
		s.record(r, s.userEntry(uid, audit.Entry{Action: audit.UserAdmin, Scope: audit.ScopeUsers, Detail: map[string]any{"admin": u.Admin}}))
	}
	if u.Disabled != was.Disabled {
		e := audit.Entry{Action: audit.UserEnable, Scope: audit.ScopeUsers}
		if u.Disabled {
			e.Action = audit.UserDisable
		}
		s.record(r, s.userEntry(uid, e))
	}
	if u.DisplayName != was.DisplayName {
		s.record(r, s.userEntry(uid, audit.Entry{Action: audit.UserRename, Scope: audit.ScopeUsers}))
	}
	if req.Disabled != nil && *req.Disabled {
		s.m.Hub().KillSession(uid, "")
	}
	emitUserChange(current(r).ID, "", before, u)
	ok(w)
}

// emitUserChange reports an admin's change to a user (an account enabled
// or disabled, admin rights given or taken) as ops events. via says where
// it was made when not in the web UI ("cli").
func emitUserChange(actor, via string, before, after auth.User) {
	ev := func(kind, text string) {
		attrs := map[string]any{"user": after.Name, "user_id": after.ID}
		if via != "" {
			attrs["via"] = via
		}
		ops.Emit(ops.Event{Kind: kind, Actor: actor, Text: text, Attrs: attrs})
	}
	switch {
	case after.Disabled && !before.Disabled:
		ev("user.disabled", "Disabled "+after.Name)
	case !after.Disabled && before.Disabled:
		ev("user.enabled", "Enabled "+after.Name)
	}
	switch {
	case after.Admin && !before.Admin:
		ev("user.admin_granted", "Made "+after.Name+" an admin")
	case !after.Admin && before.Admin:
		ev("user.admin_revoked", "Took admin rights from "+after.Name)
	}
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	uid := r.PathValue("id")
	if uid == current(r).ID {
		httpError(w, 400, "you cannot delete yourself")
		return
	}
	u, _ := s.users.User(uid)
	e := s.userEntry(uid, audit.Entry{Action: audit.UserDelete, Scope: audit.ScopeUsers})
	if err := s.users.DeleteUser(uid); err != nil {
		fail(w, err)
		return
	}
	s.record(r, e)
	s.m.Hub().KillSession(uid, "")
	if s.opt.GitHub != nil {
		// Before their folder goes: the token is revoked at GitHub too.
		s.opt.GitHub.Revoke(uid)
	}
	go s.m.PurgeUser(uid)
	ops.Emit(ops.Event{Kind: "user.deleted", Actor: current(r).ID, Text: "Deleted " + u.Name,
		Attrs: map[string]any{"user": u.Name, "user_id": uid}})
	ok(w)
}

func (s *Server) killContainer(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var req struct {
		ProjectID string `json:"projectId"`
		UserID    string `json:"userId"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.KillContainer(req.ProjectID, req.UserID, current(r).ID); err != nil {
		fail(w, err)
		return
	}
	// The project by id only: admins don't see others' personal projects.
	s.record(r, s.userEntry(req.UserID, audit.Entry{Action: audit.ContainerKill, Scope: audit.ScopeSystem, Target: "project:" + req.ProjectID}))
	ok(w)
}

func (s *Server) getSharedEnv(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	env, err := s.m.SharedEnv()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, map[string]any{"env": env})
}

func (s *Server) putSharedEnv(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) || !s.verified(w, r) {
		return
	}
	var req struct {
		Env string `json:"env"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if err := s.m.SetSharedEnv(req.Env); err != nil {
		fail(w, err)
		return
	}
	s.pushClaudeMissing()
	s.record(r, audit.Entry{Action: audit.EnvGlobal, Scope: audit.ScopeSystem, Detail: map[string]any{"keys": sandbox.EnvKeys(req.Env)}})
	ok(w)
}

func (s *Server) buildImage(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var req struct {
		Refresh bool `json:"refresh"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	sb := s.m.Sandbox()
	if sb == nil || !sb.Available() {
		httpError(w, 400, "podman is not installed on the server")
		return
	}
	if err := sb.Build(req.Refresh); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	s.record(r, audit.Entry{Action: audit.ImageBuild, Scope: audit.ScopeSystem, Target: "image:standard", TargetName: "Collie standard",
		Detail: map[string]any{"refresh": req.Refresh}})
	writeJSON(w, sb.Status())
}

// ---- custom agent images ----
//
// Their definitions run (as root, in a build container) on top of Collie's
// image for every project that picks them, so changing them is a global
// setting: a recent passkey check, like the global profile and env.

func (s *Server) imageSandbox(w http.ResponseWriter, r *http.Request, verify bool) *sandbox.Manager {
	if !requireAdmin(w, r) || (verify && !s.verified(w, r)) {
		return nil
	}
	sb := s.m.Sandbox()
	if sb == nil || !sb.Available() {
		httpError(w, 400, "podman is not installed on the server")
		return nil
	}
	return sb
}

func imageFail(w http.ResponseWriter, err error) {
	if errors.Is(err, sandbox.ErrNoImage) {
		httpError(w, http.StatusNotFound, err.Error())
		return
	}
	fail(w, err)
}

func (s *Server) listImages(w http.ResponseWriter, r *http.Request) {
	sb := s.imageSandbox(w, r, false)
	if sb == nil {
		return
	}
	def, imgs := sb.Images()
	writeJSON(w, map[string]any{"default": def, "images": imgs, "status": sb.Status().Images})
}

func (s *Server) putImage(w http.ResponseWriter, r *http.Request) {
	sb := s.imageSandbox(w, r, true)
	if sb == nil {
		return
	}
	var req struct {
		sandbox.ImageDef
		// Was, if given, is what it was on the page: with something else
		// there by now, nothing is changed.
		Was *sandbox.ImageDef `json:"was"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	req.ID = r.PathValue("id")
	d, err := sb.PutImageOver(req.ImageDef, req.Was)
	if errors.Is(err, sandbox.ErrImageChanged) {
		changedSince(w, err, d)
		return
	}
	if err != nil {
		imageFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.ImagePut, Scope: audit.ScopeSystem, Target: "image:" + d.ID, TargetName: d.Name,
		Detail: map[string]any{"new": req.ID == ""}})
	writeJSON(w, d)
}

func (s *Server) deleteImage(w http.ResponseWriter, r *http.Request) {
	if s.imageSandbox(w, r, true) == nil {
		return
	}
	if err := s.m.DeleteImage(r.PathValue("id")); err != nil {
		imageFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.ImageDelete, Scope: audit.ScopeSystem, Target: "image:" + r.PathValue("id")})
	ok(w)
}

func (s *Server) setDefaultImage(w http.ResponseWriter, r *http.Request) {
	sb := s.imageSandbox(w, r, true)
	if sb == nil {
		return
	}
	var req struct {
		Default string  `json:"default"`
		Was     *string `json:"was"` // as an image's
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	err := sb.SetDefaultImageOver(req.Default, req.Was)
	if errors.Is(err, sandbox.ErrImageChanged) {
		now, _ := sb.Images()
		changedSince(w, err, now)
		return
	}
	if err != nil {
		imageFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.ImageDefault, Scope: audit.ScopeSystem, Target: "image:" + req.Default})
	ok(w)
}

// rebuildImage builds a custom image again from scratch (newer packages,
// or after a failure), like Rebuild for the standard image.
func (s *Server) rebuildImage(w http.ResponseWriter, r *http.Request) {
	sb := s.imageSandbox(w, r, false)
	if sb == nil {
		return
	}
	if err := sb.BuildImage(r.PathValue("id"), true); err != nil {
		imageFail(w, err)
		return
	}
	s.record(r, audit.Entry{Action: audit.ImageBuild, Scope: audit.ScopeSystem, Target: "image:" + r.PathValue("id"), Detail: map[string]any{"refresh": true}})
	ok(w)
}

// ---- updates ----

func (s *Server) updater(w http.ResponseWriter, r *http.Request) *update.Updater {
	if !requireAdmin(w, r) {
		return nil
	}
	if s.opt.Updater == nil {
		httpError(w, 400, "updates are not available")
		return nil
	}
	return s.opt.Updater
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	up := s.updater(w, r)
	if up == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := up.Check(ctx); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	writeJSON(w, up.Status())
}

func (s *Server) updateApply(w http.ResponseWriter, r *http.Request) {
	up := s.updater(w, r)
	if up == nil {
		return
	}
	var req struct {
		// When: now, later (announced to everyone, a few minutes ahead)
		// or quiet (once nothing is busy); "" is now.
		When string `json:"when"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &req); err != nil {
			httpError(w, 400, err.Error())
			return
		}
	}
	if req.When == "" {
		req.When = update.WhenNow
	}
	if err := up.ApplyWhen(req.When); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	st := up.Status()
	ops.Emit(ops.Event{Kind: "update.started", Actor: current(r).ID, Attrs: map[string]any{"to": st.Latest, "when": req.When},
		Text: fmt.Sprintf("Started the update to %s (%s)", st.Latest, req.When)})
	writeJSON(w, st)
}

func (s *Server) updateCancel(w http.ResponseWriter, r *http.Request) {
	up := s.updater(w, r)
	if up == nil {
		return
	}
	up.Cancel()
	ok(w)
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	up := s.updater(w, r)
	if up == nil {
		return
	}
	var req struct {
		Auto *bool `json:"auto"`
	}
	if err := decode(r, &req); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	if req.Auto != nil {
		// A server setting, and one a stolen session could use to keep the
		// server on a version with a known hole: a recent passkey check.
		if *req.Auto != up.Status().Auto && !s.verified(w, r) {
			return
		}
		if err := up.SetAuto(*req.Auto); err != nil {
			fail(w, err)
			return
		}
		s.record(r, audit.Entry{Action: audit.UpdateSettings, Scope: audit.ScopeSystem, Detail: map[string]any{"auto": *req.Auto}})
	}
	writeJSON(w, up.Status())
}

// forbiddenOr404 hides groups from non-members.
func forbiddenOr404(member bool) error {
	if member {
		return session.ErrForbidden
	}
	return session.ErrNotFound
}

var _ = errors.New
