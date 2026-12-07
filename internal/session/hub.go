package session

import (
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Client is one connected browser (one WebSocket) of a signed-in user.
type Client struct {
	Send chan []byte
	// UserID is whose view this connection gets; SessionHash identifies the
	// login session (to disconnect it on sign-out).
	UserID      string
	SessionHash string

	mu     sync.Mutex
	subs   map[string]bool
	known  map[string]bool // "p:<id>" / "s:<id>" the client has been sent
	closed bool
	kill   func()
	done   chan struct{} // closed when it leaves the hub
	gone   sync.Once

	// What the page last reported (SetPresence), and when.
	page  Page
	visAt time.Time
	// inputAt is when the person last touched the page (from Page.Idle).
	inputAt time.Time
}

func NewClient(userID, sessionHash string, kill func()) *Client {
	return &Client{Send: make(chan []byte, 2048), UserID: userID, SessionHash: sessionHash,
		subs: map[string]bool{}, known: map[string]bool{}, kill: kill, done: make(chan struct{})}
}

// Done is closed once the client has left the hub (its page went).
func (c *Client) Done() <-chan struct{} { return c.done }

// enqueue never blocks: a client that cannot keep up is disconnected and
// will resynchronise from a fresh snapshot when it reconnects.
func (c *Client) enqueue(b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	select {
	case c.Send <- b:
	default:
		c.closed = true
		go c.kill()
	}
}

// Enqueue queues a raw message for this client.
func (c *Client) Enqueue(b []byte) { c.enqueue(b) }

func (c *Client) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
}

// Kill disconnects the client.
func (c *Client) Kill() { go c.kill() }

func (c *Client) know(key string) {
	c.mu.Lock()
	c.known[key] = true
	c.mu.Unlock()
}

// forget reports whether the client knew key, and forgets it.
func (c *Client) forget(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.known[key] {
		delete(c.known, key)
		return true
	}
	return false
}

func (c *Client) unsubscribe(sid string) {
	c.mu.Lock()
	delete(c.subs, sid)
	c.mu.Unlock()
}

// foregroundTTL is how long a page's report that it is in front of the
// user holds: the page repeats it while visible, and one frozen in the
// background (as phones do) stops repeating it without saying so.
const foregroundTTL = 45 * time.Second

// ActiveIdle is how long after the person's last input a page in front
// of them still counts as in use: a tab left focused while they walk away
// stops counting after it.
const ActiveIdle = 3 * time.Minute

// Page is what an open Collie page reports about the person in front of
// it (on change, and every 20 seconds while it is visible).
type Page struct {
	Visible bool // shown on the screen
	Focused bool // and its window has the focus
	// Idle is the time since the person's last input on the page (pointer,
	// key, touch, scroll).
	Idle time.Duration
	// Session is the session it shows ("": none).
	Session string
	// Notifies: the page shows notifications itself (they are turned on
	// and allowed there).
	Notifies bool
	// PushID is its browser's Web Push registration ("": none).
	PushID string
}

// SetPresence records what the page reports.
func (c *Client) SetPresence(p Page) {
	now := time.Now()
	p.Idle = max(p.Idle, 0)
	c.mu.Lock()
	c.page, c.visAt, c.inputAt = p, now, now.Add(-p.Idle)
	c.mu.Unlock()
}

// Foreground reports whether a page of userID in the browser registered as
// pushID is in front of them: that browser shows notifications itself.
func (h *Hub) Foreground(userID, pushID string) bool {
	if pushID == "" {
		return false
	}
	found := false
	h.each(func(c *Client) {
		c.mu.Lock()
		if !c.closed && c.UserID == userID && c.page.PushID == pushID && c.page.Visible && time.Since(c.visAt) < foregroundTTL {
			found = true
		}
		c.mu.Unlock()
	})
	return found
}

