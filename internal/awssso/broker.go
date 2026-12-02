package awssso

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// State is what Collie keeps for an account that signs in with SSO (a
// 0600 file next to the account's): where to sign in, and the sign-in.
type State struct {
	Config
	Registration *Registration `json:"registration,omitempty"`
	Token        *Token        `json:"token,omitempty"`
	SignedInAt   time.Time     `json:"signedInAt,omitzero"`
	// EndedAt is when Collie found the sign-in over: the person has to
	// sign in again.
	EndedAt time.Time `json:"endedAt,omitzero"`
}

// Sign-in statuses, as the UI shows them.
const (
	StatusSignedIn  = "signed-in"
	StatusSignedOut = "signed-out" // never signed in (or the settings changed)
	StatusEnded     = "ended"      // the SSO session ended: sign in again
)

func (s State) Status() string {
	switch {
	case s.Token != nil && s.EndedAt.IsZero():
		return StatusSignedIn
	case !s.EndedAt.IsZero():
		return StatusEnded
	}
	return StatusSignedOut
}

// Store keeps each account's State.
type Store interface {
	// LoadSSO returns an error wrapping os.ErrNotExist when the account
	// doesn't sign in with SSO.
	LoadSSO(uid, accountID string) (State, error)
	// SaveSSO fails when the account is gone (or no longer uses SSO).
	SaveSSO(uid, accountID string, st State) error
}

// Broker hands out role credentials for accounts that sign in with SSO,
// refreshing the SSO token as needed.
type Broker struct {
	Client *Client
	Store  Store
	// OnEnded, if set, hears that an account's sign-in turned out to be
	// over (once per sign-in).
	OnEnded func(uid, accountID string)
	// now stands in for time.Now (tests).
	now func() time.Time

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	creds  map[string]cached
	issued map[string][]Credentials // newest first
}

type cached struct {
	cfg      Config
	signedIn time.Time
	c        Credentials
}

var (
	// ErrSignIn: the account has no valid sign-in.
	ErrSignIn = errors.New("the AWS sign-in for this account has ended: sign in again under Account → Agent accounts")
	// ErrRole: Identity Center refused the account and role in the settings.
	ErrRole = errors.New("AWS IAM Identity Center refused the AWS account and role in this account's settings")
)

const (
	// A token this close to its end is refreshed first.
	refreshWindow = 15 * time.Minute
	// Credentials handed out last at least this long. Claude Code asks
	// again five minutes before they expire; permission sets last an
	// hour at least.
	minCredsLeft = 20 * time.Minute
)

func (b *Broker) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

func key(uid, id string) string { return uid + "/" + id }

// lock serializes the work on one account: one refresh at a time, and no
// sign-in saved in the middle of one.
func (b *Broker) lock(uid, id string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.locks == nil {
		b.locks = map[string]*sync.Mutex{}
		b.creds = map[string]cached{}
	}
	l := b.locks[key(uid, id)]
	if l == nil {
		l = &sync.Mutex{}
		b.locks[key(uid, id)] = l
	}
	return l
}

func (b *Broker) cachedCreds(k string) (cached, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.creds[k]
	return c, ok
}

func (b *Broker) setCreds(k string, c *cached) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c == nil {
		delete(b.creds, k)
	} else {
		b.creds[k] = *c
	}
}

// Credentials returns credentials for the account's role, valid for a
// while yet: ErrSignIn when the account has to sign in (again), ErrRole
// when Identity Center refuses the role, other errors when AWS can't be
// reached.
func (b *Broker) Credentials(ctx context.Context, uid, id string) (Credentials, error) {
	l := b.lock(uid, id)
	l.Lock()
	defer l.Unlock()
	st, err := b.Store.LoadSSO(uid, id)
	if err != nil {
		return Credentials{}, err
	}
	if st.Status() != StatusSignedIn {
		return Credentials{}, ErrSignIn
	}
	k, now := key(uid, id), b.clock()
	if c, ok := b.cachedCreds(k); ok && c.cfg == st.Config && c.signedIn.Equal(st.SignedInAt) && c.c.Expiration.Sub(now) > minCredsLeft {
		return c.c, nil
	}
	refreshed := false
	if st.Token.ExpiresAt.Sub(now) < refreshWindow {
		if err := b.refresh(ctx, uid, id, &st); err != nil {
			return Credentials{}, err
		}
		refreshed = true
	}
	cr, err := b.Client.RoleCredentials(ctx, st.Region, st.Token.AccessToken, st.AccountID, st.RoleName)
	if status(err) == 401 && !refreshed {
		// Revoked early, or the clock is off: one refresh, then again.
		st.Token.ExpiresAt = time.Time{}
		if err := b.refresh(ctx, uid, id, &st); err != nil {
			return Credentials{}, err
		}
		cr, err = b.Client.RoleCredentials(ctx, st.Region, st.Token.AccessToken, st.AccountID, st.RoleName)
	}
	switch {
	case err == nil:
	case status(err) == 401:
		return Credentials{}, b.end(uid, id, &st)
	case status(err) == 403 || status(err) == 404:
		return Credentials{}, fmt.Errorf("%w (role %s in account %s)", ErrRole, st.RoleName, st.AccountID)
	default:
		return Credentials{}, err
	}
	b.setCreds(k, &cached{cfg: st.Config, signedIn: st.SignedInAt, c: cr})
	b.noteIssued(k, cr)
	return cr, nil
}

