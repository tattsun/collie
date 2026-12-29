package app

import (
	"crypto/ed25519"
	"flag"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/sandbox"
	"github.com/tattsun/collie/internal/update"
	"github.com/tattsun/collie/web"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"testing/fstest"
)

func TestPreviewSetup(t *testing.T) {
	cases := []struct {
		name                              string
		addr, domain, public, pAddr, pURL string
		n                                 int
		noAuth                            bool
		want                              previewConf
	}{
		{name: "trying it out", addr: ":7878", want: previewConf{addr: ":7879", n: 4}},
		{name: "behind a proxy", addr: "127.0.0.1:7878", public: "https://collie.example.com", want: previewConf{addr: "127.0.0.1:7879", n: 4}},
		{name: "tailscale serve", addr: "127.0.0.1:7878", pURL: ":8443",
			want: previewConf{addr: "127.0.0.1:7879", n: 4, url: ":", public: []int{8443, 8444, 8445, 8446}}},
		{name: "tailscale funnel", addr: "127.0.0.1:7878", pURL: ":8443,10000",
			want: previewConf{addr: "127.0.0.1:7879", n: 2, url: ":", public: []int{8443, 10000}}},
		{name: "a range", addr: "127.0.0.1:7878", pURL: ":9000-9002",
			want: previewConf{addr: "127.0.0.1:7879", n: 3, url: ":", public: []int{9000, 9001, 9002}}},
		{name: "two ports", addr: ":7878", n: 2, want: previewConf{addr: ":7879", n: 2}},
		{name: "domain", addr: ":443", domain: "collie.example.com",
			want: previewConf{addr: ":8443", n: 4, url: "https://collie.example.com:8443"}},
		{name: "domain, names per container", addr: ":443", domain: "collie.example.com", pURL: "https://*.Preview.example.com/",
			want: previewConf{url: "https://*.preview.example.com", wild: ".preview.example.com"}},
		{name: "domain, names per container on a port", addr: ":443", domain: "collie.example.com", pURL: "https://*.preview.example.com:8443",
			want: previewConf{addr: ":8443", n: 1, url: "https://*.preview.example.com:8443"}},
		{name: "proxy, names per container", addr: "127.0.0.1:7878", public: "https://collie.example.com", pURL: "https://*.preview.example.com",
			want: previewConf{addr: "127.0.0.1:7879", n: 1, url: "https://*.preview.example.com"}},
		{name: "proxy, other ports of its name", addr: "127.0.0.1:7878", public: "https://collie.example.com", pURL: "https://collie.example.com:8443",
			want: previewConf{addr: "127.0.0.1:7879", n: 4, url: "https://collie.example.com:8443", public: []int{8443, 8444, 8445, 8446}}},
		{name: "off", addr: ":7878", pAddr: "off", want: previewConf{url: "off"}},
		{name: "dev", addr: "127.0.0.1:7878", noAuth: true, want: previewConf{addr: "127.0.0.1:7879", n: 4}},
	}
	for _, c := range cases {
		if c.n == 0 {
			c.n = 4
		}
		got, err := previewSetup(c.addr, c.domain, c.public, c.pAddr, c.pURL, c.n, c.noAuth)
		if err != nil || got.addr != c.want.addr || got.n != c.want.n || got.url != c.want.url || got.wild != c.want.wild || !slices.Equal(got.public, c.want.public) {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
	bad := []string{"preview.example.com", "ftp://x", "https://collie.example.com:8443/path", ":0", ":99999", ":8443-8440", ":a",
		"https://u@collie.example.com:8443",
		// Collie's own origin, or one other name for all previews (the
		// browser wouldn't send Collie's cookie to bind links to it).
		"https://collie.example.com", "https://collie.example.com:443", "https://preview.example.com:8443",
		"https://*.com", "https://a.*.example.com", "https://*x.example.com",
		// Names that include Collie's own, or its parent.
		"https://*.example.com", "https://*.collie.example.com"}
	for _, v := range bad {
		if _, err := previewSetup(":443", "collie.example.com", "", "", v, 4, false); err == nil {
			t.Errorf("--preview-url %q accepted", v)
		}
	}
	for _, n := range []int{0, -1, 17} {
		if _, err := previewSetup(":7878", "", "", "", "", n, false); err == nil {
			t.Errorf("--preview-ports %d accepted", n)
		}
	}
	if _, err := previewSetup(":7878", "", "", ":65534", "", 4, false); err == nil {
		t.Error("ports past 65535 accepted")
	}
	// Without sign-in, previews stay on this machine too.
	if _, err := previewSetup("127.0.0.1:7878", "", "", ":7879", "", 4, true); err == nil {
		t.Error("--no-auth with previews on every address")
	}
}

func TestByHost(t *testing.T) {
	hit := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(name)) })
	}
	h := byHost{suffix: ".preview.example.com", match: hit("preview"), other: hit("collie")}
	for host, want := range map[string]string{
		"collie.example.com": "collie", "c123.preview.example.com": "preview", "C123.Preview.Example.com:443": "preview",
		"preview.example.com": "collie", "evilpreview.example.com": "collie",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.String() != want {
			t.Errorf("%s: %s, want %s", host, w.Body.String(), want)
		}
	}
}

