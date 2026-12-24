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

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/awssso"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
)

// AWS sign-in for a Bedrock account, without a terminal. With IAM Identity
// Center, Collie runs its device authorization: the browser gets the
// verification link and the code to compare. With console credentials (as
// `aws login --remote` does), the browser gets AWS's sign-in page and
// sends back the code AWS shows after it; Collie exchanges it with the
// proof only it has (PKCE, and the key the sign-in is bound to). Either
// way the browser never gets a token: they go straight from AWS into the
// account's file on the server.

func (s *Server) awsLoginRoutes(mx *http.ServeMux) {
	mx.HandleFunc("POST /api/me/claude/accounts/{id}/aws-login", s.startAWSLogin)
	mx.HandleFunc("GET /api/me/claude/aws-login/{lid}", s.getAWSLogin)
	mx.HandleFunc("POST /api/me/claude/aws-login/{lid}/code", s.finishAWSLogin)
	mx.HandleFunc("DELETE /api/me/claude/aws-login/{lid}", s.cancelAWSLogin)
}

// How long a sign-in may wait for the person at most (AWS's device codes
// last 10 minutes).
const awsLoginTTL = 15 * time.Minute

// awsCodeTries is how many pasted texts that aren't this sign-in's code a
// console sign-in takes before it has to start over.
const awsCodeTries = 5

type awsLogin struct {
	id, uid, account string
	cancel           context.CancelFunc
	who              session.Actor // who started it, for the audit log
	in               *awssso.SignIn

	finishing sync.Mutex // one code at a time
	tries     int

	mu       sync.Mutex
	state    string // link | code | done | error
	url      string // AWS's verification page (link: with the code filled in), or its sign-in page (code)
	userCode string
	expires  time.Time
	// reason an error (or a done with a warning, or a code to paste again)
	// is shown for: denied | expired | role | config | network | failed;
	// with console credentials also code | other | permission | refused
	reason string
	// detail is what AWS said, when it refused the role ("Code: message"),
	// and session the role session name Collie asked for.
	detail, session string
}

func (l *awsLogin) snapshot() map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	host := ""
	if u, err := neturl.Parse(l.url); err == nil {
		host = u.Hostname()
	}
	v := map[string]any{"id": l.id, "state": l.state, "url": l.url, "host": host, "userCode": l.userCode, "reason": l.reason, "detail": l.detail, "sessionName": l.session}
	if !l.expires.IsZero() {
		v["expiresAt"] = l.expires.UnixMilli()
	}
	return v
}

// signedIn ends a sign-in that went through: reason, detail and session
// say if AWS then refused the role (see signedInToAWS).
func (l *awsLogin) signedIn(reason, detail, session string) {
	l.mu.Lock()
	l.state, l.reason, l.detail, l.session = "done", reason, detail, session
	l.mu.Unlock()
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
	case errors.Is(err, awssso.ErrBadCode):
		return "code"
	case errors.Is(err, awssso.ErrOtherSignIn):
		return "other"
	case errors.Is(err, awssso.ErrNoPermission):
		return "permission"
	case errors.Is(err, awssso.ErrRefused):
		return "refused" // AWS turned the sign-in down: see the docs
	case errors.Is(err, awssso.ErrDenied):
		return "denied"
	case errors.Is(err, awssso.ErrDeviceExpired), errors.Is(err, awssso.ErrCodeExpired), errors.Is(err, context.DeadlineExceeded):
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
	l := &awsLogin{id: newLoginID(), uid: uid, account: account, who: actor(r)}
	ctx, cancel := context.WithTimeout(context.Background(), awsLoginTTL)
	l.cancel = cancel
	begin, bcancel := context.WithTimeout(r.Context(), 30*time.Second)
	in, err := b.Begin(begin, uid, account)
	bcancel()
	if errors.Is(err, os.ErrNotExist) {
		cancel()
		httpError(w, 404, "this account doesn't sign in to AWS")
		return
	}
	if err != nil {
		cancel()
		log.Printf("aws sign-in: sign-in for %s's account %s: %v", uid, account, err)
		l.set("error", awsReason(err))
		writeJSON(w, l.snapshot())
		return
	}
	if in.Login != nil {
		// The person signs in on AWS's page and pastes the code it shows.
		l.in, l.state, l.url, l.expires = in, "code", in.Login.URL, time.Now().Add(awsLoginTTL)
		s.awsLogins.put(l)
		context.AfterFunc(ctx, func() {
			l.mu.Lock()
			if l.state == "code" {
				l.state, l.reason = "error", "expired"
			}
			l.mu.Unlock()
			time.AfterFunc(2*time.Minute, func() { s.awsLogins.drop(l) })
		})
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
		l.signedIn(s.signedInToAWS(l))
	}()
	writeJSON(w, l.snapshot())
}

