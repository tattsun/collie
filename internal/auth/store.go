// Package auth holds Collie's users, their passkeys, login sessions,
// invitations and groups, persisted in <data>/auth.json.
//
// The file is also edited by CLI subcommands (e.g. issuing a recovery link)
// while the server runs, so writes take an exclusive file lock and the
// server reloads the file whenever it changed on disk.
package auth

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/ops"
)

const (
	SessionTTL = 30 * 24 * time.Hour
	InviteTTL  = 7 * 24 * time.Hour
	LinkTTL    = 30 * time.Minute // recovery / add-device links
	// VerifyTTL is how recent a passkey check must be for sensitive changes
	// (adding sign-in methods, inviting, managing users, global settings).
	VerifyTTL = 15 * time.Minute
)

type Passkey struct {
	ID        string              `json:"id"` // base64url credential id
	Name      string              `json:"name"`
	CreatedAt int64               `json:"createdAt"`
	LastUsed  int64               `json:"lastUsed,omitempty"`
	Cred      webauthn.Credential `json:"cred"`
	Origin
	// Seen: the user has acknowledged the notice about a passkey someone
	// else's link added (Origin.Via set).
	Seen bool `json:"seen,omitempty"`
}

// Origin says how a passkey came to be, when it was not its user adding
// it themselves (an invitation, a device link or Account).
type Origin struct {
	// Via: ViaRecovery (an admin's recovery link) or ViaServer (a link
	// made on the server with `collie link`).
	Via string `json:"via,omitempty"`
	// By is the admin who made the link, Approved the admin who approved
	// it (see Recovery).
	By       string `json:"viaBy,omitempty"`
	Approved string `json:"viaApproved,omitempty"`
}

const (
	ViaRecovery = "recovery"
	ViaServer   = "server"
)

type User struct {
	ID          string `json:"id"`
	Handle      []byte `json:"handle"` // WebAuthn user handle (random, opaque)
	Name        string `json:"name"`   // login name; also the user's project folder
	DisplayName string `json:"displayName"`
	Admin       bool   `json:"admin"`
	Disabled    bool   `json:"disabled,omitempty"`
	// AdminSince is when they became an admin (0: before this was kept),
	// DemotedAt when they last stopped being one (see RecoveryApprovers).
	AdminSince int64     `json:"adminSince,omitempty"`
	DemotedAt  int64     `json:"demotedAt,omitempty"`
	CreatedAt  int64     `json:"createdAt"`
	LastSeen   int64     `json:"lastSeen,omitempty"`
	Passkeys   []Passkey `json:"passkeys,omitempty"`
}

type Session struct {
	Hash      string `json:"hash"` // sha256 of the cookie value
	UserID    string `json:"userId"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	LastSeen  int64  `json:"lastSeen"`
	Agent     string `json:"agent,omitempty"`
	IP        string `json:"ip,omitempty"`     // where it signed in from
	LastIP    string `json:"lastIp,omitempty"` // where it was last used from
	// VerifiedAt is the last passkey check: the sign-in itself, or a
	// re-verification before a sensitive change.
	VerifiedAt int64 `json:"verifiedAt,omitempty"`
	// HostCookie: the sign-in was given to the browser as a __Host-
	// cookie (over HTTPS). It is never accepted by the plain cookie name,
	// which any page on Collie's host name can set.
	HostCookie bool `json:"hostCookie,omitempty"`
	// Renewed (not stored): this use pushed the expiry out, so the
	// browser's cookie should be given the new lifetime too.
	Renewed bool `json:"-"`
}

// ID is a short public identifier of the session (the hash is never shown).
func (x Session) ID() string {
	if len(x.Hash) < 16 {
		return x.Hash
	}
	return x.Hash[:16]
}

// Verified reports whether the session's last passkey check is recent
// enough for a sensitive change.
func (x Session) Verified() bool {
	return x.VerifiedAt > 0 && now()-x.VerifiedAt < VerifyTTL.Milliseconds()
}

// Invite is a one-time link. With UserID set it adds a passkey to that
// existing user (new device / recovery); otherwise it creates a new user.
type Invite struct {
	Hash      string `json:"hash"`
	Admin     bool   `json:"admin,omitempty"`
	UserID    string `json:"userId,omitempty"`
	CreatedBy string `json:"createdBy,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	Note      string `json:"note,omitempty"`
	// Groups the new user joins once the invite is used: group id → role
	// (RoleMember or RoleOwner).
	Groups map[string]string `json:"groups,omitempty"`
	// Kind of a link for an existing user: KindDevice (the user's own),
	// KindRecovery (an admin's) or KindServer (`collie link`).
	Kind string `json:"kind,omitempty"`
	// ApprovedBy: the second admin who approved a recovery link.
	ApprovedBy string `json:"approvedBy,omitempty"`
}

const (
	KindDevice   = "device"
	KindRecovery = "recovery"
	KindServer   = "server"
)

