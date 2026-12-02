package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/ops"
)

// /healthz, for an uptime monitor or a load balancer: "ok" (200) when
// every registered check passes (ops.RegisterCheck: Podman works, the data
// folder can be written, the disk isn't full, and whatever else registers,
// such as a firewall self-check), "not ok" (503) otherwise. It needs no
// sign-in and so says nothing more; admins see which check failed as an
// alert.

// healthEvery is how often the checks run in the background, and how old a
// result /healthz may answer with.
const healthEvery = time.Minute

type health struct {
	mu     sync.Mutex
	at     time.Time
	failed map[string]error
	known  map[string]bool // checks that failed at the last run
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	failed := s.health.result(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if len(failed) > 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ok\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

// result is the latest outcome of the checks, run again if it is old.
func (h *health) result(ctx context.Context) map[string]error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.at) > healthEvery/2 || h.failed == nil {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		h.failed = ops.RunChecks(ctx)
		cancel()
		h.at = time.Now()
	}
	return h.failed
}

// watchHealth runs the checks every healthEvery and tells admins when one
// starts or stops failing (the disk has alerts of its own).
func (s *Server) watchHealth() {
	for {
		s.health.mu.Lock()
		s.health.at = time.Time{}
		s.health.mu.Unlock()
		failed := s.health.result(context.Background())
		s.health.mu.Lock()
		before := s.health.known
		now := map[string]bool{}
		for name := range failed {
			now[name] = true
		}
		s.health.known = now
		s.health.mu.Unlock()
		var names []string
		for name := range failed {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if before[name] || name == "disk" {
				continue
			}
			ops.Emit(ops.Event{Kind: "health.failed", Level: ops.Error, Alert: true,
				Attrs: map[string]any{"check": name, "error": failed[name].Error()},
				Text:  fmt.Sprintf("Health check %q fails: %v", name, failed[name])})
		}
		for name := range before {
			if !now[name] && name != "disk" {
				ops.Emit(ops.Event{Kind: "health.ok", Attrs: map[string]any{"check": name},
					Text: fmt.Sprintf("Health check %q passes again", name)})
			}
		}
		time.Sleep(healthEvery)
	}
}
