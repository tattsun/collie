package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/metrics"
	"github.com/tattsun/collie/internal/model"
)

// Admins see the server's metrics, with who is using what; everyone else
// only once an admin lets them, and without who.
func TestMetricsForAdminsUnlessPublic(t *testing.T) {
	sm := metrics.New(metrics.Config{Usage: func() metrics.Usage { return metrics.Usage{People: 1, Working: 2} }})
	sm.Sample()
	s := newTestServer(t, Options{Metrics: sm})
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(uid string) reqOpt {
		secret, err := s.users.NewSession(uid, "test", "")
		if err != nil {
			t.Fatal(err)
		}
		return cookie(sessionCookie, secret)
	}
	admin, member := signIn(s.owner), signIn(bob.ID)
	read := func(w interface{ Result() *http.Response }, code int) map[string]any {
		t.Helper()
		res := w.Result()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		if res.StatusCode != code {
			t.Fatalf("status %d, want %d: %v", res.StatusCode, code, out)
		}
		return out
	}

	read(s.do("GET", "/api/metrics", "", member), http.StatusForbidden)
	out := read(s.do("GET", "/api/metrics?range=24h", "", admin), http.StatusOK)
	if out["range"] != "24h" || out["series"] == nil || out["public"] != false {
		t.Fatalf("admin: %v", out)
	}
	if _, ok := out["people"]; !ok {
		t.Fatal("the admin doesn't see who is using what")
	}
	now, _ := out["now"].(map[string]any)
	if now["working"] != float64(2) || now["people"] != float64(1) {
		t.Fatalf("now: %v", now)
	}
	read(s.do("GET", "/api/metrics?range=1y", "", admin), http.StatusBadRequest)
	if _, ok := out["servers"]; ok {
		t.Fatal("a list of servers without others")
	}

	// Let everyone see them.
	if w := s.do("PATCH", "/api/admin/settings", `{"metricsPublic":true}`, member); w.Code != http.StatusForbidden {
		t.Fatalf("a member changed the setting: %d", w.Code)
	}
	set := read(s.do("PATCH", "/api/admin/settings", `{"metricsPublic":true}`, admin), http.StatusOK)
	if set["metricsPublic"] != true || !s.m.Store().Settings().MetricsPublic {
		t.Fatalf("settings: %v", set)
	}
	st := read(s.do("GET", "/api/state", "", member), http.StatusOK)
	if st["metricsPublic"] != true {
		t.Fatalf("state: metricsPublic %v", st["metricsPublic"])
	}
	out = read(s.do("GET", "/api/metrics?range=7d", "", member), http.StatusOK)
	if out["series"] == nil {
		t.Fatalf("member: %v", out)
	}
	for _, k := range []string{"people", "disks", "public"} {
		if _, ok := out[k]; ok {
			t.Fatalf("a member sees %s", k)
		}
	}
	read(s.do("PATCH", "/api/admin/settings", `{"metricsPublic":false}`, admin), http.StatusOK)
	read(s.do("GET", "/api/metrics", "", member), http.StatusForbidden)

	// Without a sampler there is nothing to see.
	s2 := newTestServer(t, Options{})
	secret, _ := s2.users.NewSession(s2.owner, "test", "")
	if w := s2.do("GET", "/api/metrics", "", cookie(sessionCookie, secret)); w.Code != http.StatusNotFound {
		t.Fatalf("no sampler: %d", w.Code)
	}
}

