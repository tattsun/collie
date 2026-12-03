package awssso

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// State is what Collie keeps for an account that signs in to AWS (a 0600
// file next to the account's): where to sign in, and the sign-in.
type State struct {
	Config
	Registration *Registration `json:"registration,omitempty"` // SSO
	Token        *Token        `json:"token,omitempty"`        // SSO
	Login        *LoginToken   `json:"login,omitempty"`        // console sign-in
	SignedInAt   time.Time     `json:"signedInAt,omitzero"`
	// EndedAt is when Collie found the sign-in over: the person has to
	// sign in again.
	EndedAt time.Time `json:"endedAt,omitzero"`
	// CheckedAt is when Collie last found the sign-in good (it renewed it
	// or got credentials with it).
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	// LengthSec is how long the last sign-in lasted, as far as Collie could
	// tell (0: not known; -1: longer than Collie expected).
	LengthSec int64 `json:"lengthSec,omitempty"`
	// WarnedAt: the person was told this sign-in ends soon. NotifiedAt:
	// they were told the account needs a sign-in (once until they sign in).
	WarnedAt   time.Time `json:"warnedAt,omitzero"`
	NotifiedAt time.Time `json:"notifiedAt,omitzero"`
	// RoleError is why AWS last refused the role (its error code and
	// message, see Detail), until it next gives credentials for it;
	// RoleSession is the role session name Collie asked for then (console
	// sign-ins: trust policies may set conditions on it).
	RoleError   string `json:"roleError,omitempty"`
	RoleSession string `json:"roleSession,omitempty"`
	// BedrockRegion is the region the account calls Bedrock in (the Store
	// fills it in from the account's settings; it isn't kept here). A
	// console sign-in assumes the role there, as the AWS CLI calls STS in
	// the region of the profile it runs with.
	BedrockRegion string `json:"-"`
}

// Sign-in statuses, as the UI shows them.
const (
	StatusSignedIn  = "signed-in"
	StatusSignedOut = "signed-out" // never signed in (or the settings changed)
	StatusEnded     = "ended"      // the SSO session ended: sign in again
)

func (s State) Status() string {
	switch {
	case s.signedIn() && s.EndedAt.IsZero():
		return StatusSignedIn
	case !s.EndedAt.IsZero():
		return StatusEnded
	}
	return StatusSignedOut
}

func (s State) signedIn() bool {
	if s.IsLogin() {
		return s.Login != nil
	}
	return s.Token != nil
}

// EndsAt is when the sign-in is expected to end, if Collie can tell: as
// long after the sign-in as the last one lasted, or, for an IAM user
// signed in with console credentials, AWS's default of 12 hours.
func (s State) EndsAt() time.Time {
	if s.Status() != StatusSignedIn || s.SignedInAt.IsZero() || s.LengthSec < 0 {
		return time.Time{}
	}
	d := time.Duration(s.LengthSec) * time.Second
	if d == 0 {
		if !s.IsLogin() || s.Login == nil || !IAMUser(s.Login.Identity) {
			return time.Time{}
		}
		d = DefaultLoginLength
	}
	return s.SignedInAt.Add(d)
}

// DefaultLoginLength is how long AWS keeps an IAM user's console sign-in
// for tools unless an administrator set another sign-in duration.
const DefaultLoginLength = 12 * time.Hour

// Store keeps each account's State.
type Store interface {
	// LoadSSO returns an error wrapping os.ErrNotExist when the account
	// doesn't sign in to AWS.
	LoadSSO(uid, accountID string) (State, error)
	// SaveSSO fails when the account is gone (or no longer signs in to AWS
	// the same way).
	SaveSSO(uid, accountID string, st State) error
	// SignIns lists the accounts that sign in to AWS, as {uid, account}.
	SignIns() [][2]string
}