// Presence is whether a user is using Collie right now, on any of their
// devices: a page of theirs is visible and focused, and they touched it
// within ActiveIdle.
type Presence struct {
	Active bool
	// Notifies: one of the pages in use shows notifications itself.
	Notifies bool
	// Sessions are the sessions the pages in use show.
	Sessions []string
}

// Shows reports whether a page in use shows the session.
func (p Presence) Shows(sid string) bool { return slices.Contains(p.Sessions, sid) }

// Presence reports whether userID is using Collie right now, and where.
func (h *Hub) Presence(userID string) Presence {
	var p Presence
	now := time.Now()
	h.each(func(c *Client) {
		c.mu.Lock()
		defer c.mu.Unlock()
		pg := c.page
		if c.closed || c.UserID != userID || !pg.Visible || !pg.Focused ||
			now.Sub(c.visAt) >= foregroundTTL || now.Sub(c.inputAt) >= ActiveIdle {
			return
		}
		p.Active = true
		p.Notifies = p.Notifies || pg.Notifies
		if pg.Session != "" {
			p.Sessions = append(p.Sessions, pg.Session)
		}
	})
	return p
}

// resetKnown records what a freshly sent state contained.
func (c *Client) resetKnown(projects []model.Project, sessions []model.Session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.known = map[string]bool{}
	for _, p := range projects {
		c.known["p:"+p.ID] = true
	}
	for _, s := range sessions {
		c.known["s:"+s.ID] = true
	}
}

// Init records the state sent on connect.
func (c *Client) Init(projects []model.Project, sessions []model.Session) {
	c.resetKnown(projects, sessions)
}

type Hub struct {
	mu      sync.RWMutex
	clients map[*Client]struct{}
	onAdd   func(*Client) // Remote.Connected
}

func NewHub() *Hub { return &Hub{clients: map[*Client]struct{}{}} }

func (h *Hub) Add(c *Client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	if h.onAdd != nil {
		h.onAdd(c)
	}
}

func (h *Hub) Remove(c *Client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	c.Close()
	c.gone.Do(func() { close(c.done) })
}

func (h *Hub) each(fn func(c *Client)) {
	h.mu.RLock()
	list := make([]*Client, 0, len(h.clients))
	for c := range h.clients {
		list = append(list, c)
	}
	h.mu.RUnlock()
	for _, c := range list {
		fn(c)
	}
}

// Each calls fn for every connected client.
func (h *Hub) Each(fn func(c *Client)) { h.each(fn) }

// Users lists the users with a connected page, each once.
func (h *Hub) Users() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := map[string]bool{}
	var out []string
	for c := range h.clients {
		if !seen[c.UserID] {
			seen[c.UserID] = true
			out = append(out, c.UserID)
		}
	}
	return out
}

// Broadcast sends a message to everyone (only for data visible to all).
func (h *Hub) Broadcast(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.each(func(c *Client) { c.enqueue(b) })
}

// BroadcastWhere sends a message to the clients whose user matches.
func (h *Hub) BroadcastWhere(v any, match func(userID string) bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.each(func(c *Client) {
		if match(c.UserID) {
			c.enqueue(b)
		}
	})
}

// KillSession disconnects the clients of a login session (or, with
// hash "", all clients of userID).
func (h *Hub) KillSession(userID, hash string) {
	h.each(func(c *Client) {
		if (hash != "" && c.SessionHash == hash) || (hash == "" && c.UserID == userID) {
			c.Kill()
		}
	})
}

func (h *Hub) publish(sid string, b []byte) {
	h.each(func(c *Client) {
		c.mu.Lock()
		ok := c.subs[sid]
		c.mu.Unlock()
		if ok {
			c.enqueue(b)
		}
	})
}

func (h *Hub) subscribers(sid string) int {
	n := 0
	h.each(func(c *Client) {
		c.mu.Lock()
		if c.subs[sid] {
			n++
		}
		c.mu.Unlock()
	})
	return n
}
