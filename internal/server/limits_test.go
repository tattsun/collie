package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/sandbox"
)

// Settings → Containers and storage: the default limits of containers. Only admins read
// and change them, with a recent passkey check; values are checked; a
// change reaches the containers' limits and the projects' grey defaults,
// and the audit log says who changed what to what.
func TestContainerDefaultLimits(t *testing.T) {
	s := newAuditedServer(t, Options{})
	root := s.signIn(t, s.owner)
	bob, _ := s.users.CreateUser("bob", "", false)
	me := s.signIn(t, bob.ID)
	sb := s.m.Sandbox()
	server := sb.ServerLimits()

	type view struct {
		Memory       string          `json:"containerMemory"`
		CPUs         string          `json:"containerCpus"`
		Pids         int             `json:"containerPids"`
		ServerLimits *sandbox.Limits `json:"serverLimits"`
		Machine      *struct {
			Memory int64 `json:"memory"`
			CPUs   int   `json:"cpus"`
		} `json:"machine"`
	}
	read := func(body []byte) view {
		var v view
		if err := json.Unmarshal(body, &v); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		return v
	}
	get := func(as reqOpt) view {
		t.Helper()
		w := s.do("GET", "/api/admin/settings", "", as)
		if w.Code != http.StatusOK {
			t.Fatalf("GET: %d %s", w.Code, w.Body.String())
		}
		return read(w.Body.Bytes())
	}

	// Members neither read nor change them.
	if w := s.do("GET", "/api/admin/settings", "", me); w.Code != http.StatusForbidden {
		t.Errorf("member read: %d", w.Code)
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"containerMemory":"8g"}`, me); w.Code != http.StatusForbidden {
		t.Errorf("member change: %d", w.Code)
	}
	if st := s.m.Store().Settings(); st.ContainerMemory != "" {
		t.Fatalf("a member's change was stored: %+v", st)
	}

	// Unset: the server's, which the page shows in grey, with the machine.
	v := get(root)
	if v.Memory != "" || v.CPUs != "" || v.Pids != 0 || v.ServerLimits == nil || *v.ServerLimits != server || v.Machine == nil || v.Machine.CPUs < 1 {
		t.Fatalf("unset: %+v", v)
	}

	// Bad values are refused, and nothing is stored.
	bad := []string{
		`{"containerMemory":"8gb"}`, `{"containerMemory":"8"}`,
		`{"containerCpus":"two"}`, `{"containerCpus":"100000"}`,
		`{"containerPids":-1}`, `{"containerPids":10}`,
		`{"containerMemory":"1g","containerCpus":"x"}`,
	}
	if mem, _ := sb.Machine(); mem > 0 { // (unknown on a Mac, which has no containers)
		bad = append(bad, `{"containerMemory":"100000g"}`)
	}
	for _, body := range bad {
		if w := s.do("PATCH", "/api/admin/settings", body, root); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	if st := s.m.Store().Settings(); st.ContainerMemory != "" || st.ContainerCPUs != "" || st.ContainerPids != 0 {
		t.Fatalf("a refused change was stored: %+v", st)
	}

	// An admin sets them (trimmed).
	w := s.do("PATCH", "/api/admin/settings", `{"containerMemory":" 1g ","containerCpus":"1","containerPids":512}`, root)
	if w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body.String())
	}
	if v := read(w.Body.Bytes()); v.Memory != "1g" || v.CPUs != "1" || v.Pids != 512 {
		t.Fatalf("answer: %+v", v)
	}
	want := sandbox.Limits{Memory: "1g", CPUs: "1", Pids: 512}
	if got := sb.DefaultLimits(); got != want {
		t.Errorf("the containers' default: %+v, want %+v", got, want)
	}
	if st := sb.Status(); st.Memory != "1g" || st.CPUs != "1" || st.Pids != 512 {
		t.Errorf("the projects' grey default: %s %s %d", st.Memory, st.CPUs, st.Pids)
	}

	// Others' settings leave them alone; one field changes alone.
	if w := s.do("PATCH", "/api/admin/settings", `{"archiveDays":30}`, root); w.Code != http.StatusOK {
		t.Fatalf("other setting: %d", w.Code)
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"containerCpus":""}`, root); w.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", w.Code, w.Body.String())
	}
	want.CPUs = server.CPUs
	if got := sb.DefaultLimits(); got != want {
		t.Errorf("after clearing the CPUs: %+v, want %+v", got, want)
	}

	// The audit log: who changed which, from what to what; the changes of
	// the limits alone are no "settings changed" too.
	var got []audit.Entry
	for _, e := range s.entries(t, audit.Filter{Actions: []string{audit.SettingsServer}}) {
		if e.Detail["containerLimits"] != nil {
			got = append(got, e)
		}
	}
	if len(got) != 2 {
		t.Fatalf("%d entries: %+v", len(got), got)
	}
	first, second := got[len(got)-1], got[0] // (newest first)
	if first.Actor != s.owner || first.Scope != audit.ScopeSystem || first.IP == "" ||
		first.Detail["memory"] != "1g" || first.Detail["memoryWas"] != "" || first.Detail["cpus"] != "1" ||
		fmt.Sprint(first.Detail["pids"]) != "512" || fmt.Sprint(first.Detail["pidsWas"]) != "0" {
		t.Errorf("first: %+v", first)
	}
	if ch, _ := json.Marshal(second.Detail["containerLimits"]); string(ch) != `["cpus"]` || second.Detail["cpusWas"] != "1" || second.Detail["cpus"] != "" {
		t.Errorf("second: %+v", second)
	}
	if n := len(s.entries(t, audit.Filter{Actions: []string{"settings.changed"}})); n != 1 {
		t.Errorf("%d settings.changed entries, want the archive days' alone", n)
	}

	// A stale passkey check isn't enough.
	s.stalePasskeyCheck(t)
	if w := s.do("PATCH", "/api/admin/settings", `{"containerMemory":"2g"}`, root); !reauthAsked(w) {
		t.Errorf("stale check: %d", w.Code)
	}

	// The desktop app has no containers: no fields, no change.
	s.opt.Desktop = true
	root = s.signIn(t, s.owner)
	if v := get(root); v.ServerLimits != nil || v.Machine != nil {
		t.Errorf("desktop: %+v", v)
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"containerMemory":"2g"}`, root); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no containers") {
		t.Errorf("desktop change: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("PATCH", "/api/admin/settings", `{"archiveDays":10}`, root); w.Code != http.StatusOK {
		t.Errorf("desktop, other setting: %d %s", w.Code, w.Body.String())
	}
	if st := s.m.Store().Settings(); st.ContainerMemory != "1g" || st.ArchiveDays != 10 {
		t.Errorf("desktop: stored %+v", st)
	}
}
