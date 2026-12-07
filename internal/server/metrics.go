package server

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/metrics"
	"github.com/tattsun/collie/internal/session"
)

// The server's metrics (package metrics): how loaded the machine is and
// how much Collie is used, over the last hour to the last 30 days. Admins
// see them, under Admin → Metrics; everyone else too while an admin lets
// them (model.Settings.MetricsPublic), at #/metrics. Only admins see the
// disks' paths and who is using what.

// ServerMetrics is another server's metrics (see Options.MetricsElsewhere).
type ServerMetrics struct {
	ID   string
	Name string
	// Metrics is its answer to GET /api/metrics (nil: none, Offline or
	// Error says why).
	Metrics json.RawMessage
	Offline bool
	Error   string
}

// metricsElsewhereWait bounds the wait for other servers' metrics.
const metricsElsewhereWait = 8 * time.Second

func (s *Server) metricsRoutes() {
	s.mux.HandleFunc("GET /api/metrics", s.getMetrics)
}

// maySeeMetrics: admins, and everyone while an admin lets them.
func (s *Server) maySeeMetrics(u auth.User) bool {
	return u.Admin || s.m.Store().Settings().MetricsPublic
}

// personActivity is what someone is doing on the server now (admins only).
type personActivity struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Online     bool   `json:"online,omitempty"` // a page of theirs is open
	Working    int    `json:"working,omitempty"`
	Waiting    int    `json:"waiting,omitempty"`
	Containers int    `json:"containers,omitempty"`
}

// serverSummary is a server as the list of servers shows it: its latest
// sample.
type serverSummary struct {
	ID      string                 `json:"id"`
	Name    string                 `json:"name,omitempty"`
	At      int64                  `json:"at,omitempty"`
	Host    *metrics.Host          `json:"host,omitempty"`
	Now     map[string]metrics.Num `json:"now,omitempty"`
	Offline bool                   `json:"offline,omitempty"`
	Error   string                 `json:"error,omitempty"`
}

// getMetrics answers GET /api/metrics?range=1h|24h|7d|30d|now[&server=id]:
// this server's metrics, or another's (server; see
// Options.MetricsElsewhere), with the list of servers when there are
// others.
func (s *Server) getMetrics(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	if !s.maySeeMetrics(u) {
		httpError(w, http.StatusForbidden, "only admins see the server's metrics, unless an admin lets everyone")
		return
	}
	sm := s.opt.Metrics
	if sm == nil {
		httpError(w, http.StatusNotFound, "this server doesn't record metrics")
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "1h"
	}
	own, ok := sm.View(rng)
	if !ok {
		httpError(w, http.StatusBadRequest, "no such range")
		return
	}
	server := r.URL.Query().Get("server")
	var others []ServerMetrics
	if s.opt.MetricsElsewhere != nil && rng != metrics.Now {
		ctx, cancel := context.WithTimeout(r.Context(), metricsElsewhereWait)
		others = s.opt.MetricsElsewhere(ctx, u, server, rng)
		cancel()
	}
	var out map[string]any
	if server == "" {
		out = map[string]any{"range": own.Range, "at": own.At, "host": own.Host, "now": own.Now}
		if own.Series != nil {
			out["series"] = own.Series
		}
		if u.Admin {
			out["people"] = s.peopleActivity()
			if s.opt.Disk != nil {
				out["disks"] = s.opt.Disk.Last()
			}
		}
	} else {
		i := slices.IndexFunc(others, func(x ServerMetrics) bool { return x.ID == server })
		if i < 0 {
			httpError(w, http.StatusNotFound, "no such server")
			return
		}
		o := others[i]
		out = map[string]any{"range": rng}
		if o.Metrics != nil {
			var theirs map[string]any
			if err := json.Unmarshal(o.Metrics, &theirs); err != nil || theirs == nil {
				o.Error = "its answer couldn't be read"
			}
			// What it says of itself, and only to whom this server would
			// say as much of itself.
			keys := []string{"range", "at", "host", "now", "series"}
			if u.Admin {
				keys = append(keys, "people", "disks")
			}
			for _, k := range keys {
				if v, ok := theirs[k]; ok {
					out[k] = v
				}
			}
		}
		if o.Offline {
			out["offline"] = true
		}
		if o.Error != "" {
			out["error"] = o.Error
		}
		s.nameThePeople(out)
	}
	if len(others) > 0 {
		list := []serverSummary{{At: own.At, Host: &own.Host, Now: own.Now}}
		for _, o := range others {
			list = append(list, summarize(o))
		}
		out["servers"] = list
		out["server"] = server
	}
	if u.Admin {
		out["public"] = s.m.Store().Settings().MetricsPublic
	}
	writeJSON(w, out)
}