// Broker hands out role credentials for accounts that sign in to AWS,
// renewing the sign-in as needed.
type Broker struct {
	Client *Client
	Store  Store
	// OnEnded, if set, hears that an account needs a sign-in: its sign-in
	// turned out to be over, or something (a scheduled run) needed one.
	// Once until the account signs in again.
	OnEnded func(uid, accountID string)
	// OnEnding, if set, hears that an account's sign-in is expected to end
	// within WarnBefore (once per sign-in).
	OnEnding func(uid, accountID string, at time.Time)
	// SessionName, if set, gives a user's login name, for the role
	// sessions of console sign-ins as a role that don't set a name
	// (collie-<login name>; an IAM user's are named after the user).
	SessionName func(uid string) string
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
	// ErrRole: AWS refused the role in the settings.
	ErrRole = errors.New("AWS refused the role in this account's settings")
)

const (
	// A token this close to its end is refreshed first.
	refreshWindow = 15 * time.Minute
	// A console sign-in's own credentials (15 minutes long) are renewed
	// this close to their end.
	loginRefreshAhead = 3 * time.Minute
	// Credentials handed out last at least this long. Claude Code asks
	// again five minutes before they expire; permission sets last an
	// hour at least, and so do the roles Collie assumes.
	minCredsLeft = 20 * time.Minute
	// How long the role credentials of a console sign-in last: 0 asks for
	// AWS's default, an hour, as the AWS CLI does. That is the most a role
	// session that assumes a role can get, and keeps what's handed out
	// short.
	roleDuration = 0
	// WarnBefore is how long before a sign-in's expected end its owner
	// hears about it.
	WarnBefore = time.Hour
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
// when AWS refuses the role, other errors when AWS can't be reached.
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
	var cr Credentials
	if st.IsLogin() {
		cr, err = b.loginCredentials(ctx, uid, id, &st)
	} else {
		cr, err = b.ssoCredentials(ctx, uid, id, &st)
	}
	if errors.Is(err, ErrRole) {
		// Kept for the account's page, where its owner looks next.
		why, sent := Detail(err), ""
		if st.IsLogin() {
			sent = b.roleRequest(uid, st).SessionName
		}
		if why != st.RoleError || sent != st.RoleSession {
			st.RoleError, st.RoleSession = why, sent
			_ = b.Store.SaveSSO(uid, id, st)
		}
	}
	if err != nil {
		return Credentials{}, err
	}
	if now.Sub(st.CheckedAt) > 5*time.Minute || st.RoleError != "" {
		st.CheckedAt, st.RoleError, st.RoleSession = now, "", ""
		_ = b.Store.SaveSSO(uid, id, st)
	}
	b.setCreds(k, &cached{cfg: st.Config, signedIn: st.SignedInAt, c: cr})
	b.noteIssued(k, cr)
	return cr, nil
}

func (b *Broker) ssoCredentials(ctx context.Context, uid, id string, st *State) (Credentials, error) {
	refreshed := false
	if st.Token.ExpiresAt.Sub(b.clock()) < refreshWindow {
		if err := b.refresh(ctx, uid, id, st); err != nil {
			return Credentials{}, err
		}
		refreshed = true
	}
	cr, err := b.Client.RoleCredentials(ctx, st.Region, st.Token.AccessToken, st.AccountID, st.RoleName)
	if status(err) == 401 && !refreshed {
		// Revoked early, or the clock is off: one refresh, then again.
		st.Token.ExpiresAt = time.Time{}
		if err := b.refresh(ctx, uid, id, st); err != nil {
			return Credentials{}, err
		}
		cr, err = b.Client.RoleCredentials(ctx, st.Region, st.Token.AccessToken, st.AccountID, st.RoleName)
	}
	switch {
	case err == nil:
		return cr, nil
	case status(err) == 401:
		return Credentials{}, b.end(uid, id, st)
	case status(err) == 403 || status(err) == 404:
		return Credentials{}, fmt.Errorf("%w (role %s in account %s): %w", ErrRole, st.RoleName, st.AccountID, err)
	}
	return Credentials{}, err
}

