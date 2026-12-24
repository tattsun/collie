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
	"github.com/tattsun/collie/internal/sandbox"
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

// MetricsQuery is what Options.MetricsElsewhere asks the other servers.
type MetricsQuery struct {
	// Server is the one to ask for Range ("": none).
	Server string
	// Range is a range of the history, or metrics.Live.
	Range string
	// Others: ask all the others for their latest sample too (for the
	// list of servers).
	Others bool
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

// procView is a process (admins only), with the project and the person
// whose container it runs in.
type procView struct {
	metrics.Proc
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Owner       string `json:"owner,omitempty"`
	OwnerName   string `json:"ownerName,omitempty"`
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

// theirKeys are what is passed on of another server's answer: what it
// tells of itself, and for admins, who uses it, its disks and its
// processes (as this server tells of itself).
var (
	theirKeys      = []string{"range", "at", "host", "now", "series", "live"}
	theirAdminKeys = []string{"people", "disks", "procs"}
)

// getMetrics answers GET /api/metrics?range=1h|24h|7d|30d|now|live
// [&server=id][&list=1]: this server's metrics, or another's (server;
// see Options.MetricsElsewhere), with the list of servers when there are
// others. Range live is the machine right now (metrics.LiveView, and for
// admins its busiest processes); asked every few seconds, it comes with
// the list of servers only when list is 1.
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
	q := r.URL.Query()
	rng := q.Get("range")
	if rng == "" {
		rng = "1h"
	}
	live := rng == metrics.Live
	latest, _ := sm.View(metrics.Now)
	own, ok := latest, true
	if !live {
		own, ok = sm.View(rng)
	}
	if !ok {
		httpError(w, http.StatusBadRequest, "no such range")
		return
	}
	server := q.Get("server")
	list := rng != metrics.Now && (!live || q.Get("list") == "1")
	var others []ServerMetrics
	if s.opt.MetricsElsewhere != nil && (list || server != "" && rng != metrics.Now) {
		ctx, cancel := context.WithTimeout(r.Context(), metricsElsewhereWait)
		others = s.opt.MetricsElsewhere(ctx, u, MetricsQuery{Server: server, Range: rng, Others: list})
		cancel()
	}
	var out map[string]any
	if server == "" {
		out = map[string]any{"range": rng, "at": own.At, "host": own.Host, "now": own.Now}
		if own.Series != nil {
			out["series"] = own.Series
		}
		if live {
			lv := sm.Live()
			out["live"] = lv
			if u.Admin {
				out["procs"] = s.procViews(lv.Top)
			}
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
			keys := theirKeys
			if u.Admin {
				keys = append(slices.Clip(keys), theirAdminKeys...)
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
	if list && len(others) > 0 {
		lines := []serverSummary{{At: latest.At, Host: &latest.Host, Now: latest.Now}}
		for _, o := range others {
			lines = append(lines, summarize(o)) // (a live answer has the latest sample too)
		}
		out["servers"] = lines
	}
	if len(others) > 0 {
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
// people in its metrics (and of those whose containers its processes run
// in): this server's users, for whom it runs projects.
func (s *Server) nameThePeople(out map[string]any) {
	fill := func(key, id, name string) {
		list, _ := out[key].([]any)
		for _, p := range list {
			m, _ := p.(map[string]any)
			if m == nil {
				continue
			}
			if n, _ := m[name].(string); n != "" {
				continue
			}
			uid, _ := m[id].(string)
			if u, ok := s.users.User(uid); ok && uid != "" {
				m[name] = u.Name
			}
		}
	}
	fill("people", "id", "name")
	fill("procs", "owner", "ownerName")
}

// procViews are the processes with the project and the person whose
// container each runs in.
func (s *Server) procViews(ps []metrics.Proc) []procView {
	byID := map[string]sandbox.ContainerInfo{}
	for _, c := range s.ctrs.list(s.m) {
		byID[c.ID] = c
	}
	out := make([]procView, len(ps))
	for i, p := range ps {
		out[i] = procView{Proc: p}
		c, ok := byID[p.Container]
		if !ok {
			continue
		}
		out[i].Project, out[i].Owner = c.ProjectID, c.UserID
		if pr, ok := s.m.Store().Project(c.ProjectID); ok {
			out[i].ProjectName = pr.Name
		}
		if u, ok := s.users.User(c.UserID); ok && c.UserID != "" {
			out[i].OwnerName = u.Name
		}
	}
	return out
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
	for _, c := range s.ctrs.list(s.m) {
		if c.UserID != "" {
			get(c.UserID).Containers++
		}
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

// runningContainers lists the running project containers, asking Podman
// at most every containersEvery. When Podman can't say, the last list
// stands (for a while: none is better than an old one).
type runningContainers struct {
	mu   sync.Mutex
	at   time.Time // asked
	ok   time.Time // answered
	last []sandbox.ContainerInfo
}

const (
	containersEvery = 20 * time.Second
	containersStale = 3 * time.Minute
)

func (c *runningContainers) list(m *session.Manager) []sandbox.ContainerInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < containersEvery {
		return c.last
	}
	c.at = time.Now()
	sb := m.Sandbox()
	if sb == nil || !sb.Available() {
		c.last = nil
		return nil
	}
	list, err := sb.RunningList()
	if err != nil {
		if time.Since(c.ok) > containersStale {
			c.last = nil
		}
		return c.last
	}
	c.last, c.ok = list, c.at
	return list
}