// Other servers' metrics: a line each in the list, and one's in full when
// asked for; the people there are named as this server knows them.
func TestMetricsElsewhere(t *testing.T) {
	sm := metrics.New(metrics.Config{})
	sm.Sample()
	var asked []string
	var s *testServer
	s = newTestServer(t, Options{Metrics: sm, MetricsElsewhere: func(_ context.Context, u auth.User, server, rng string) []ServerMetrics {
		asked = append(asked, u.ID+" "+server+" "+rng)
		r := "now"
		if server == "n1" {
			r = rng
		}
		// (n1 gives anyone the people and disks: this server passes
		// them on to admins only.)
		body, _ := json.Marshal(map[string]any{"range": r, "at": 5, "host": map[string]any{"cpus": 4}, "now": map[string]any{"cpu": 12.5},
			"people": []map[string]any{{"id": s.owner, "working": 1}}, "disks": []any{map[string]any{"path": "/srv"}}, "public": true, "other": 1})
		return []ServerMetrics{{ID: "n1", Name: "gpu", Metrics: body}, {ID: "n2", Name: "old", Offline: true},
			{ID: "n3", Name: "null", Metrics: json.RawMessage("null")}}
	}})
	secret, _ := s.users.NewSession(s.owner, "test", "")
	admin := cookie(sessionCookie, secret)

	var out struct {
		Server  string           `json:"server"`
		Servers []map[string]any `json:"servers"`
		Range   string           `json:"range"`
		People  []map[string]any `json:"people"`
		Now     map[string]any   `json:"now"`
		Offline bool             `json:"offline"`
	}
	get := func(path string, code int) {
		t.Helper()
		out.Servers, out.People, out.Now, out.Offline = nil, nil, nil, false
		w := s.do("GET", path, "", admin)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
	}
	get("/api/metrics?range=24h", http.StatusOK)
	if len(out.Servers) != 4 || out.Servers[0]["id"] != "" || out.Servers[1]["name"] != "gpu" || out.Servers[2]["offline"] != true {
		t.Fatalf("servers: %v", out.Servers)
	}
	if now, _ := out.Servers[1]["now"].(map[string]any); now["cpu"] != 12.5 {
		t.Fatalf("n1's line: %v", out.Servers[1])
	}
	get("/api/metrics?range=24h&server=n1", http.StatusOK)
	if out.Server != "n1" || out.Range != "24h" || out.Now["cpu"] != 12.5 || len(out.Servers) != 4 {
		t.Fatalf("n1: %+v", out)
	}
	if len(out.People) != 1 || out.People[0]["name"] != "admin" {
		t.Fatalf("people there: %v", out.People)
	}
	get("/api/metrics?range=24h&server=n2", http.StatusOK)
	if !out.Offline {
		t.Fatalf("n2 isn't offline: %+v", out)
	}
	get("/api/metrics?range=24h&server=n3", http.StatusOK)
	if out.Now != nil || out.Range != "24h" {
		t.Fatalf("n3 answered null: %+v", out)
	}
	get("/api/metrics?range=24h&server=nope", http.StatusNotFound)

	// A member, while an admin lets everyone see metrics: n1's numbers,
	// not who is using it, its disks or its setting.
	bob, err := s.users.CreateUser("bob", "Bob", false)
	if err != nil {
		t.Fatal(err)
	}
	s.m.Store().UpdateSettings(func(st *model.Settings) { st.MetricsPublic = true })
	secret, _ = s.users.NewSession(bob.ID, "test", "")
	w := s.do("GET", "/api/metrics?range=24h&server=n1", "", cookie(sessionCookie, secret))
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil || w.Code != http.StatusOK {
		t.Fatalf("member: %d %s", w.Code, w.Body.String())
	}
	if now, _ := raw["now"].(map[string]any); now["cpu"] != 12.5 {
		t.Fatalf("member: %v", raw)
	}
	for _, k := range []string{"people", "disks", "public", "other"} {
		if _, ok := raw[k]; ok {
			t.Fatalf("a member sees n1's %s", k)
		}
	}
	if want := s.owner + " n1 24h"; asked[1] != want {
		t.Fatalf("asked %q, want %q", asked[1], want)
	}
	// The latest sample alone never asks the others (that is what they
	// are asked for).
	n := len(asked)
	get("/api/metrics?range=now", http.StatusOK)
	if len(asked) != n || out.Servers != nil {
		t.Fatalf("range now asked the others: %v", asked[n:])
	}
}
