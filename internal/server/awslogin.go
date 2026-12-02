package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	neturl "net/url"
	"os"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/push"
)

// AWS SSO sign-in for a Bedrock account, without a terminal: Collie runs
// IAM Identity Center's device authorization itself. The browser gets the
// verification link and the code to compare, never a token; the tokens go
// straight from AWS into the account's file on the server.

func (s *Server) awsLoginRoutes(mx *http.ServeMux) {
	mx.HandleFunc("POST /api/me/claude/accounts/{id}/aws-login", s.startAWSLogin)
	mx.HandleFunc("GET /api/me/claude/aws-login/{lid}", s.getAWSLogin)
	mx.HandleFunc("DELETE /api/me/claude/aws-login/{lid}", s.cancelAWSLogin)
}

// How long a sign-in may wait for the person at most (AWS's device codes
// last 10 minutes).
const awsLoginTTL = 15 * time.Minute

type awsLogin struct {
	id, uid, account string
	cancel           context.CancelFunc

	mu       sync.Mutex
	state    string // link | done | error
	url      string // AWS's verification page, with the code filled in
	userCode string
	expires  time.Time
	// reason an error (or a done with a warning) is shown for:
	// denied | expired | role | config | network | failed
	reason string
}

func (l *awsLogin) snapshot() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	host := ""
	if u, err := neturl.Parse(l.url); err == nil {
		host = u.Hostname()
	}
	v := map[string]any{"id": l.id, "state": l.state, "url": l.url, "host": host, "userCode": l.userCode, "reason": l.reason}
	if !l.expires.IsZero() {
		v["expiresAt"] = l.expires.UnixMilli()
	}
	return v
}

func (l *awsLogin) set(state, reason string) {
	l.mu.Lock()
	l.state, l.reason = state, reason
	l.mu.Unlock()
}

type awsLogins struct {
	mu sync.Mutex
	m  map[string]*awsLogin
}

func (c *awsLogins) put(l *awsLogin) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]*awsLogin{}
	}
	// One sign-in per account at a time: a new one replaces the old.
	for id, o := range c.m {
		if o.uid == l.uid && o.account == l.account {
			o.cancel()
			delete(c.m, id)
		}
	}
	c.m[l.id] = l
}

func (c *awsLogins) get(id, uid string) (*awsLogin, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.m[id]
	if !ok || l.uid != uid {
		return nil, false
	}
	return l, true
}

func (c *awsLogins) drop(l *awsLogin) {
	c.mu.Lock()
	if c.m[l.id] == l {
		delete(c.m, l.id)
	}
	c.mu.Unlock()
}

// awsReason sorts a failure into what the UI explains.
func awsReason(err error) string {
	var ae *awssso.Error
	switch {
	case errors.Is(err, awssso.ErrDenied):
		return "denied"
	case errors.Is(err, awssso.ErrDeviceExpired), errors.Is(err, context.DeadlineExceeded):
		return "expired"
	case errors.Is(err, awssso.ErrRole):
		return "role"
	case errors.Is(err, awssso.ErrUnreachable):
		return "network"
	case errors.As(err, &ae) && ae.Status >= 400 && ae.Status < 500:
		return "config" // most often a start URL that isn't in that region
	}
	return "failed"
}

func (s *Server) startAWSLogin(w http.ResponseWriter, r *http.Request) {
	b := s.m.AWSSSO()
	if b == nil {
		httpError(w, 400, "isolation is not available")
		return
	}
	uid, account := current(r).ID, r.PathValue("id")
	l := &awsLogin{id: newLoginID(), uid: uid, account: account}
	ctx, cancel := context.WithTimeout(context.Background(), awsLoginTTL)
	l.cancel = cancel
	begin, bcancel := context.WithTimeout(r.Context(), 30*time.Second)
	in, err := b.Begin(begin, uid, account)
	bcancel()
	if errors.Is(err, os.ErrNotExist) {
		cancel()
		httpError(w, 404, "this account doesn't sign in with AWS SSO")
		return
	}
	if err != nil {
		cancel()
		log.Printf("aws sso: sign-in for %s's account %s: %v", uid, account, err)
		l.set("error", awsReason(err))
		writeJSON(w, l.snapshot())
		return
	}
	l.state, l.url, l.userCode, l.expires = "link", in.Device.URL, in.Device.UserCode, in.Device.ExpiresAt
	s.awsLogins.put(l)
	go func() {
		defer cancel()
		// Kept a little longer, for the browser to see how it ended.
		defer func() { time.AfterFunc(2*time.Minute, func() { s.awsLogins.drop(l) }) }()
		if err := in.Wait(ctx); err != nil {
			if !errors.Is(err, context.Canceled) {
				l.set("error", awsReason(err))
			}
			return
		}
		// Check the account and role right away, while the person is here.
		check, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer ccancel()
		if _, err := b.Credentials(check, uid, account); errors.Is(err, awssso.ErrRole) {
			l.set("done", "role")
			return
		} else if err != nil {
			log.Printf("aws sso: first credentials for %s's account %s: %v", uid, account, err)
		}
		l.set("done", "")
	}()
	writeJSON(w, l.snapshot())
}

// notifyAWSSignIn tells an account's owner, on each of their devices, that
// its AWS sign-in has ended (the account's name, and nothing else).
func (s *Server) notifyAWSSignIn(uid, accountID string) {
	log.Printf("aws sso: the sign-in of %s's account %s has ended", uid, accountID)
	ps := s.opt.Push
	if ps == nil {
		return
	}
	u, found := s.users.User(uid)
	if !found || u.Disabled {
		return
	}
	name := ""
	if sb := s.m.Sandbox(); sb != nil {
		name = sb.AccountName(uid, accountID)
	}
	for _, sub := range ps.ForUser(uid) {
		if sub.Session != "" && !s.opt.NoAuth && !s.users.SessionValid(sub.Session) {
			ps.Remove(sub.UserID, sub.Endpoint)
			continue
		}
		msg := push.Message{TTL: 24 * time.Hour, Urgency: "normal", Topic: "aws-signin",
			Payload: mustJSON(pushPayload{Title: clipRunes(name, 120), Status: "aws-signin", Lang: sub.Lang})}
		go func(sub push.Subscription) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := ps.Send(ctx, sub, msg); err != nil && !errors.Is(err, push.ErrGone) {
				log.Printf("web push: %v", err)
			}
		}(sub)
	}
}

func (s *Server) getAWSLogin(w http.ResponseWriter, r *http.Request) {
	l, found := s.awsLogins.get(r.PathValue("lid"), current(r).ID)
	if !found {
		httpError(w, 404, "not found")
		return
	}
	writeJSON(w, l.snapshot())
}

func (s *Server) cancelAWSLogin(w http.ResponseWriter, r *http.Request) {
	if l, found := s.awsLogins.get(r.PathValue("lid"), current(r).ID); found {
		l.cancel()
		s.awsLogins.drop(l)
	}
	ok(w)
}
