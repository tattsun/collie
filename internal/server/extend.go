package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/session"
)

// Route is a handler another build of Collie adds (Options.Routes).
// Pattern is as for http.ServeMux and must not take one of Collie's own.
// Under /api/ the route is served like Collie's API: same-origin requests
// by a signed-in user only. Elsewhere it is public, unless SignedIn is set:
// then it answers only the signed-in user's own pages, and isn't cached by
// shared caches. Current and Actor say who is asking.
type Route struct {
	Pattern  string
	Handler  http.Handler
	SignedIn bool
}

// Current is the signed-in user r comes from (zero on a public route).
func Current(r *http.Request) auth.User { return current(r) }

// Actor is who r comes from, as the session package records it.
func Actor(r *http.Request) session.Actor { return actor(r) }

// Verified says whether r's user recently confirmed it's them with their
// passkey, as changes that reach beyond their containers require (or
// needn't: signed in with the setup token, before any passkey exists, or
// without sign-in).
func Verified(r *http.Request) bool {
	if legacy, _ := r.Context().Value(legacyKey).(bool); legacy {
		return true // setup: no passkey exists yet, the setup token is the only key
	}
	if c, _ := r.Context().Value(confirmedKey).(bool); c {
		return true // ServeAs's caller checked
	}
	// (A signed-in user always has a passkey: the last one can't be
	// removed. Without one there would be nothing to check, so nothing
	// passes after the check made by signing in has gone stale.)
	sess, _ := r.Context().Value(sessionKey).(auth.Session)
	return sess.Verified()
}

func (s *Server) addedRoutes() {
	for _, rt := range s.opt.Routes {
		h := rt.Handler
		if rt.SignedIn && !strings.HasPrefix(patternPath(rt.Pattern), "/api/") {
			h = s.signedInOnly(h)
		}
		s.mux.Handle(rt.Pattern, h)
	}
}

// patternPath is the path of a ServeMux pattern ("GET /a/{x}" → "/a/{x}";
// a pattern with a host keeps it in front of the path).
func patternPath(p string) string {
	if i := strings.IndexByte(p, ' '); i >= 0 {
		p = strings.TrimLeft(p[i+1:], " \t")
	}
	return p
}

// signedInOnly serves h like the API: to same-origin requests of a
// signed-in user, with who it is in the request's context.
func (s *Server) signedInOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.sameOrigin(r) {
			httpError(w, http.StatusForbidden, "cross-origin request rejected")
			return
		}
		if !s.screenSetupToken(w, r) {
			return
		}
		u, sess, secret, legacy, ok := s.identify(r)
		if !ok {
			httpError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if sess.Renewed {
			s.setSessionCookie(w, r, secret)
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, sessKey, sess.Hash)
		ctx = context.WithValue(ctx, sessionKey, sess)
		ctx = context.WithValue(ctx, legacyKey, legacy)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Add("Vary", "Cookie")
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// addedState puts Options.State's fields for u into st, leaving Collie's
// own alone.
func (s *Server) addedState(u auth.User, st map[string]any) {
	if s.opt.State == nil {
		return
	}
	for k, v := range s.opt.State(u) {
		if _, taken := st[k]; !taken && v != nil {
			st[k] = v
		}
	}
}