func TestAccessSetup(t *testing.T) {
	const aud = "4714c1358e65fe4b408ad6d432a5f878f08194bdb4752441fd56faefa9b2b6f2"
	if v, err := accessSetup("", "", "", false); v != nil || err != nil {
		t.Fatalf("off: %v %v", v, err)
	}
	v, err := accessSetup("myteam", aud+", "+aud[:10], "https://collie.example.com", false)
	if err != nil || v.Issuer() != "https://myteam.cloudflareaccess.com" || len(v.Audiences()) != 2 {
		t.Fatalf("on: %v %v", v, err)
	}
	for name, c := range map[string][4]string{
		"team only":         {"myteam", "", "https://collie.example.com"},
		"aud only":          {"", aud, "https://collie.example.com"},
		"no public URL":     {"myteam", aud, ""},
		"plain HTTP":        {"myteam", aud, "http://collie.example.com"},
		"no-auth":           {"myteam", aud, "https://collie.example.com", "no-auth"},
		"bad team":          {"http://myteam.cloudflareaccess.com", aud, "https://collie.example.com"},
		"empty AUD in list": {"myteam", " , ", "https://collie.example.com"},
	} {
		if _, err := accessSetup(c[0], c[1], c[2], c[3] == "no-auth"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDefaultMemory(t *testing.T) {
	const gib = int64(1) << 30
	for total, want := range map[int64]string{0: "4g", 2 * gib: "2048m", 4 * gib: "2048m", 8 * gib: "3072m", 9*gib + 300<<20: "3584m", 10 * gib: "4096m", 16 * gib: "6144m", 64 * gib: "6144m"} {
		if got := defaultMemory(total); got != want {
			t.Errorf("%d GiB: %s, want %s", total/gib, got, want)
		}
	}
}

// Which limits a project's containers get, in every combination of what
// is set: the project's own, else an admin's default (Settings →
// Containers and storage), else the --container-* flag, else its
// COLLIE_CONTAINER_* variable, else what suits the machine.
func TestContainerLimitsPrecedence(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // (nothing of the user's is read or written)
	const gib = int64(1) << 30
	type level struct{ own, admin, flag, env string }
	pick := func(l level, computed string) string {
		for _, v := range []string{l.own, l.admin, l.flag, l.env} {
			if v != "" {
				return v
			}
		}
		return computed
	}
	n := 0
	for mask := range 16 {
		on := func(bit int, v string) string {
			if mask&(1<<bit) != 0 {
				return v
			}
			return ""
		}
		mem := level{on(0, "1g"), on(1, "2g"), on(2, "3g"), on(3, "5g")}
		cpu := level{on(0, "1"), on(1, "2"), on(2, "3"), on(3, "5")}
		// Processes have no variable.
		pids := level{on(0, "100"), on(1, "200"), on(2, "300"), ""}

		flags := flag.NewFlagSet("collie", flag.ContinueOnError)
		env := map[string]string{"COLLIE_CONTAINER_MEMORY": mem.env, "COLLIE_CONTAINER_CPUS": cpu.env}
		m, c, p := containerFlags(flags, func(k string) string { return env[k] }, 16*gib, 8)
		var args []string
		if mem.flag != "" {
			args = append(args, "--container-memory", mem.flag)
		}
		if cpu.flag != "" {
			args = append(args, "--container-cpus", cpu.flag)
		}
		if pids.flag != "" {
			args = append(args, "--container-pids", pids.flag)
		}
		if err := flags.Parse(args); err != nil {
			t.Fatal(err)
		}
		sb := sandbox.New(sandbox.Config{Podman: "/nonexistent/podman", DataDir: t.TempDir(), Memory: *m, CPUs: *c, Pids: *p, Off: true})
		atoi := func(s string) int { v, _ := strconv.Atoi(s); return v }
		sb.SetDefaultLimits(func() sandbox.Limits {
			return sandbox.Limits{Memory: mem.admin, CPUs: cpu.admin, Pids: atoi(pids.admin)}
		})
		got := sb.Limits(model.Project{Memory: mem.own, CPUs: cpu.own, Pids: atoi(pids.own)})
		want := sandbox.Limits{Memory: pick(mem, "6144m"), CPUs: pick(cpu, "4"), Pids: atoi(pick(pids, "4096"))}
		if got != want {
			t.Errorf("memory %+v, CPUs %+v, processes %+v: %+v, want %+v", mem, cpu, pids, got, want)
		}
		n++
	}
	if n != 16 {
		t.Fatalf("%d combinations", n)
	}
}

func TestOptionsDefaults(t *testing.T) {
	var o Options
	if built := web.FS(); built == nil {
		if o.web() != nil {
			t.Error("the zero Options serve a web UI that isn't built")
		}
	} else {
		a, _ := fs.ReadFile(built, "index.html")
		b, err := fs.ReadFile(o.web(), "index.html")
		if err != nil || string(a) != string(b) {
			t.Errorf("the zero Options don't serve the built-in web UI: %v", err)
		}
	}
	if got := o.updateRepoDefault(); got != defaultUpdateRepo {
		t.Errorf("update repo %q", got)
	}
	src := o.updateSource("tattsun/collie")
	if src.Repo != "tattsun/collie" || len(src.Keys) != len(update.Keys()) || src.Asset != "" || src.API != "" || src.Client != nil {
		t.Errorf("zero Options' update source: %+v", src)
	}
	for _, off := range []string{"off", "none", ""} {
		if got := o.updateSource(off).Repo; got != "" {
			t.Errorf("--update-repo %q: repo %q, want update checks off", off, got)
		}
	}

	other := fstest.MapFS{"index.html": {Data: []byte("other")}}
	key, _, _ := ed25519.GenerateKey(nil)
	o = Options{Web: other, Update: update.Source{Repo: "someone/fork", Asset: "fork-linux", Keys: []ed25519.PublicKey{key}}}
	if b, _ := fs.ReadFile(o.web(), "index.html"); string(b) != "other" {
		t.Error("Options.Web is not served")
	}
	if got := o.updateRepoDefault(); got != "someone/fork" {
		t.Errorf("update repo %q", got)
	}
	if src := o.updateSource(o.updateRepoDefault()); src.Asset != "fork-linux" || len(src.Keys) != 1 || !src.Keys[0].Equal(key) {
		t.Errorf("update source %+v", src)
	}
}

// The desktop app's Collie is signed in to with the setup token, so only
// this machine may reach it.
func TestDesktopIsForThisMachine(t *testing.T) {
	for _, c := range []struct {
		addr, domain, cf string
		noAuth           bool
		ok               bool
	}{
		{addr: "127.0.0.1:7878", ok: true},
		{addr: "[::1]:7878", ok: true},
		{addr: "localhost:7878", ok: true},
		{addr: ":7878"},
		{addr: "0.0.0.0:7878"},
		{addr: "192.168.1.5:7878"},
		{addr: "127.0.0.1:7878", domain: "collie.example.com"},
		{addr: "127.0.0.1:7878", cf: "team.cloudflareaccess.com"},
		{addr: "127.0.0.1:7878", noAuth: true},
	} {
		if err := desktopCheck(c.addr, c.domain, c.cf, c.noAuth); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