// summarize is another server's line in the list of servers.
func summarize(o ServerMetrics) serverSummary {
	x := serverSummary{ID: o.ID, Name: o.Name, Offline: o.Offline, Error: o.Error}
	if o.Metrics != nil {
		var v metrics.View
		if err := json.Unmarshal(o.Metrics, &v); err != nil {
			x.Error = "its answer couldn't be read"
		} else {
			x.At, x.Host, x.Now = v.At, &v.Host, v.Now
		}
	}
	return x
}

// nameThePeople fills in the names another server didn't know of the
// people in its metrics: this server's users, for whom it runs projects.
func (s *Server) nameThePeople(out map[string]any) {
	list, _ := out["people"].([]any)
	for _, p := range list {
		m, _ := p.(map[string]any)
		if m == nil {
			continue
		}
		if name, _ := m["name"].(string); name != "" {
			continue
		}
		id, _ := m["id"].(string)
		if u, ok := s.users.User(id); ok {
			m["name"] = u.Name
		}
	}
}

// peopleActivity is who is using the server now: with a page open, with
// agents at work or waiting, or with containers running; the busiest
// first.
func (s *Server) peopleActivity() []personActivity {
	by := map[string]*personActivity{}
	get := func(id string) *personActivity {
		if p := by[id]; p != nil {
			return p
		}
		p := &personActivity{ID: id}
		if u, ok := s.users.User(id); ok {
			p.Name = u.Name
		}
		by[id] = p
		return p
	}
	for _, id := range s.m.Hub().Users() {
		get(id).Online = true
	}
	for id, a := range s.m.ActivityByOwner() {
		if id == "" {
			continue
		}
		p := get(id)
		p.Working, p.Waiting = a.Working, a.Waiting
	}
	for id, n := range s.ctrs.byUser(s.m) {
		get(id).Containers = n
	}
	out := make([]personActivity, 0, len(by))
	for _, p := range by {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b personActivity) int {
		return cmp.Or(cmp.Compare(b.Working, a.Working), cmp.Compare(b.Waiting, a.Waiting),
			cmp.Compare(b.Containers, a.Containers), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// containerCounts counts the running project containers by user, asking
// Podman at most every containerCountsEvery. When Podman can't say, the
// last counts stand (for a while: none are better than old ones).
type containerCounts struct {
	mu     sync.Mutex
	at     time.Time // asked
	ok     time.Time // answered
	counts map[string]int
}

const (
	containerCountsEvery = 20 * time.Second
	containerCountsStale = 3 * time.Minute
)

func (c *containerCounts) byUser(m *session.Manager) map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < containerCountsEvery {
		return c.counts
	}
	c.at = time.Now()
	sb := m.Sandbox()
	if sb == nil || !sb.Available() {
		c.counts = nil
		return nil
	}
	counts, err := sb.RunningByUser()
	if err != nil {
		if time.Since(c.ok) > containerCountsStale {
			c.counts = nil
		}
		return c.counts
	}
	delete(counts, "")
	c.counts, c.ok = counts, c.at
	return counts
}
