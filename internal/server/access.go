package server

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/cfaccess"
)

// Behind Cloudflare Access (Options.Access), every request must carry a
// valid Access token: Collie's own pages and API, WebSockets and previews
// alike. Access stays the outer door and passkeys the inner one; this check
// makes Collie refuse what reaches it past Access (a host name no Access
// application covers, a policy that lets anyone in, a way around
// Cloudflare). Nothing about the token signs anyone in to Collie.

// throughAccess checks a request's Access token. It returns the request to
// serve, which lasts no longer than the token (long-lived ones, such as
// WebSockets and previews' connections, end when it expires), and a
// function to call when done. ok is false when the request was refused.
func (s *Server) throughAccess(w http.ResponseWriter, r *http.Request) (_ *http.Request, done func(), ok bool) {
	v := s.opt.Access
	if v == nil {
		return r, func() {}, true
	}
	c, err := v.Verify(r.Context(), r.Header.Get(cfaccess.Header))
	if err != nil {
		s.accessDenied(w, r, err)
		return nil, nil, false
	}
	// Cloudflare passes on whatever forwarding headers the client sent;
	// Collie's own address is --public-url, and the browser's address is
	// what Cloudflare saw.
	r.Header.Del("X-Forwarded-Host")
	if isLoopback(r.RemoteAddr) {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))); ip != nil {
			r.Header.Set("X-Forwarded-For", ip.String())
		}
	}
	ctx, cancel := context.WithDeadline(r.Context(), c.Expires.Add(v.Leeway))
	return r.WithContext(ctx), cancel, true
}

// accessGate serves h only to requests that come through Access.
func (s *Server) accessGate(h http.Handler) http.Handler {
	if s.opt.Access == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r, done, ok := s.throughAccess(w, r)
		if !ok {
			return
		}
		defer done()
		h.ServeHTTP(w, r)
	})
}

var accessLog struct {
	sync.Mutex
	last    time.Time
	dropped int
}

func (s *Server) accessDenied(w http.ResponseWriter, r *http.Request, err error) {
	code, msg := http.StatusForbidden, "This Collie only answers requests that come through Cloudflare Access: "+err.Error()+
		". Check that an Access application covers this host name."
	if errors.Is(err, cfaccess.ErrKeys) {
		code, msg = http.StatusServiceUnavailable, "Collie can't check Cloudflare Access sign-ins right now: "+err.Error()
	}
	// One line a minute at most: past Access, anyone may be knocking.
	accessLog.Lock()
	if time.Since(accessLog.last) >= time.Minute {
		more := ""
		if accessLog.dropped > 0 {
			more = " (and " + strconv.Itoa(accessLog.dropped) + " more since the last line)"
		}
		log.Printf("cloudflare access: refused %s %s from %s: %v%s", r.Method, strconv.Quote(r.Host+r.URL.Path), clientIP(r), err, more)
		accessLog.last, accessLog.dropped = time.Now(), 0
	} else {
		accessLog.dropped++
	}
	accessLog.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		httpError(w, code, msg)
		return
	}
	http.Error(w, msg, code)
}