// loginCredentials assumes the role with the console sign-in's own
// credentials, renewing those first if they are about to expire.
func (b *Broker) loginCredentials(ctx context.Context, uid, id string, st *State) (Credentials, error) {
	refreshed := false
	if st.Login.Creds.Expiration.Sub(b.clock()) < loginRefreshAhead {
		if err := b.refreshLogin(ctx, uid, id, st); err != nil {
			return Credentials{}, err
		}
		refreshed = true
	}
	req := b.roleRequest(uid, *st)
	region := stsRegion(*st)
	cr, err := b.Client.AssumeRole(ctx, region, st.Login.Creds, req)
	if callerInvalid(err) && !refreshed {
		st.Login.Creds.Expiration = time.Time{}
		if err := b.refreshLogin(ctx, uid, id, st); err != nil {
			return Credentials{}, err
		}
		cr, err = b.Client.AssumeRole(ctx, region, st.Login.Creds, req)
	}
	if err == nil {
		return cr, nil
	}
	if why := Detail(err); why != "" && why != st.RoleError {
		// What AWS said, with what Collie asked (never credentials), once
		// per change: agents ask again and again.
		log.Printf("aws sign-in: AssumeRole for %s's account %s failed: identity %s, sign-in region %s, STS %s, role %s, session name %s: %s",
			uid, id, st.Identity(), st.SignInRegion, b.Client.base("sts", region), st.RoleARN, req.SessionName, why)
	}
	switch {
	case is(err, "RegionDisabledException"):
		return Credentials{}, fmt.Errorf("%w: AWS STS is turned off in %s for this AWS account: %w", ErrRole, region, err)
	case callerInvalid(err):
		// Still, with credentials just renewed: not the role's doing.
		return Credentials{}, fmt.Errorf("%w; check the server's clock", err)
	case is(err, "Throttling", "ThrottlingException", "RequestLimitExceeded") || status(err) == 0 || status(err) >= 500:
		return Credentials{}, err // try again later
	case status(err) >= 400:
		// AccessDenied says which identity, and whether a policy denied
		// it, none allowed it or the role's trust policy didn't (one that
		// requires MFA, say: Collie can't send an MFA code); others, such
		// as ValidationError, say what was wrong with the request.
		return Credentials{}, fmt.Errorf("%w (%s): %w", ErrRole, st.RoleARN, err)
	}
	return Credentials{}, err
}

// stsRegion is where a console sign-in assumes its role: the account's
// Bedrock region, as the AWS CLI calls STS (always at a regional
// endpoint) in the region of the profile it runs with; else the sign-in
// region.
func stsRegion(st State) string {
	if ValidSignInRegion(st.BedrockRegion) {
		return st.BedrockRegion
	}
	return st.SignInRegion
}

// roleRequest is what Collie asks STS for. With no session name in the
// settings, the role session is named after the IAM user who signed in:
// trust policies often require that (sts:RoleSessionName equal to
// ${aws:username}), and CloudTrail shows who it was. A sign-in as a role
// has no user name: then it is collie- and the person's login name.
func (b *Broker) roleRequest(uid string, st State) RoleRequest {
	c := st.Config
	name := c.SessionName
	if name == "" {
		name = iamUserName(st.Identity())
	}
	if name == "" {
		login := uid
		if b.SessionName != nil {
			if n := b.SessionName(uid); n != "" {
				login = n
			}
		}
		name = RoleSessionName(login)
	}
	return RoleRequest{RoleARN: c.RoleARN, SessionName: name, ExternalID: c.ExternalID, Duration: roleDuration}
}

// iamUserName is the user name in an IAM user's ARN
// (arn:aws:iam::123456789012:user/path/name: name, what ${aws:username}
// is), or "" for other identities and names a role session can't have.
func iamUserName(arn string) string {
	p := strings.SplitN(arn, ":", 6)
	if len(p) != 6 || p[0] != "arn" || p[2] != "iam" || !strings.HasPrefix(p[5], "user/") {
		return ""
	}
	name := p[5][strings.LastIndexByte(p[5], '/')+1:]
	if !sessionNameRe.MatchString(name) {
		return ""
	}
	return name
}

