// Package audit keeps Collie's record of who did what: sign-ins, changes to
// accounts, groups and settings, approvals and the like. It is an
// append-only JSON Lines file in the data directory (<data>/audit/), only
// readable by Collie's user, rotated by size. Entries carry names of
// things (keys, users, groups), never values, session titles or what was
// said.
package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// Scopes say who may read an entry besides the people it is about.
const (
	// ScopeSystem: server-wide settings, images, updates, containers.
	ScopeSystem = "system"
	// ScopeUsers: sign-ins, passkeys, invitations, users' roles.
	ScopeUsers = "users"
	// ScopeGroups: groups, their members and their settings.
	ScopeGroups = "groups"
	// ScopePersonal: a user's own settings, projects and sessions. Only the
	// people the entry is about read these, admins don't.
	ScopePersonal = "personal"
)

// AdminScopes are the scopes admins read for everyone.
var AdminScopes = []string{ScopeSystem, ScopeUsers, ScopeGroups}

// Entry is one thing that happened.
type Entry struct {
	Time int64 `json:"t"` // Unix milliseconds
	// Action is what happened, e.g. "passkey.add" (see actions.go).
	Action string `json:"action"`
	Scope  string `json:"scope"`
	// Actor is who did it ("" when nobody was signed in, e.g. a failed
	// sign-in, or the server itself), by id and by name at the time.
	Actor     string `json:"actor,omitempty"`
	ActorName string `json:"actorName,omitempty"`
	// User is the user it concerns, when that is not the actor (the one
	// a recovery link is for, a user an admin disabled).
	User     string `json:"user,omitempty"`
	UserName string `json:"userName,omitempty"`
	// Group is the group it concerns, if any.
	Group     string `json:"group,omitempty"`
	GroupName string `json:"groupName,omitempty"`
	// Target is what it was done to, as kind:id ("project:…",
	// "session:…", "image:…"), and its name when that is no secret (never
	// a session's title).
	Target     string `json:"target,omitempty"`
	TargetName string `json:"targetName,omitempty"`
	// IP is the client address; Device the sign-in it came from (its
	// short id and what it is, e.g. "iPhone").
	IP     string `json:"ip,omitempty"`
	Device string `json:"device,omitempty"`
	Agent  string `json:"agent,omitempty"`
	// Via: "home" when the user's Home agent did it with its tools, "cli"
	// for a command run on the server.
	Via string `json:"via,omitempty"`
	// Detail: key names, modes, outcomes. Never values.
	Detail map[string]any `json:"detail,omitempty"`
}

// About reports whether the entry concerns user uid (as the actor or as
// the user it is about).
func (e Entry) About(uid string) bool { return uid != "" && (e.Actor == uid || e.User == uid) }

const (
	fileName = "audit.jsonl"
	// maxSize is when the file is rotated; keep is how many rotated files
	// stay (audit.jsonl.1 is the newest).
	maxSize = 8 << 20
	keep    = 9
)

// Log is the audit log. A nil *Log records nothing.
type Log struct {
	dir     string
	mu      sync.Mutex
	maxSize int64
	now     func() time.Time
	// OnRecord, if set, is called after each entry is written.
	OnRecord func(Entry)

	last int64 // the time of the last entry: each gets a later one
	// What each actor (or, for nobody signed in, each action) may still
	// write, so that nobody can flood the log and rotate older entries
	// out; what didn't fit is counted and written later (Flush).
	budgets map[string]*budget
}

type budget struct {
	tokens  float64
	at      time.Time
	skipped int
}

// Budgets: an actor may write this many entries at once, then this many a
// minute. Nobody signed in (failed sign-ins) shares a smaller one.
const (
	actorBurst, actorPerMinute = 600, 120
	anonBurst, anonPerMinute   = 60, 30
)

// Size caps: no entry is longer than maxLine, every text in it at most
// maxText long, every list at most maxItems long.
const (
	maxLine  = 16 << 10
	maxText  = 200
	maxItems = 50
)

// Open opens (creating) the audit log under dataDir.
func Open(dataDir string) (*Log, error) {
	dir := filepath.Join(dataDir, "audit")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(dir, 0o700)
	return &Log{dir: dir, maxSize: maxSize, now: time.Now, budgets: map[string]*budget{}}, nil
}

func (l *Log) path(n int) string {
	if n == 0 {
		return filepath.Join(l.dir, fileName)
	}
	return filepath.Join(l.dir, fmt.Sprintf("%s.%d", fileName, n))
}