// How many sets of credentials Issued remembers per account, and for how
// long after they expire.
const (
	keepIssued    = 8
	keepIssuedFor = time.Hour
)

func (b *Broker) noteIssued(k string, cr Credentials) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.issued == nil {
		b.issued = map[string][]Credentials{}
	}
	keep := []Credentials{cr}
	for _, c := range b.issued[k] {
		if len(keep) < keepIssued && c.Expiration.Add(keepIssuedFor).After(b.clock()) {
			keep = append(keep, c)
		}
	}
	b.issued[k] = keep
}

// Issued lists the credentials handed out lately for the user's accounts:
// to mask them wherever their agents print them.
func (b *Broker) Issued(uid string) []Credentials {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Credentials
	for k, cs := range b.issued {
		if strings.HasPrefix(k, uid+"/") {
			out = append(out, cs...)
		}
	}
	return out
}

// refresh renews st's access token (and saves it: refresh tokens may be
// single-use). A token that can't be renewed but has not expired yet is
// used as it is.
func (b *Broker) refresh(ctx context.Context, uid, id string, st *State) error {
	now := b.clock()
	stillValid := st.Token.ExpiresAt.After(now.Add(time.Minute))
	if st.Token.RefreshToken == "" || st.Registration == nil || !st.Registration.ExpiresAt.After(now) {
		if stillValid {
			return nil
		}
		return b.end(uid, id, st)
	}
	tok, err := b.Client.Refresh(ctx, *st.Registration, st.Token.RefreshToken)
	switch {
	case err == nil:
	case stillValid:
		return nil // try again next time
	case signInOver(err):
		return b.end(uid, id, st)
	default:
		return err
	}
	st.Token = &tok
	if err := b.Store.SaveSSO(uid, id, *st); err != nil {
		return err
	}
	return nil
}

// end marks the account's sign-in as over, forgets its tokens and tells
// OnEnded.
func (b *Broker) end(uid, id string, st *State) error {
	st.Token = nil
	st.EndedAt = b.clock()
	b.setCreds(key(uid, id), nil)
	if err := b.Store.SaveSSO(uid, id, *st); err != nil {
		return err
	}
	if b.OnEnded != nil {
		go b.OnEnded(uid, id)
	}
	return ErrSignIn
}

// SignIn runs the device authorization for an account: Begin returns the
// link to show, Wait stores the sign-in once the person approves.
type SignIn struct {
	b        *Broker
	uid, id  string
	startURL string
	reg      Registration
	Device   Device
}

// Begin starts signing an account in with its stored settings. Each
// sign-in registers Collie with Identity Center anew: refresh tokens are
// bound to the registration, which lasts about 90 days, as long as the
// longest session. The registration is stored only with the token it got,
// so a sign-in that goes no further leaves the current one as it is.
func (b *Broker) Begin(ctx context.Context, uid, id string) (*SignIn, error) {
	l := b.lock(uid, id)
	l.Lock()
	st, err := b.Store.LoadSSO(uid, id)
	l.Unlock()
	if err != nil {
		return nil, err
	}
	if _, err := st.Config.Normalize(); err != nil {
		return nil, err
	}
	reg, err := b.Client.Register(ctx, st.Region, clientName(b.clock()))
	if err != nil {
		return nil, err
	}
	d, err := b.Client.StartDevice(ctx, reg, st.StartURL)
	if err != nil {
		return nil, err
	}
	return &SignIn{b: b, uid: uid, id: id, startURL: st.StartURL, reg: reg, Device: d}, nil
}

// Wait waits for the approval and stores the new sign-in. The settings
// must not have changed meanwhile.
func (s *SignIn) Wait(ctx context.Context) error {
	tok, err := s.b.Client.PollToken(ctx, s.reg, s.Device)
	if err != nil {
		return err
	}
	l := s.b.lock(s.uid, s.id)
	l.Lock()
	defer l.Unlock()
	st, err := s.b.Store.LoadSSO(s.uid, s.id)
	if err != nil {
		return err
	}
	if st.Region != s.reg.Region || st.StartURL != s.startURL {
		return errors.New("the account's SSO settings changed during the sign-in: start again")
	}
	st.Registration, st.Token = &s.reg, &tok
	st.SignedInAt, st.EndedAt = s.b.clock(), time.Time{}
	s.b.setCreds(key(s.uid, s.id), nil)
	return s.b.Store.SaveSSO(s.uid, s.id, st)
}

// Forget drops what the broker holds for an account (deleted, or its
// settings changed).
func (b *Broker) Forget(uid, id string) { b.setCreds(key(uid, id), nil) }