// LinkKind is what kind of link for an existing user an invite is (older
// ones only had a note).
func (inv Invite) LinkKind() string {
	switch {
	case inv.UserID == "":
		return ""
	case inv.Kind != "":
		return inv.Kind
	case inv.Note == "device":
		return KindDevice
	case inv.Note == "cli recovery":
		return KindServer
	}
	return KindRecovery
}

// PasskeyOrigin is what a passkey added with this link is marked with.
func (inv Invite) PasskeyOrigin() Origin {
	switch inv.LinkKind() {
	case KindRecovery:
		return Origin{Via: ViaRecovery, By: inv.CreatedBy, Approved: inv.ApprovedBy}
	case KindServer:
		return Origin{Via: ViaServer}
	}
	return Origin{}
}

// Recovery is an admin's request for a recovery link that another admin
// has to approve (see RecoveryApprovers).
type Recovery struct {
	ID          string `json:"id"`
	UserID      string `json:"userId"`
	RequestedBy string `json:"requestedBy"`
	CreatedAt   int64  `json:"createdAt"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// RecoveryTTL is how long a request for a recovery link waits for approval.
const RecoveryTTL = 24 * time.Hour

// Settings are server-wide options admins set.
type Settings struct {
	// AdminGroups: only admins can create groups.
	AdminGroups bool `json:"adminGroups,omitempty"`
}

const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

type Group struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Members   map[string]string `json:"members"` // user id -> role
	CreatedAt int64             `json:"createdAt"`
}

type data struct {
	Users    []*User    `json:"users"`
	Sessions []*Session `json:"sessions"`
	Invites  []*Invite  `json:"invites"`
	Groups   []*Group   `json:"groups"`
	// Recoveries are recovery links waiting for a second admin.
	Recoveries []*Recovery `json:"recoveries,omitempty"`
	Settings   Settings    `json:"settings,omitempty"`
	// The relying party (host name) passkeys are bound to; set by the
	// first registration.
	RPID   string `json:"rpId,omitempty"`
	Origin string `json:"origin,omitempty"`
}

// touch is a session's use that has not been written yet.
type touch struct {
	lastSeen, expiresAt int64
	lastIP              string
}

type Store struct {
	path string

	mu    sync.Mutex
	d     data
	mtime time.Time
	size  int64
	// touched holds the last-seen changes not written yet, by session
	// hash. They are applied again whenever the file is re-read, so a CLI
	// edit (e.g. reset-passkeys) is never overwritten by a stale copy.
	touched map[string]touch
	// external: the file was re-read because something else (a CLI
	// subcommand) changed it, and OnChange has not been called for that
	// yet (see CheckFile).
	external bool
	// OnChange is called after users / groups change (not on session churn).
	OnChange func()
}

var (
	ErrNotFound = errors.New("not found")
	nameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
)

func Open(dataDir string) (*Store, error) {
	s := &Store{path: filepath.Join(dataDir, "auth.json")}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadLocked(true); err != nil {
		var syntax *json.SyntaxError
		if !errors.As(err, &syntax) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, errEmpty) {
			return nil, err
		}
		if rerr := s.restorePrevious(err); rerr != nil {
			return nil, rerr
		}
	}
	return s, nil
}

var errEmpty = errors.New("the file is empty")

// restorePrevious puts the previous version of auth.json (kept by every
// write) back when the file can't be read, keeping the broken one aside.
// Without one, Collie doesn't start: an empty user list would let the
// setup token make a new first admin.
func (s *Store) restorePrevious(why error) error {
	prev := fsutil.PrevPath(s.path)
	b, err := os.ReadFile(prev)
	var d data
	if err != nil || json.Unmarshal(b, &d) != nil {
		return fmt.Errorf("%s: %w, and there is no usable previous version (%s); restore it from a backup (see docs/operations.md)", s.path, why, prev)
	}
	aside := s.path + ".broken-" + time.Now().Format("20060102-150405")
	if err := os.Rename(s.path, aside); err != nil {
		return err
	}
	if err := fsutil.WriteFile(s.path, b, 0o600); err != nil {
		return err
	}
	ops.Emit(ops.Event{Kind: "auth.restored", Level: ops.Error, Alert: true,
		Text:  fmt.Sprintf("%s was unreadable (%v), so Collie started from the previous version; the broken file is %s", s.path, why, aside),
		Attrs: map[string]any{"path": s.path, "from": prev}})
	return s.reloadLocked(true)
}

// ---- persistence ----

func (s *Store) lockFile() (func(), error) {
	f, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// reloadLocked re-reads the file if it changed on disk (or always, with force).
func (s *Store) reloadLocked(force bool) error {
	st, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !force && st.ModTime().Equal(s.mtime) && st.Size() == s.size {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return fmt.Errorf("auth.json: %w", errEmpty)
	}
	var d data
	if err := json.Unmarshal(b, &d); err != nil {
		return fmt.Errorf("auth.json: %w", err)
	}
	if !force {
		s.external = true
	}
	s.d, s.mtime, s.size = d, st.ModTime(), st.Size()
	s.applyTouched()
	return nil
}

// CheckFile re-reads auth.json if something else changed it (`collie
// disable`, `collie make-admin` …) and then calls OnChange, as for a change
// made here: a user disabled from the command line loses their agents,
// terminals and containers too, not only their sign-in. It reports whether
// it did. The server calls it every few seconds.
func (s *Store) CheckFile() bool {
	s.mu.Lock()
	_ = s.reloadLocked(false)
	ext := s.external
	s.external = false
	s.mu.Unlock()
	if ext {
		s.changed()
	}
	return ext
}

// applyTouched re-applies pending session uses to the sessions that still
// exist (a CLI edit may have removed them); s.mu must be held.
func (s *Store) applyTouched() {
	for h, t := range s.touched {
		var x *Session
		for _, y := range s.d.Sessions {
			if y.Hash == h {
				x = y
			}
		}
		if x == nil {
			delete(s.touched, h)
			continue
		}
		if t.lastSeen > x.LastSeen {
			x.LastSeen = t.lastSeen
			if u := s.d.user(x.UserID); u != nil && u.LastSeen < t.lastSeen {
				u.LastSeen = t.lastSeen
			}
		}
		if t.expiresAt > x.ExpiresAt {
			x.ExpiresAt = t.expiresAt
		}
		if t.lastIP != "" {
			x.LastIP = t.lastIP
		}
	}
}

// writeLocked writes the file; s.mu and the file lock must be held.
func (s *Store) writeLocked() error {
	b, err := json.MarshalIndent(s.d, "", " ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileKeep(s.path, b, 0o600); err != nil {
		return err
	}
	if st, err := os.Stat(s.path); err == nil {
		s.mtime, s.size = st.ModTime(), st.Size()
	}
	s.touched = nil
	return nil
}

// update applies fn to fresh data and persists it, holding the file lock
// throughout so concurrent CLI edits are never lost.
func (s *Store) update(fn func(d *data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockFile()
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.reloadLocked(false); err != nil {
		return err
	}
	if err := fn(&s.d); err != nil {
		return err
	}
	return s.writeLocked()
}

func (s *Store) read() *data {
	s.mu.Lock()
	_ = s.reloadLocked(false)
	return &s.d
}

func (s *Store) changed() {
	if s.OnChange != nil {
		go s.OnChange()
	}
}

// Flush persists pending last-seen updates, on top of what is on disk now.
func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.touched) == 0 {
		return
	}
	unlock, err := s.lockFile()
	if err != nil {
		return
	}
	defer unlock()
	if err := s.reloadLocked(false); err != nil {
		return
	}
	if len(s.touched) > 0 {
		_ = s.writeLocked()
	}
}

