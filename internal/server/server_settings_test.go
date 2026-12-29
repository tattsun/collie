package server

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/metrics"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/update"
)

// machine is groupPeople's server with a container of bob's in acme's project,
// an image of its own (hush-image), a folder that no project uses any more
// (old), and a newer release out, whose download doesn't come to an end.
type machine struct {
	*testServer
	as         map[string]reqOpt
	ids        map[string]string
	up         *update.Updater
	image, old string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	s, as, _, ids := groupPeople(t)
	as["nobody"] = func(*http.Request) {}
	m := &machine{testServer: s, as: as, ids: ids}
	ps := fmt.Sprintf(`[{"Id":"c1","Names":["collie-shop-bob"],"State":"running","Labels":{"collie.project":"shop","collie.user":"%s"}}]`, ids["bob"])
	script := `#!/bin/sh
case "$*" in
  *"image inspect"*) echo sha256:0123456789abcdef ;;
  *"ps -a --format json"*) echo '` + ps + `' ;;
  *"--format json"*) echo '[]' ;;
  "kill "*|*" kill "*) echo "$*" >> "$(dirname "$0")/killed" ;;
esac
`
	if err := os.WriteFile(s.podman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := s.m.Sandbox().PutImage(sandbox.ImageDef{Name: "hush-image", Containerfile: "RUN true"})
	if err != nil {
		t.Fatal(err)
	}
	m.image = d.ID
	for end := time.Now().Add(10 * time.Second); s.m.Sandbox().SetDefaultImage(d.ID) != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the image isn't ready")
		}
	}
	if err := s.m.Sandbox().SetDefaultImage(""); err != nil {
		t.Fatal(err)
	}
	m.old = filepath.Join(s.m.Config().ProjectRoot, "users", "bob", "hush-site")
	m.leaveOver(t)

	done := make(chan struct{})
	var releases *httptest.Server
	releases = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			select {
			case <-r.Context().Done():
			case <-done:
			}
			return
		}
		assets := []map[string]any{}
		for _, name := range []string{update.AssetName(), "SHA256SUMS", "SHA256SUMS.sig"} {
			assets = append(assets, map[string]any{"name": name, "url": releases.URL + "/assets/" + name, "size": 1})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": "v0.7.88", "body": "hush-notes", "assets": assets})
	}))
	t.Cleanup(releases.Close)
	t.Cleanup(func() { close(done) })
	key, _, _ := ed25519.GenerateKey(nil)
	m.up = update.New(update.Config{Source: update.Source{Repo: "example/collie", API: releases.URL, Keys: []ed25519.PublicKey{key}}, DataDir: t.TempDir(),
		Current: "0.7.87", Exe: filepath.Join(t.TempDir(), "collie"), Unit: "collie.service", Launch: func([]string) error { return nil }})
	t.Cleanup(m.up.Cancel)
	if err := m.up.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.opt.Updater = m.up
	s.opt.Metrics = metrics.New(metrics.Config{Usage: func() metrics.Usage { return metrics.Usage{People: 1, Working: 2} }})
	s.opt.Metrics.Sample()
	return m
}

func (m *machine) leaveOver(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(m.old, 0o755); err != nil {
		t.Fatal(err)
	}
}

// stands is all of what can be changed here, to tell whether something was.
func (m *machine) stands() string {
	def, images := m.m.Sandbox().Images()
	_, err := os.Stat(m.old)
	killed, _ := os.ReadFile(filepath.Join(filepath.Dir(m.podman), "killed"))
	u := m.up.Status()
	return fmt.Sprintf("%+v | default %q of %+v | left over %t | killed %q | update %q auto %t", m.m.Store().Settings(), def, images, err == nil, killed, u.Phase, u.Auto)
}

// change is one of what an admin does with the server itself.
type change struct {
	what, method, path, body string
	passkey                  bool // of the last 15 minutes
	keeps                    bool // it changes nothing that stands
}