// finishAWSLogin takes the code AWS's sign-in page showed (or that page's
// address) for a console sign-in.
func (s *Server) finishAWSLogin(w http.ResponseWriter, r *http.Request) {
	l, found := s.awsLogins.get(r.PathValue("lid"), current(r).ID)
	if !found || l.in == nil {
		httpError(w, 404, "not found")
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		httpError(w, 400, err.Error())
		return
	}
	l.finishing.Lock()
	defer l.finishing.Unlock()
	l.mu.Lock()
	state := l.state
	l.mu.Unlock()
	if state != "code" {
		writeJSON(w, l.snapshot())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	err := l.in.Finish(ctx, in.Code)
	cancel()
	// (The state is set before l.cancel, which ends a sign-in still
	// waiting for its code as expired.)
	switch {
	case err == nil:
		l.signedIn(s.signedInToAWS(l))
		l.cancel()
	case errors.Is(err, awssso.ErrBadCode) || errors.Is(err, awssso.ErrOtherSignIn):
		// Pasted the wrong thing: again, a few times.
		if l.tries++; l.tries < awsCodeTries {
			l.set("code", awsReason(err))
			break
		}
		l.set("error", awsReason(err))
		l.cancel()
	default:
		if reason := awsReason(err); reason == "network" || reason == "failed" {
			log.Printf("aws sign-in: code for %s's account %s: %v", l.uid, l.account, err)
		}
		l.set("error", awsReason(err))
		l.cancel()
	}
	writeJSON(w, l.snapshot())
}

// signedInToAWS records a finished sign-in, and checks the role right away
// while the person is here: "role", what AWS said and the role session
// name sent when it refused it, else "".
func (s *Server) signedInToAWS(l *awsLogin) (reason, detail, session string) {
	b := s.m.AWSSSO()
	if s.opt.Audit != nil {
		e := audit.Entry{Action: audit.ClaudeAWSSignIn, Scope: audit.ScopePersonal, Target: "account:" + l.account,
			Actor: l.who.ID, ActorName: l.who.Name, IP: l.who.IP, Device: l.who.Device, Agent: l.who.Agent, Detail: map[string]any{}}
		if st, err := b.Store.LoadSSO(l.uid, l.account); err == nil {
			e.Detail["method"] = st.Method
			if st.IsLogin() {
				e.Detail["identity"], e.Detail["role"] = st.Identity(), st.RoleARN
			} else {
				e.Detail["role"] = st.AccountID + "/" + st.RoleName
			}
		}
		s.opt.Audit.Record(e)
	}
	check, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := b.Credentials(check, l.uid, l.account); errors.Is(err, awssso.ErrRole) {
		st, _ := b.Store.LoadSSO(l.uid, l.account) // Credentials kept the name it sent
		return "role", awssso.Detail(err), st.RoleSession
	} else if err != nil {
		log.Printf("aws sign-in: first credentials for %s's account %s: %v", l.uid, l.account, err)
	}
	return "", "", ""
}

// notifyAWSSignIn tells an account's owner, on each of their devices, that
// its AWS sign-in has ended (the account's name, and nothing else).
func (s *Server) notifyAWSSignIn(uid, accountID string) {
	log.Printf("aws sign-in: the sign-in of %s's account %s has ended", uid, accountID)
	s.pushAWS(uid, accountID, "")
}

// notifyAWSEnding tells an account's owner that its AWS sign-in is
// expected to end soon.
func (s *Server) notifyAWSEnding(uid, accountID string, _ time.Time) {
	s.pushAWS(uid, accountID, "aws-signin-soon")
}

// pushAWS sends an aws-signin push about one of the user's accounts, to
// all of their devices: no open page shows this news by itself.
func (s *Server) pushAWS(uid, accountID, reason string) {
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
		ttl := 24 * time.Hour
		if reason != "" {
			ttl = time.Hour // news only before the end
		}
		msg := push.Message{TTL: ttl, Urgency: "normal", Topic: "aws-signin",
			Payload: mustJSON(pushPayload{Title: clipRunes(name, 120), Status: "aws-signin", Reason: reason, Lang: sub.Lang})}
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