// lock serializes appends and rotation with other processes (the CLI).
func (l *Log) lock() (func(), error) {
	f, err := os.OpenFile(filepath.Join(l.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// Record appends an entry (its time is filled in). Failures are logged,
// never returned: what was done is done either way.
func (l *Log) Record(e Entry) {
	if l == nil {
		return
	}
	if e.Scope == "" {
		e.Scope = ScopePersonal
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key, burst, perMinute := "a:"+e.Actor, float64(actorBurst), float64(actorPerMinute)
	if e.Actor == "" {
		key, burst, perMinute = "n:"+e.Action, anonBurst, anonPerMinute
	}
	bg := l.budgets[key]
	now := l.now()
	if bg == nil {
		bg = &budget{tokens: burst, at: now}
		l.budgets[key] = bg
	}
	bg.tokens = min(burst, bg.tokens+now.Sub(bg.at).Minutes()*perMinute)
	bg.at = now
	if bg.tokens < 1 {
		bg.skipped++
		return
	}
	bg.tokens--
	if bg.skipped > 0 {
		if e.Detail == nil {
			e.Detail = map[string]any{}
		}
		e.Detail["leftOut"] = bg.skipped
		bg.skipped = 0
	}
	l.write(e)
}

// Flush writes down how many entries were left out for those who haven't
// written another since (call it now and then).
func (l *Log) Flush() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, bg := range l.budgets {
		if bg.skipped > 0 {
			e := Entry{Action: LeftOut, Scope: ScopeUsers, Detail: map[string]any{"leftOut": bg.skipped}}
			if a, ok := strings.CutPrefix(key, "a:"); ok {
				e.Actor = a
			} else {
				e.Detail["action"] = strings.TrimPrefix(key, "n:")
			}
			bg.skipped = 0
			l.write(e)
		}
		if bg.skipped == 0 && l.now().Sub(bg.at) > time.Hour {
			delete(l.budgets, key)
		}
	}
}

// write appends e (l.mu held), each entry later than the one before so
// that paging by time never skips one.
func (l *Log) write(e Entry) {
	if e.Time == 0 {
		e.Time = l.now().UnixMilli()
	}
	if e.Time <= l.last {
		e.Time = l.last + 1
	}
	l.last = e.Time
	b, err := json.Marshal(clip(e))
	if err != nil {
		log.Printf("audit: %v", err)
		return
	}
	if len(b) > maxLine {
		e.Detail = map[string]any{"clipped": true}
		b, _ = json.Marshal(clip(e))
	}
	b = append(b, '\n')
	if err := l.append(b); err != nil {
		log.Printf("audit: %v", err)
		return
	}
	if l.OnRecord != nil {
		l.OnRecord(e)
	}
}

// clip shortens what an entry says to the size caps: nothing anyone sends
// makes an entry large.
func clip(e Entry) Entry {
	str := func(s string) string {
		if len(s) <= maxText {
			return s
		}
		cut := maxText
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut] + "…"
	}
	e.Action, e.Scope, e.Actor, e.ActorName = str(e.Action), str(e.Scope), str(e.Actor), str(e.ActorName)
	e.User, e.UserName, e.Group, e.GroupName = str(e.User), str(e.UserName), str(e.Group), str(e.GroupName)
	e.Target, e.TargetName, e.IP, e.Device, e.Agent, e.Via = str(e.Target), str(e.TargetName), str(e.IP), str(e.Device), str(e.Agent), str(e.Via)
	if e.Detail != nil {
		d := make(map[string]any, len(e.Detail))
		n := 0
		for k, v := range e.Detail {
			if n++; n > maxItems {
				d["clipped"] = true
				break
			}
			switch x := v.(type) {
			case string:
				v = str(x)
			case []string:
				out := []string{}
				for i, s := range x {
					if i == maxItems {
						out = append(out, "…")
						break
					}
					out = append(out, str(s))
				}
				v = out
			case bool, int, int64, float64, nil:
			default:
				// Anything else (a map, a list of something else) as text.
				b, _ := json.Marshal(x)
				v = str(string(b))
			}
			d[str(k)] = v
		}
		e.Detail = d
	}
	return e
}

func (l *Log) append(b []byte) error {
	unlock, err := l.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if st, err := os.Stat(l.path(0)); err == nil && st.Size()+int64(len(b)) > l.maxSize {
		l.rotate()
	}
	f, err := os.OpenFile(l.path(0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// rotate moves audit.jsonl to .1, .1 to .2 and so on, dropping the oldest.
func (l *Log) rotate() {
	_ = os.Remove(l.path(keep))
	for n := keep - 1; n >= 0; n-- {
		if err := os.Rename(l.path(n), l.path(n+1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("audit: rotate: %v", err)
		}
	}
}

// Filter selects entries, newest first.
type Filter struct {
	// About: only entries about this user (as actor or as the user they
	// concern).
	About string
	// Scopes: only these scopes (nil: all).
	Scopes []string
	// Actions: only these actions or prefixes of them ("passkey." matches
	// every passkey action); nil: all.
	Actions []string
	// Since / Before: Unix milliseconds (0: no bound). Before is exclusive,
	// for paging.
	Since, Before int64
	// Limit: at most this many (default 100, at most 500).
	Limit int
}

func (f Filter) match(e Entry) bool {
	if f.About != "" && !e.About(f.About) {
		return false
	}
	if f.Scopes != nil && !slices.Contains(f.Scopes, e.Scope) {
		return false
	}
	if f.Actions != nil && !slices.ContainsFunc(f.Actions, func(a string) bool {
		return e.Action == a || (strings.HasSuffix(a, ".") && strings.HasPrefix(e.Action, a))
	}) {
		return false
	}
	return (f.Since == 0 || e.Time >= f.Since) && (f.Before == 0 || e.Time < f.Before)
}

// Query returns the newest entries that match, and whether there are more.
func (l *Log) Query(f Filter) ([]Entry, bool) {
	out := []Entry{}
	if l == nil {
		return out, false
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	f.Limit = min(f.Limit, 500)
	l.mu.Lock()
	defer l.mu.Unlock()
	for n := 0; n <= keep; n++ {
		b, err := os.ReadFile(l.path(n))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			log.Printf("audit: %v", err)
			continue
		}
		var list []Entry
		// Every line, however long (older versions didn't cap entries):
		// one that can't be read is skipped, never the rest of the file.
		for line := range bytes.SplitSeq(b, []byte{'\n'}) {
			var e Entry
			if len(line) > 0 && json.Unmarshal(line, &e) == nil {
				list = append(list, e)
			}
		}
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			if f.Since != 0 && e.Time < f.Since {
				// Older files hold only older entries.
				return out, false
			}
			if !f.match(e) {
				continue
			}
			if len(out) == f.Limit {
				return out, true
			}
			out = append(out, e)
		}
	}
	return out, false
}