func (m *machine) changes() []change {
	image := "/api/admin/images/" + m.image
	confirm, _ := json.Marshal(map[string]string{"path": m.old, "confirm": "hush-site"})
	return []change{
		{what: "read the settings", method: "GET", path: "/api/admin/settings", keeps: true},
		{what: "a limit", method: "PATCH", path: "/api/admin/settings", body: `{"maxContainers":3}`, passkey: true},
		{what: "default limits", method: "PATCH", path: "/api/admin/settings", body: `{"containerMemory":"1g"}`, passkey: true},
		{what: "what is kept", method: "PATCH", path: "/api/admin/settings", body: `{"archiveDays":30}`, passkey: true},
		{what: "metrics for everyone", method: "PATCH", path: "/api/admin/settings", body: `{"metricsPublic":true}`, passkey: true},
		{what: "read the containers", method: "GET", path: "/api/admin/containers", keeps: true},
		{what: "kill a container", method: "POST", path: "/api/admin/containers/kill", body: `{"projectId":"shop","userId":"` + m.ids["bob"] + `"}`},
		{what: "read the images", method: "GET", path: "/api/admin/images", keeps: true},
		{what: "a new image", method: "POST", path: "/api/admin/images", body: `{"name":"other","containerfile":"RUN true"}`, passkey: true},
		{what: "change an image", method: "PUT", path: image, body: `{"name":"hush-image","containerfile":"RUN false"}`, passkey: true},
		{what: "the default image", method: "PATCH", path: "/api/admin/images", body: `{"default":"` + m.image + `"}`, passkey: true},
		{what: "build an image again", method: "POST", path: image + "/build", keeps: true},
		{what: "build Collie's again", method: "POST", path: "/api/sandbox/build", body: `{"refresh":true}`, keeps: true},
		{what: "delete an image", method: "DELETE", path: image, passkey: true},
		{what: "read the storage", method: "GET", path: "/api/admin/storage", keeps: true},
		{what: "scan it", method: "POST", path: "/api/admin/storage/scan", keeps: true},
		{what: "delete what is left over", method: "POST", path: "/api/admin/storage/leftovers/delete", body: string(confirm), passkey: true},
		{what: "read the metrics", method: "GET", path: "/api/metrics?range=now", keeps: true},
		{what: "look for a release", method: "POST", path: "/api/admin/update/check", keeps: true},
		{what: "update", method: "POST", path: "/api/admin/update/apply", body: `{"when":"now"}`},
		{what: "cancel an update", method: "POST", path: "/api/admin/update/cancel", keeps: true},
		{what: "update by itself", method: "PATCH", path: "/api/admin/update/settings", body: `{"auto":true}`, passkey: true},
	}
}

// What the server runs in, keeps and updates to is the admins' to see and to
// change. Everybody else hears nothing of it, whoever's it is.
func TestServerSettingsByRole(t *testing.T) {
	for i, c := range newMachine(t).changes() {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t)
			c := m.changes()[i]
			setVerifiedAt(t, m.testServer, time.Now())
			for _, who := range []string{"nobody", "bob", "carol", "dave", "erin"} {
				want := http.StatusForbidden
				switch who {
				case "nobody":
					want = http.StatusUnauthorized
				case "erin":
					want = http.StatusOK
				}
				before := m.stands()
				w := m.do(c.method, c.path, c.body, m.as[who])
				if w.Code != want || reauthAsked(w) {
					t.Errorf("%s: %d %s, not %d", who, w.Code, w.Body, want)
				}
				if changed := m.stands() != before; changed != (want == http.StatusOK && !c.keeps) {
					t.Errorf("%s: changed: %t\n%s\n%s", who, changed, before, m.stands())
				}
				if want == http.StatusOK {
					continue
				}
				for _, x := range []string{"hush", "bob", m.image, "0.7.88", "maxContainers"} {
					if strings.Contains(w.Body.String(), x) {
						t.Errorf("%s hears of %s: %s", who, x, w.Body)
					}
				}
			}
		})
	}
}