// RoleSessionName is the role session's name for a Collie user who signs
// in as a role: what CloudTrail shows as who used the role.
func RoleSessionName(login string) string {
	var b strings.Builder
	b.WriteString("collie-")
	for _, r := range login {
		if b.Len() >= 64 {
			break
		}
		switch {
		case r < 128 && (r == '_' || r == '+' || r == '=' || r == ',' || r == '.' || r == '@' || r == '-' ||
			'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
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
	st.Token, st.CheckedAt = &tok, now
	return b.Store.SaveSSO(uid, id, *st)
}

// refreshLogin renews a console sign-in's credentials, and saves the new
// refresh token at once: the old one no longer works.
func (b *Broker) refreshLogin(ctx context.Context, uid, id string, st *State) error {
	now := b.clock()
	tok, err := b.Client.RefreshLogin(ctx, st.SignInRegion, *st.Login)
	switch {
	case err == nil:
	case loginOver(err):
		return b.end(uid, id, st)
	case st.Login.Creds.Expiration.After(now.Add(time.Minute)):
		return nil // AWS can't be reached: the current ones do for now
	default:
		return err
	}
	st.Login, st.CheckedAt = &tok, now
	return b.Store.SaveSSO(uid, id, *st)
}

// end marks the account's sign-in as over, forgets its tokens and tells
// OnEnded (unless its owner has been told already). It notes how long the
// sign-in lasted, when Collie saw it good shortly before.
func (b *Broker) end(uid, id string, st *State) error {
	now := b.clock()
	if !st.SignedInAt.IsZero() && !st.CheckedAt.IsZero() && now.Sub(st.CheckedAt) <= learnWithin {
		st.LengthSec = int64(st.CheckedAt.Sub(st.SignedInAt).Round(time.Minute) / time.Second)
	}
	st.Token, st.Login = nil, nil // (the SSO registration stays: a new sign-in makes another)
	st.EndedAt = now
	tell := st.NotifiedAt.IsZero()
	if tell {
		st.NotifiedAt = now
	}
	b.setCreds(key(uid, id), nil)
	if err := b.Store.SaveSSO(uid, id, *st); err != nil {
		return err
	}
	if tell && b.OnEnded != nil {
		go b.OnEnded(uid, id)
	}
	return ErrSignIn
}

// learnWithin: a sign-in found over at most this long after Collie last
// saw it good tells how long sign-ins last (Collie checks them every few
// minutes while it runs; a console sign-in's credentials last 15).
const learnWithin = 30 * time.Minute

// Remind tells the account's owner that it needs a sign-in (a scheduled
// run was skipped for it), unless they've been told since it last ended.
func (b *Broker) Remind(uid, id string) {
	l := b.lock(uid, id)
	l.Lock()
	defer l.Unlock()
	st, err := b.Store.LoadSSO(uid, id)
	if err != nil || st.Status() == StatusSignedIn || !st.NotifiedAt.IsZero() {
		return
	}
	st.NotifiedAt = b.clock()
	if b.Store.SaveSSO(uid, id, st) == nil && b.OnEnded != nil {
		go b.OnEnded(uid, id)
	}
}

// CheckAll looks after every account's sign-in (Collie calls it every few
// minutes): see check.
func (b *Broker) CheckAll(ctx context.Context) {
	for _, a := range b.Store.SignIns() {
		if ctx.Err() != nil {
			return
		}
		c, cancel := context.WithTimeout(ctx, time.Minute)
		b.check(c, a[0], a[1])
		cancel()
	}
}

// check renews an account's sign-in when it's about to need it, which
// finds a sign-in that ended soon after it did (its owner hears at once,
// not when an agent next needs it), and warns the owner WarnBefore its
// expected end.
func (b *Broker) check(ctx context.Context, uid, id string) {
	l := b.lock(uid, id)
	l.Lock()
	defer l.Unlock()
	st, err := b.Store.LoadSSO(uid, id)
	if err != nil || st.Status() != StatusSignedIn {
		return
	}
	now := b.clock()
	if st.IsLogin() {
		if st.Login.Creds.Expiration.Sub(now) < loginRefreshAhead+checkEvery {
			err = b.refreshLogin(ctx, uid, id, &st)
		}
	} else if st.Token.ExpiresAt.Sub(now) < refreshWindow+checkEvery {
		err = b.refresh(ctx, uid, id, &st)
	}
	if err != nil || st.Status() != StatusSignedIn {
		return
	}
	end := st.EndsAt()
	switch {
	case end.IsZero():
	case st.CheckedAt.After(end.Add(10 * time.Minute)):
		// It lasts longer than Collie thought (an administrator changed
		// the duration): no more guesses until it ends.
		st.LengthSec = -1
		_ = b.Store.SaveSSO(uid, id, st)
	case end.Sub(now) <= WarnBefore && end.After(now) && st.WarnedAt.IsZero():
		st.WarnedAt = now
		if b.Store.SaveSSO(uid, id, st) == nil && b.OnEnding != nil {
			go b.OnEnding(uid, id, end)
		}
	}
}

// checkEvery is how often Collie runs CheckAll.
const checkEvery = 5 * time.Minute

// CheckEvery is how often to call CheckAll.
func (b *Broker) CheckEvery() time.Duration { return checkEvery }

// SignIn is a sign-in on its way. With IAM Identity Center, Begin returns
// the link to show (Device) and Wait stores the sign-in once the person
// approves; with console credentials, Begin returns the page to open
// (Login) and Finish stores it with the code the person pastes.
type SignIn struct {
	b       *Broker
	uid, id string
	key     string // the settings' SignInKey when it began
	reg     Registration
	Device  Device
	Login   *LoginRequest
}

// Begin starts signing an account in with its stored settings. Each SSO
// sign-in registers Collie with Identity Center anew: refresh tokens are
// bound to the registration, which lasts about 90 days, as long as the
// longest session. What a sign-in makes is stored only once it succeeds,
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
	in := &SignIn{b: b, uid: uid, id: id, key: st.SignInKey()}
	if st.IsLogin() {
		req, err := b.Client.StartLogin(st.SignInRegion)
		if err != nil {
			return nil, err
		}
		in.Login = &req
		return in, nil
	}
	in.reg, err = b.Client.Register(ctx, st.Region, clientName(b.clock()))
	if err != nil {
		return nil, err
	}
	in.Device, err = b.Client.StartDevice(ctx, in.reg, st.StartURL)
	if err != nil {
		return nil, err
	}
	return in, nil
}

// Wait waits for the approval of an SSO sign-in and stores it. The
// settings must not have changed meanwhile.
func (s *SignIn) Wait(ctx context.Context) error {
	if s.Login != nil {
		return errors.New("this sign-in waits for a code")
	}
	tok, err := s.b.Client.PollToken(ctx, s.reg, s.Device)
	if err != nil {
		return err
	}
	return s.store(func(st *State) { st.Registration, st.Token, st.Login = &s.reg, &tok, nil })
}

// Finish trades the code the person pasted for a console sign-in and
// stores it. The settings must not have changed meanwhile.
func (s *SignIn) Finish(ctx context.Context, pasted string) error {
	if s.Login == nil {
		return errors.New("this sign-in takes no code")
	}
	code, err := ParseLoginCode(pasted, s.Login.state)
	if err != nil {
		return err
	}
	tok, err := s.b.Client.FinishLogin(ctx, *s.Login, code)
	if err != nil {
		return err
	}
	return s.store(func(st *State) { st.Login, st.Registration, st.Token = &tok, nil, nil })
}

func (s *SignIn) store(set func(*State)) error {
	l := s.b.lock(s.uid, s.id)
	l.Lock()
	defer l.Unlock()
	st, err := s.b.Store.LoadSSO(s.uid, s.id)
	if err != nil {
		return err
	}
	if st.SignInKey() != s.key {
		return errors.New("the account's AWS settings changed during the sign-in: start again")
	}
	set(&st)
	now := s.b.clock()
	st.SignedInAt, st.CheckedAt = now, now
	st.EndedAt, st.WarnedAt, st.NotifiedAt, st.RoleError, st.RoleSession = time.Time{}, time.Time{}, time.Time{}, "", ""
	s.b.setCreds(key(s.uid, s.id), nil)
	return s.b.Store.SaveSSO(s.uid, s.id, st)
}

// Identity is who an account is signed in as, if Collie knows (a console
// sign-in's IAM user or role session).
func (s State) Identity() string {
	if s.Login != nil {
		return s.Login.Identity
	}
	return ""
}

// Forget drops what the broker holds for an account (deleted, or its
// settings changed).
func (b *Broker) Forget(uid, id string) { b.setCreds(key(uid, id), nil) }
