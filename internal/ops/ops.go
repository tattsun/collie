// Package ops is where Collie reports what the people running the server
// should know about: its own trouble (a full disk, state it couldn't save,
// a crash, a failed update) and what admins did (deleted a user, changed a
// setting).
//
// Everything goes through Emit, which writes one log line per event and
// hands the event to the subscribers: the server tells admins (a banner,
// and a push for alerts), and an audit log can keep a record. Kinds are
// stable dotted names ("disk.warn", "user.deleted"); Attrs hold the
// details as plain values.
package ops

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Levels.
const (
	Info  = "info"
	Warn  = "warn"
	Error = "error"
)

// Event is one thing that happened.
type Event struct {
	ID   string `json:"id"`
	At   int64  `json:"at"`   // unix ms
	Kind string `json:"kind"` // e.g. "disk.warn", "user.deleted"
	// Level is info, warn or error.
	Level string `json:"level"`
	// Actor is the user who did it ("" for Collie itself).
	Actor string `json:"actor,omitempty"`
	// Text says what happened, in English (for the log, and as the
	// fallback where the UI has no words of its own for Kind).
	Text  string         `json:"text"`
	Attrs map[string]any `json:"attrs,omitempty"`
	// Alert: admins are told right away (a banner and a push), not only
	// in the log.
	Alert bool `json:"alert,omitempty"`
}

// Bus delivers events to its subscribers and keeps the latest ones.
type Bus struct {
	mu     sync.Mutex
	subs   map[int]func(Event)
	nextID int
	recent []Event
	logf   func(format string, args ...any)
}

// maxRecent is how many events a bus keeps for Recent.
const maxRecent = 100

func NewBus() *Bus { return &Bus{subs: map[int]func(Event){}, logf: log.Printf} }

// Default is the bus Emit and Subscribe use.
var Default = NewBus()

// Emit sends an event on the default bus.
func Emit(e Event) Event { return Default.Emit(e) }

// Subscribe adds a subscriber to the default bus.
func Subscribe(fn func(Event)) (unsubscribe func()) { return Default.Subscribe(fn) }

// Emit fills in the event's id and time (unless set), logs it and hands it
// to every subscriber, in the order they subscribed. Subscribers are
// called on the emitting goroutine and must not block.
func (b *Bus) Emit(e Event) Event {
	if e.ID == "" {
		var r [6]byte
		_, _ = rand.Read(r[:])
		e.ID = hex.EncodeToString(r[:])
	}
	if e.At == 0 {
		e.At = time.Now().UnixMilli()
	}
	if e.Level == "" {
		e.Level = Info
	}
	b.mu.Lock()
	b.recent = append(b.recent, e)
	if len(b.recent) > maxRecent {
		b.recent = append([]Event(nil), b.recent[len(b.recent)-maxRecent:]...)
	}
	ids := make([]int, 0, len(b.subs))
	for id := range b.subs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	subs := make([]func(Event), 0, len(ids))
	for _, id := range ids {
		subs = append(subs, b.subs[id])
	}
	logf := b.logf
	b.mu.Unlock()
	if logf != nil {
		logf("%s", Format(e))
	}
	for _, fn := range subs {
		fn(e)
	}
	return e
}

// Subscribe calls fn with every event emitted from now on.
func (b *Bus) Subscribe(fn func(Event)) (unsubscribe func()) {
	b.mu.Lock()
	id := b.nextID
	b.nextID++
	b.subs[id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

// Recent lists the latest events, oldest first.
func (b *Bus) Recent() []Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Event(nil), b.recent...)
}

// SetLog replaces the log output (nil: none), for tests.
func (b *Bus) SetLog(logf func(format string, args ...any)) {
	b.mu.Lock()
	b.logf = logf
	b.mu.Unlock()
}

// Format is an event's log line: "event", then key=value pairs, values
// quoted where they need it, the attributes sorted by name, then the text:
//
//	event kind=disk.warn level=warn pct=87 path=/home/collie msg="The disk is 87% full"
func Format(e Event) string {
	var sb strings.Builder
	sb.WriteString("event kind=")
	sb.WriteString(logValue(e.Kind))
	sb.WriteString(" level=")
	sb.WriteString(logValue(e.Level))
	if e.Actor != "" {
		sb.WriteString(" actor=")
		sb.WriteString(logValue(e.Actor))
	}
	keys := make([]string, 0, len(e.Attrs))
	for k := range e.Attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sb.WriteByte(' ')
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(logValue(fmt.Sprint(e.Attrs[k])))
	}
	if e.Text != "" {
		sb.WriteString(" msg=")
		sb.WriteString(strconv.Quote(e.Text))
	}
	return sb.String()
}

func logValue(v string) string {
	if v == "" || strings.ContainsAny(v, " \t\r\n\"=\\") || !strconv.CanBackquote(v) {
		return strconv.Quote(v)
	}
	return v
}

// ---- health checks ----

// Check reports whether one part of the server works (nil: it does).
type Check func(ctx context.Context) error

var (
	checksMu sync.Mutex
	checks   = map[string]Check{}
)

// RegisterCheck adds a health check under a name (replacing one with the
// same name). /healthz runs them all; e.g. a firewall self-check can be
// registered here.
func RegisterCheck(name string, fn Check) {
	checksMu.Lock()
	defer checksMu.Unlock()
	if fn == nil {
		delete(checks, name)
		return
	}
	checks[name] = fn
}

// RunChecks runs every registered check and returns the failures by name.
func RunChecks(ctx context.Context) map[string]error {
	checksMu.Lock()
	list := make(map[string]Check, len(checks))
	for k, v := range checks {
		list[k] = v
	}
	checksMu.Unlock()
	out := map[string]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, fn := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(ctx); err != nil {
				mu.Lock()
				out[name] = err
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}