// Nor do the pages of those who aren't admins hear of it with the rest.
func TestServerSettingsTellNobody(t *testing.T) {
	m := newMachine(t)
	setVerifiedAt(t, m.testServer, time.Now())
	if w := m.do("PATCH", "/api/admin/settings", `{"containerMemory":"768m","maxContainers":73,"archiveDays":71}`, m.as["alice"]); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for who, admin := range map[string]bool{"alice": true, "bob": false, "dave": false} {
		body := m.do("GET", "/api/state", "", m.as[who]).Body.String()
		if !json.Valid([]byte(body)) || len(body) < 100 {
			t.Fatalf("%s: %s", who, body)
		}
		var st struct {
			Update *json.RawMessage `json:"update"`
			Ops    map[string]any   `json:"ops"`
		}
		_ = json.Unmarshal([]byte(body), &st)
		if (st.Update != nil) != admin || strings.Contains(body, "hush-notes") != admin {
			t.Errorf("%s hears of the newer release: %t", who, st.Update != nil)
		}
		if (st.Ops["alerts"] != nil) != admin {
			t.Errorf("%s hears: %v", who, st.Ops)
		}
		for _, x := range []string{":73", ":71", "hush-site", "RUN true"} {
			if strings.Contains(body, x) {
				t.Errorf("%s is told %s without asking", who, x)
			}
		}
	}
	// A member sees the metrics while they are everyone's, and nothing else.
	if w := m.do("PATCH", "/api/admin/settings", `{"metricsPublic":true}`, m.as["alice"]); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for path, want := range map[string]int{"/api/metrics?range=now": 200, "/api/admin/settings": 403, "/api/admin/containers": 403, "/api/admin/storage": 403} {
		if w := m.do("GET", path, "", m.as["bob"]); w.Code != want {
			t.Errorf("%s with the metrics for everyone: %d, not %d", path, w.Code, want)
		}
	}
	// (Who uses what, and where the disks are, stays the admins'.)
	if w := m.do("GET", "/api/metrics?range=now", "", m.as["bob"]); strings.Contains(w.Body.String(), `"disks"`) || strings.Contains(w.Body.String(), `"people":[`) || strings.Contains(w.Body.String(), m.data) {
		t.Errorf("a member's metrics: %s", w.Body)
	}
}

// What opens the server up, or deletes for good, takes a passkey check of the
// last 15 minutes, and changes nothing without; the rest takes none.
func TestServerSettingsPasskey(t *testing.T) {
	const quarter = 15 * time.Minute
	for i, c := range newMachine(t).changes() {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t)
			c := m.changes()[i]
			for _, x := range []struct {
				ago  time.Duration
				asks bool
			}{{24 * time.Hour, c.passkey}, {quarter + time.Second, c.passkey}, {quarter - time.Minute, false}} {
				if !c.passkey && x.ago != 24*time.Hour {
					continue // (it isn't asked for at all)
				}
				setVerifiedAt(t, m.testServer, time.Now().Add(-x.ago))
				before := m.stands()
				w := m.do(c.method, c.path, c.body, m.as["alice"])
				if reauthAsked(w) != x.asks || !x.asks && w.Code != http.StatusOK {
					t.Errorf("checked %s ago: %d %s", x.ago, w.Code, w.Body)
				}
				if changed := m.stands() != before; changed != (!x.asks && !c.keeps) {
					t.Errorf("checked %s ago: changed: %t\n%s\n%s", x.ago, changed, before, m.stands())
				}
			}
		})
	}
}