// ---- helpers ----

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func newID() string { return hex.EncodeToString(randomBytes(8)) }

func newSecret() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func hashSecret(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

func now() int64 { return time.Now().UnixMilli() }

func (d *data) user(id string) *User {
	for _, u := range d.Users {
		if u.ID == id {
			return u
		}
	}
	return nil
}

func (d *data) group(id string) *Group {
	for _, g := range d.Groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

func cloneUser(u *User) User {
	c := *u
	c.Passkeys = append([]Passkey(nil), u.Passkeys...)
	c.Handle = append([]byte(nil), u.Handle...)
	return c
}

func cloneGroup(g *Group) Group {
	c := *g
	c.Members = make(map[string]string, len(g.Members))
	for k, v := range g.Members {
		c.Members[k] = v
	}
	return c
}

// reserved names would collide with Collie's folders under the project root
var reserved = map[string]bool{"groups": true, "users": true}

// ValidName checks a user or group name (also used as a folder name).
func ValidName(n string) bool { return nameRe.MatchString(n) && !reserved[n] }

// ---- users ----

// EnsureBootstrapAdmin makes sure an admin exists, creating one named
// `name` (without passkeys) on first start. It returns that admin's id;
// pre-existing projects are assigned to it.
func (s *Store) EnsureBootstrapAdmin(name string) (string, error) {
	var id string
	err := s.update(func(d *data) error {
		for _, u := range d.Users {
			if u.Admin && !u.Disabled {
				id = u.ID
				return nil
			}
		}
		if len(d.Users) > 0 {
			id = d.Users[0].ID
			d.Users[0].Admin = true
			return nil
		}
		name = sanitizeName(name)
		u := &User{ID: newID(), Handle: randomBytes(32), Name: name, DisplayName: name, Admin: true, CreatedAt: now()}
		d.Users = append(d.Users, u)
		id = u.ID
		return nil
	})
	return id, err
}

func sanitizeName(n string) string {
	n = strings.ToLower(n)
	var b strings.Builder
	for _, r := range n {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.TrimLeft(b.String(), "-_")
	if len(out) > 32 {
		out = out[:32]
	}
	if out == "" || reserved[out] {
		out = "admin"
	}
	return out
}

// PasskeysExist reports whether anyone has registered a passkey; until then
// the legacy token / Tailscale sign-in is accepted (bootstrap).
func (s *Store) PasskeysExist() bool {
	d := s.read()
	defer s.mu.Unlock()
	for _, u := range d.Users {
		if len(u.Passkeys) > 0 && !u.Disabled {
			return true
		}
	}
	return false
}

func (s *Store) User(id string) (User, bool) {
	d := s.read()
	defer s.mu.Unlock()
	if u := d.user(id); u != nil {
		return cloneUser(u), true
	}
	return User{}, false
}

func (s *Store) UserByHandle(h []byte) (User, bool) {
	d := s.read()
	defer s.mu.Unlock()
	for _, u := range d.Users {
		if string(u.Handle) == string(h) {
			return cloneUser(u), true
		}
	}
	return User{}, false
}

func (s *Store) UserByName(name string) (User, bool) {
	d := s.read()
	defer s.mu.Unlock()
	for _, u := range d.Users {
		if u.Name == name {
			return cloneUser(u), true
		}
	}
	return User{}, false
}

// UserID is the id of the user with that login name ("" if none).
func (s *Store) UserID(name string) string {
	u, _ := s.UserByName(name)
	return u.ID
}

func (s *Store) Users() []User {
	d := s.read()
	defer s.mu.Unlock()
	out := make([]User, 0, len(d.Users))
	for _, u := range d.Users {
		out = append(out, cloneUser(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

// NewHandle returns a fresh WebAuthn user handle.
func NewHandle() []byte { return randomBytes(32) }

func (s *Store) CreateUser(name, display string, admin bool) (User, error) {
	return s.CreateUserWithHandle(name, display, admin, nil)
}

// CreateUserWithHandle creates a user whose WebAuthn handle was already
// used in a registration ceremony.
func (s *Store) CreateUserWithHandle(name, display string, admin bool, handle []byte) (User, error) {
	if len(handle) == 0 {
		handle = randomBytes(32)
	}
	var nu User
	if !ValidName(name) {
		return nu, errors.New("user name: 1-32 of a-z 0-9 - _ (starting with a letter or digit)")
	}
	if strings.TrimSpace(display) == "" {
		display = name
	}
	err := s.update(func(d *data) error {
		for _, u := range d.Users {
			if u.Name == name {
				return fmt.Errorf("the name %q is taken", name)
			}
		}
		u := &User{ID: newID(), Handle: handle, Name: name, DisplayName: strings.TrimSpace(display), Admin: admin, CreatedAt: now()}
		if admin {
			u.AdminSince = u.CreatedAt
		}
		d.Users = append(d.Users, u)
		nu = cloneUser(u)
		return nil
	})
	if err == nil {
		s.changed()
	}
	return nu, err
}

func activeAdmins(d *data, except string) int {
	n := 0
	for _, u := range d.Users {
		if u.ID != except && u.Admin && !u.Disabled {
			n++
		}
	}
	return n
}

// UpdateUser changes a user's display name, admin flag or disabled state.
// At least one active admin always remains.
func (s *Store) UpdateUser(id string, display *string, admin, disabled *bool) (User, error) {
	var out User
	err := s.update(func(d *data) error {
		u := d.user(id)
		if u == nil {
			return ErrNotFound
		}
		if (admin != nil && !*admin || disabled != nil && *disabled) && u.Admin && activeAdmins(d, id) == 0 {
			return errors.New("at least one active admin must remain")
		}
		if display != nil && strings.TrimSpace(*display) != "" {
			u.DisplayName = strings.TrimSpace(*display)
		}
		if admin != nil && *admin != u.Admin {
			if *admin {
				u.AdminSince = now()
			} else {
				u.DemotedAt = now()
			}
			u.Admin = *admin
		}
		if disabled != nil {
			u.Disabled = *disabled
			if u.Disabled {
				d.Sessions = dropSessions(d.Sessions, id, "")
			}
		}
		out = cloneUser(u)
		return nil
	})
	if err == nil {
		s.changed()
	}
	return out, err
}

// SoleOwnerError is why a user can't be deleted: a group would be left
// without an owner (or without members at all).
type SoleOwnerError struct{ Groups []string }

func (e *SoleOwnerError) Error() string {
	return fmt.Sprintf("they are the only owner of %s: make someone else an owner there, or delete the group, first", strings.Join(e.Groups, ", "))
}

// soleOwnerOf lists the groups (by name) in which the user is the only
// owner; the data must be locked.
func soleOwnerOf(d *data, userID string) []string {
	var out []string
	for _, g := range d.Groups {
		if g.Members[userID] != RoleOwner {
			continue
		}
		owners := 0
		for _, r := range g.Members {
			if r == RoleOwner {
				owners++
			}
		}
		if owners == 1 {
			out = append(out, g.Name)
		}
	}
	sort.Strings(out)
	return out
}

// SoleOwnerOf lists the groups (by name) in which the user is the only
// owner.
func (s *Store) SoleOwnerOf(userID string) []string {
	d := s.read()
	defer s.mu.Unlock()
	return soleOwnerOf(d, userID)
}

// DeleteUser removes the user, their sessions and group memberships. A
// group never loses its last owner this way: the deletion is refused
// (SoleOwnerError) until someone else owns it, or it is deleted.
func (s *Store) DeleteUser(id string) error {
	err := s.update(func(d *data) error {
		u := d.user(id)
		if u == nil {
			return ErrNotFound
		}
		if u.Admin && activeAdmins(d, id) == 0 {
			return errors.New("at least one active admin must remain")
		}
		if groups := soleOwnerOf(d, id); len(groups) > 0 {
			return &SoleOwnerError{Groups: groups}
		}
		users := d.Users[:0]
		for _, x := range d.Users {
			if x.ID != id {
				users = append(users, x)
			}
		}
		d.Users = users
		d.Sessions = dropSessions(d.Sessions, id, "")
		for _, g := range d.Groups {
			delete(g.Members, id)
		}
		return nil
	})
	if err == nil {
		s.changed()
	}
	return err
}

// ---- passkeys ----

func credID(c *webauthn.Credential) string { return base64.RawURLEncoding.EncodeToString(c.ID) }

func (s *Store) AddPasskey(userID string, c webauthn.Credential, name string) error {
	return s.AddPasskeyFrom(userID, c, name, Origin{})
}

// AddPasskeyFrom adds a passkey marked with how it was added.
func (s *Store) AddPasskeyFrom(userID string, c webauthn.Credential, name string, o Origin) error {
	err := s.update(func(d *data) error {
		u := d.user(userID)
		if u == nil {
			return ErrNotFound
		}
		if strings.TrimSpace(name) == "" {
			name = fmt.Sprintf("Passkey %d", len(u.Passkeys)+1)
		}
		u.Passkeys = append(u.Passkeys, Passkey{ID: credID(&c), Name: strings.TrimSpace(name), CreatedAt: now(), Cred: c, Origin: o})
		return nil
	})
	if err == nil {
		s.changed()
	}
	return err
}

// PasskeyUsed records a successful login with the credential.
func (s *Store) PasskeyUsed(userID string, c webauthn.Credential) {
	_ = s.update(func(d *data) error {
		u := d.user(userID)
		if u == nil {
			return nil
		}
		for i := range u.Passkeys {
			if u.Passkeys[i].ID == credID(&c) {
				u.Passkeys[i].Cred.Authenticator = c.Authenticator
				u.Passkeys[i].Cred.Flags = c.Flags
				u.Passkeys[i].LastUsed = now()
			}
		}
		u.LastSeen = now()
		return nil
	})
}

func (s *Store) RenamePasskey(userID, pkID, name string) error {
	return s.update(func(d *data) error {
		u := d.user(userID)
		if u == nil {
			return ErrNotFound
		}
		for i := range u.Passkeys {
			if u.Passkeys[i].ID == pkID {
				u.Passkeys[i].Name = strings.TrimSpace(name)
				return nil
			}
		}
		return ErrNotFound
	})
}

// ErrLastPasskey: a user's last passkey can't be removed. Without one
// they couldn't sign in again, and the signed-in devices they have left
// could make sensitive changes without any passkey check.
var ErrLastPasskey = errors.New("this is your last passkey: add another one first, then remove this one")

// RemovePasskey deletes one passkey, never the user's last one.
func (s *Store) RemovePasskey(userID, pkID string) error {
	err := s.update(func(d *data) error {
		u := d.user(userID)
		if u == nil {
			return ErrNotFound
		}
		var keep []Passkey
		for _, p := range u.Passkeys {
			if p.ID != pkID {
				keep = append(keep, p)
			}
		}
		if len(keep) == len(u.Passkeys) {
			return ErrNotFound
		}
		if len(keep) == 0 {
			return ErrLastPasskey
		}
		u.Passkeys = keep
		return nil
	})
	if err == nil {
		s.changed()
	}
	return err
}

// AckPasskey records that the user has seen the notice about a passkey
// someone else's link added.
func (s *Store) AckPasskey(userID, pkID string) error {
	return s.update(func(d *data) error {
		u := d.user(userID)
		if u == nil {
			return ErrNotFound
		}
		for i := range u.Passkeys {
			if u.Passkeys[i].ID == pkID {
				u.Passkeys[i].Seen = true
				return nil
			}
		}
		return ErrNotFound
	})
}

// ---- relying party ----

func (s *Store) RP() (rpID, origin string) {
	d := s.read()
	defer s.mu.Unlock()
	return d.RPID, d.Origin
}

func (s *Store) SetRP(rpID, origin string) error {
	return s.update(func(d *data) error {
		if d.RPID == "" {
			d.RPID, d.Origin = rpID, origin
		}
		return nil
	})
}

// ResetRP forgets the bound host name (all passkeys become unusable).
func (s *Store) ResetRP() error {
	return s.update(func(d *data) error {
		d.RPID, d.Origin = "", ""
		for _, u := range d.Users {
			u.Passkeys = nil
		}
		d.Sessions = nil
		return nil
	})
}

// ---- login sessions ----

// NewSession returns the cookie value for a fresh login session. Signing in
// with a passkey counts as a passkey check.
func (s *Store) NewSession(userID, agent, ip string) (string, error) {
	return s.NewSignIn(userID, agent, ip, false)
}

// NewSignIn is NewSession for a sign-in whose cookie is a __Host- one
// (hostCookie) or not.
func (s *Store) NewSignIn(userID, agent, ip string, hostCookie bool) (string, error) {
	secret := newSecret()
	err := s.update(func(d *data) error {
		t := now()
		// drop expired sessions while we are here
		keep := d.Sessions[:0]
		for _, x := range d.Sessions {
			if x.ExpiresAt > t {
				keep = append(keep, x)
			}
		}
		d.Sessions = append(keep, &Session{Hash: hashSecret(secret), UserID: userID, CreatedAt: t,
			ExpiresAt: t + SessionTTL.Milliseconds(), LastSeen: t, Agent: agent, IP: ip, LastIP: ip, VerifiedAt: t, HostCookie: hostCookie})
		if u := d.user(userID); u != nil {
			u.LastSeen = t
		}
		return nil
	})
	return secret, err
}

// SessionUser resolves a session cookie used from ip. Sessions slide: each
// use (at most hourly) pushes the expiry SessionTTL into the future.
func (s *Store) SessionUser(secret, ip string) (User, Session, bool) {
	if secret == "" {
		return User{}, Session{}, false
	}
	h := hashSecret(secret)
	d := s.read()
	defer s.mu.Unlock()
	t := now()
	for _, x := range d.Sessions {
		if x.Hash != h || x.ExpiresAt <= t {
			continue
		}
		u := d.user(x.UserID)
		if u == nil || u.Disabled {
			return User{}, Session{}, false
		}
		pending := s.touched[h]
		was := pending
		renewed := false
		if t-x.LastSeen > time.Hour.Milliseconds() {
			x.LastSeen = t
			x.ExpiresAt = t + SessionTTL.Milliseconds()
			u.LastSeen = t
			pending.lastSeen, pending.expiresAt = x.LastSeen, x.ExpiresAt
			renewed = true
		}
		if ip != "" && x.LastIP != ip {
			x.LastIP = ip
			pending.lastIP = ip
		}
		if pending != was {
			if s.touched == nil {
				s.touched = map[string]touch{}
			}
			s.touched[h] = pending
		}
		out := *x
		out.Renewed = renewed
		return cloneUser(u), out, true
	}
	return User{}, Session{}, false
}

// LookupSession resolves a session cookie without counting it as a use.
func (s *Store) LookupSession(secret string) (User, Session, bool) {
	if secret == "" {
		return User{}, Session{}, false
	}
	h := hashSecret(secret)
	d := s.read()
	defer s.mu.Unlock()
	for _, x := range d.Sessions {
		if x.Hash != h || x.ExpiresAt <= now() {
			continue
		}
		u := d.user(x.UserID)
		if u == nil || u.Disabled {
			return User{}, Session{}, false
		}
		return cloneUser(u), *x, true
	}
	return User{}, Session{}, false
}

// MarkVerified records a passkey check on the session (by hash).
func (s *Store) MarkVerified(hash string) error {
	return s.update(func(d *data) error {
		for _, x := range d.Sessions {
			if x.Hash == hash {
				x.VerifiedAt = now()
				return nil
			}
		}
		return ErrNotFound
	})
}

// SessionValid reports whether the session (by hash) still exists.
func (s *Store) SessionValid(hash string) bool {
	d := s.read()
	defer s.mu.Unlock()
	t := now()
	for _, x := range d.Sessions {
		if x.Hash == hash && x.ExpiresAt > t {
			u := d.user(x.UserID)
			return u != nil && !u.Disabled
		}
	}
	return false
}

func (s *Store) Sessions(userID string) []Session {
	d := s.read()
	defer s.mu.Unlock()
	var out []Session
	t := now()
	for _, x := range d.Sessions {
		if x.UserID == userID && x.ExpiresAt > t {
			out = append(out, *x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out
}

func dropSessions(list []*Session, userID, exceptHash string) []*Session {
	keep := list[:0]
	for _, x := range list {
		if x.UserID != userID || (exceptHash != "" && x.Hash == exceptHash) {
			keep = append(keep, x)
		}
	}
	return keep
}

func (s *Store) DeleteSession(hash string) {
	_ = s.update(func(d *data) error {
		keep := d.Sessions[:0]
		for _, x := range d.Sessions {
			if x.Hash != hash {
				keep = append(keep, x)
			}
		}
		d.Sessions = keep
		return nil
	})
}

// DeleteUserSession signs one of the user's devices out (by Session.ID)
// and returns that session's hash.
func (s *Store) DeleteUserSession(userID, id string) (string, error) {
	var hash string
	err := s.update(func(d *data) error {
		for i, x := range d.Sessions {
			if x.UserID == userID && id != "" && x.ID() == id {
				hash = x.Hash
				d.Sessions = append(d.Sessions[:i], d.Sessions[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
	return hash, err
}

// DeleteUserSessions signs the user out everywhere except exceptHash.
func (s *Store) DeleteUserSessions(userID, exceptHash string) {
	_ = s.update(func(d *data) error {
		d.Sessions = dropSessions(d.Sessions, userID, exceptHash)
		return nil
	})
}

// ---- invitations ----

func (s *Store) CreateInvite(inv Invite, ttl time.Duration) (string, error) {
	secret := newSecret()
	err := s.update(func(d *data) error {
		if inv.UserID != "" && d.user(inv.UserID) == nil {
			return ErrNotFound
		}
		if inv.UserID != "" && len(inv.Groups) > 0 {
			return errors.New("only invites for new users join groups")
		}
		for gid, role := range inv.Groups {
			if d.group(gid) == nil {
				return errors.New("no such group")
			}
			if role != RoleOwner && role != RoleMember {
				return errors.New("role must be owner or member")
			}
		}
		t := now()
		keep := d.Invites[:0]
		for _, x := range d.Invites {
			if x.ExpiresAt > t {
				keep = append(keep, x)
			}
		}
		inv.Hash = hashSecret(secret)
		inv.CreatedAt = t
		inv.ExpiresAt = t + ttl.Milliseconds()
		d.Invites = append(keep, &inv)
		return nil
	})
	return secret, err
}

func (s *Store) Invite(secret string) (Invite, bool) {
	h := hashSecret(secret)
	d := s.read()
	defer s.mu.Unlock()
	for _, x := range d.Invites {
		if x.Hash == h && x.ExpiresAt > now() {
			return *x, true
		}
	}
	return Invite{}, false
}

// ConsumeInvite removes and returns a valid invite.
func (s *Store) ConsumeInvite(secret string) (Invite, error) {
	h := hashSecret(secret)
	var out Invite
	err := s.update(func(d *data) error {
		for i, x := range d.Invites {
			if x.Hash == h {
				d.Invites = append(d.Invites[:i], d.Invites[i+1:]...)
				if x.ExpiresAt <= now() {
					return errors.New("this link has expired")
				}
				out = *x
				return nil
			}
		}
		return errors.New("this link is invalid or was already used")
	})
	return out, err
}

func (s *Store) Invites() []Invite {
	d := s.read()
	defer s.mu.Unlock()
	var out []Invite
	for _, x := range d.Invites {
		if x.ExpiresAt > now() {
			out = append(out, *x)
		}
	}
	return out
}

func (s *Store) RevokeInvite(hash string) error {
	return s.update(func(d *data) error {
		for i, x := range d.Invites {
			if x.Hash == hash {
				d.Invites = append(d.Invites[:i], d.Invites[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}

// ---- recovery links that need a second admin ----

// RecoveryApprovers are the admins who can approve a recovery link that
// requester asks for, for target: the other active admins who have a
// passkey (to confirm it's them), neither the requester nor the target,
// and who have been admins for a day (an admin the requester just made
// can't approve at once).
func (s *Store) RecoveryApprovers(requester, target string) []User {
	d := s.read()
	defer s.mu.Unlock()
	var out []User
	for _, u := range d.Users {
		if u.ID != requester && u.ID != target && u.Admin && !u.Disabled && len(u.Passkeys) > 0 &&
			now()-u.AdminSince >= ApproverAge.Milliseconds() {
			out = append(out, cloneUser(u))
		}
	}
	return out
}

// ApproverAge is how long someone has to be an admin to approve recovery
// links; FormerAdmin how long a demoted admin's account stays protected
// like an admin's.
const (
	ApproverAge = 24 * time.Hour
	FormerAdmin = 7 * 24 * time.Hour
)

// AdminLike reports whether a user is an admin, or was one until recently
// (another admin can't demote them first to make a recovery link alone).
func (u User) AdminLike() bool {
	return u.Admin || (u.DemotedAt > 0 && now()-u.DemotedAt < FormerAdmin.Milliseconds())
}

// RequestRecovery records an admin's request for a recovery link (one per
// admin and user: asking again renews it).
func (s *Store) RequestRecovery(userID, by string) (Recovery, error) {
	var out Recovery
	err := s.update(func(d *data) error {
		if d.user(userID) == nil {
			return ErrNotFound
		}
		t := now()
		keep := d.Recoveries[:0]
		for _, x := range d.Recoveries {
			if x.ExpiresAt > t && !(x.UserID == userID && x.RequestedBy == by) {
				keep = append(keep, x)
			}
		}
		r := &Recovery{ID: newID(), UserID: userID, RequestedBy: by, CreatedAt: t, ExpiresAt: t + RecoveryTTL.Milliseconds()}
		d.Recoveries = append(keep, r)
		out = *r
		return nil
	})
	return out, err
}

// Recoveries lists the requests still waiting.
func (s *Store) Recoveries() []Recovery {
	d := s.read()
	defer s.mu.Unlock()
	var out []Recovery
	for _, x := range d.Recoveries {
		if x.ExpiresAt > now() {
			out = append(out, *x)
		}
	}
	return out
}

// TakeRecovery removes a waiting request and returns it (approving or
// declining it). The admin who asked can only withdraw it (approve false).
func (s *Store) TakeRecovery(id, by string, approve bool) (Recovery, error) {
	var out Recovery
	err := s.update(func(d *data) error {
		for i, x := range d.Recoveries {
			if x.ID != id || x.ExpiresAt <= now() {
				continue
			}
			if approve && (x.RequestedBy == by || x.UserID == by) {
				return errors.New("another admin has to approve this")
			}
			out = *x
			d.Recoveries = append(d.Recoveries[:i], d.Recoveries[i+1:]...)
			return nil
		}
		return ErrNotFound
	})
	return out, err
}

// ---- settings ----

func (s *Store) Settings() Settings {
	d := s.read()
	defer s.mu.Unlock()
	return d.Settings
}

func (s *Store) SetSettings(fn func(*Settings)) (Settings, error) {
	var out Settings
	err := s.update(func(d *data) error {
		fn(&d.Settings)
		out = d.Settings
		return nil
	})
	if err == nil {
		s.changed()
	}
	return out, err
}

// ---- groups ----

func (s *Store) Groups() []Group {
	d := s.read()
	defer s.mu.Unlock()
	out := make([]Group, 0, len(d.Groups))
	for _, g := range d.Groups {
		out = append(out, cloneGroup(g))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Store) Group(id string) (Group, bool) {
	d := s.read()
	defer s.mu.Unlock()
	if g := d.group(id); g != nil {
		return cloneGroup(g), true
	}
	return Group{}, false
}

// Role returns the user's role in the group ("" if not a member).
func (s *Store) Role(groupID, userID string) string {
	d := s.read()
	defer s.mu.Unlock()
	if g := d.group(groupID); g != nil {
		return g.Members[userID]
	}
	return ""
}

func (s *Store) CreateGroup(name, ownerID string) (Group, error) {
	var out Group
	if !ValidName(name) {
		return out, errors.New("group name: 1-32 of a-z 0-9 - _")
	}
	err := s.update(func(d *data) error {
		for _, g := range d.Groups {
			if g.Name == name {
				return fmt.Errorf("the group %q exists", name)
			}
		}
		g := &Group{ID: newID(), Name: name, Members: map[string]string{ownerID: RoleOwner}, CreatedAt: now()}
		d.Groups = append(d.Groups, g)
		out = cloneGroup(g)
		return nil
	})
	if err == nil {
		s.changed()
	}
	return out, err
}

// ErrRoleChanged: what the user is in the group isn't what the change was
// made from.
var ErrRoleChanged = errors.New("this was changed on another device meanwhile")

// SetMember adds/updates (role != "") or removes (role == "") a member.
// A group always keeps at least one owner.
func (s *Store) SetMember(groupID, userID, role string) error {
	return s.setMember(groupID, userID, role, nil)
}

// SetMemberFrom is SetMember from a page that showed the user as was (""
// for one who isn't in the group). With something else there by now it
// changes nothing (ErrRoleChanged): someone taken out of the group
// meanwhile isn't put back into it by a new role, nor an owner made a
// member by being added.
func (s *Store) SetMemberFrom(groupID, userID, role, was string) error {
	return s.setMember(groupID, userID, role, &was)
}

func (s *Store) setMember(groupID, userID, role string, was *string) error {
	err := s.update(func(d *data) error {
		g := d.group(groupID)
		if g == nil {
			return ErrNotFound
		}
		if d.user(userID) == nil {
			return errors.New("no such user")
		}
		if role != "" && role != RoleOwner && role != RoleMember {
			return errors.New("role must be owner or member")
		}
		if now := g.Members[userID]; was != nil && now != *was && now != role {
			return ErrRoleChanged
		}
		if g.Members[userID] == RoleOwner && role != RoleOwner {
			owners := 0
			for _, r := range g.Members {
				if r == RoleOwner {
					owners++
				}
			}
			if owners <= 1 {
				return errors.New("a group needs at least one owner")
			}
		}
		if role == "" {
			delete(g.Members, userID)
		} else {
			g.Members[userID] = role
		}
		return nil
	})
	if err == nil {
		s.changed()
	}
	return err
}

func (s *Store) DeleteGroup(id string) error {
	err := s.update(func(d *data) error {
		for i, g := range d.Groups {
			if g.ID == id {
				d.Groups = append(d.Groups[:i], d.Groups[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
	if err == nil {
		s.changed()
	}
	return err
}

// GroupsOf returns the ids of the groups the user belongs to.
func (s *Store) GroupsOf(userID string) map[string]string {
	d := s.read()
	defer s.mu.Unlock()
	out := map[string]string{}
	for _, g := range d.Groups {
		if r, ok := g.Members[userID]; ok {
			out[g.ID] = r
		}
	}
	return out
}

// IsAdmin implements session.Access.
func (s *Store) IsAdmin(id string) bool {
	u, ok := s.User(id)
	return ok && u.Admin && !u.Disabled
}

// UserName implements session.Access.
func (s *Store) UserName(id string) string {
	if u, ok := s.User(id); ok {
		return u.Name
	}
	return ""
}

// GroupExists says whether there is a group with the id (one deleted
// isn't).
func (s *Store) GroupExists(id string) bool {
	d := s.read()
	defer s.mu.Unlock()
	return d.group(id) != nil
}

// GroupName implements session.Access.
func (s *Store) GroupName(id string) string {
	if g, ok := s.Group(id); ok {
		return g.Name
	}
	return id
}