// A page that shows what was set a while ago changes nothing over what
// somebody else has set since: it gets what is set now.
func TestServerSettingsChangedMeanwhile(t *testing.T) {
	m := newMachine(t)
	setVerifiedAt(t, m.testServer, time.Now())
	alice, erin := m.as["alice"], m.as["erin"]
	image := "/api/admin/images/" + m.image
	for _, c := range []struct {
		what, method, path string
		// first is what the other admin does; stale and right what the page
		// sends, by what it shows; now is in the answer to the stale one.
		first, stale, right, now string
	}{
		{"a limit", "PATCH", "/api/admin/settings", `{"maxContainers":2}`, `{"maxContainers":5,"was":{"maxContainers":0}}`, `{"maxContainers":5,"was":{"maxContainers":2}}`, `"maxContainers":2`},
		{"one of the default limits", "PATCH", "/api/admin/settings", `{"containerMemory":"768m"}`, `{"containerMemory":"1g","containerPids":512,"was":{"containerMemory":"","containerPids":0}}`, `{"containerMemory":"1g","containerPids":512,"was":{"containerMemory":"768m","containerPids":0}}`, `"containerMemory":"768m"`},
		{"what is kept", "PATCH", "/api/admin/settings", `{"keepScheduleRuns":0}`, `{"keepScheduleRuns":5,"was":{"keepScheduleRuns":10}}`, `{"keepScheduleRuns":5,"was":{"keepScheduleRuns":0}}`, `"keepScheduleRuns":0`},
		{"who sees the metrics", "PATCH", "/api/admin/settings", `{"metricsPublic":true}`, `{"metricsPublic":false,"was":{"metricsPublic":false}}`, `{"metricsPublic":false,"was":{"metricsPublic":true}}`, `"metricsPublic":true`},
		{"an image's steps", "PUT", image, `{"name":"hush-image","containerfile":"RUN echo theirs"}`, `{"name":"hush-image","containerfile":"RUN echo mine","was":{"name":"hush-image","containerfile":"RUN true\n"}}`, `{"name":"hush-image","containerfile":"RUN echo mine","was":{"name":"hush-image","containerfile":"RUN echo theirs\n"}}`, `RUN echo theirs`},
		{"an image's name", "PUT", image, `{"name":"theirs","containerfile":"RUN echo mine"}`, `{"name":"hush-image","containerfile":"RUN echo mine too","was":{"name":"hush-image","containerfile":"RUN echo mine\n"}}`, `{"name":"theirs","containerfile":"RUN echo mine too","was":{"name":"theirs","containerfile":"RUN echo mine\n"}}`, `"name":"theirs"`},
		{"the default image", "PATCH", "/api/admin/images", `{"default":"` + m.image + `"}`, `{"default":"","was":""}`, `{"default":"","was":"` + m.image + `"}`, `"now":"` + m.image + `"`},
	} {
		if w := m.do(c.method, c.path, c.first, erin); w.Code != http.StatusOK {
			t.Fatalf("%s, elsewhere: %d %s", c.what, w.Code, w.Body)
		}
		before, told := m.stands(), len(m.entries(t, audit.Filter{}))
		w := m.do(c.method, c.path, c.stale, alice)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), c.now) {
			t.Errorf("%s, by a page of before: %d %s, not 409 with %s", c.what, w.Code, w.Body, c.now)
		}
		if m.stands() != before {
			t.Errorf("%s, by a page of before, is changed:\n%s\n%s", c.what, before, m.stands())
		}
		if n := len(m.entries(t, audit.Filter{})); n != told {
			t.Errorf("%s: the log has %d entries more for what wasn't done", c.what, n-told)
		}
		if w := m.do(c.method, c.path, c.right, alice); w.Code != http.StatusOK || m.stands() == before {
			t.Errorf("%s, by a page of now: %d %s", c.what, w.Code, w.Body)
		}
	}
	// Without what it was, as from a page or a script of before: as ever.
	if w := m.do("PATCH", "/api/admin/settings", `{"maxContainers":4}`, alice); w.Code != http.StatusOK || m.m.Store().Settings().MaxContainers != 4 {
		t.Errorf("without was: %d %s", w.Code, w.Body)
	}
	// What else is set doesn't stand in the way.
	if w := m.do("PATCH", "/api/admin/settings", `{"archiveDays":7,"was":{"archiveDays":0}}`, alice); w.Code != http.StatusOK || m.m.Store().Settings().ArchiveDays != 7 {
		t.Errorf("another setting: %d %s", w.Code, w.Body)
	}
}
