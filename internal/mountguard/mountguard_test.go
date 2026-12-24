//go:build linux

// The hook runs in the Linux containers of isolated projects only.

package mountguard

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A container's mounts as the hook sees them (the outer container's).
const mountinfo = `1 0 0:50 / / rw - overlay overlay rw
2 1 0:5 / /proc rw - proc proc rw
3 1 8:1 /srv/collie/homes/p1/u1 /home/agent rw - ext4 /dev/sda1 rw
4 3 8:1 /srv/collie/users/u1/codex-auth /home/agent/.codex-auth rw - ext4 /dev/sda1 rw
5 3 8:1 /srv/collie/nested/p1/u1 /home/agent/.local/share/containers rw - ext4 /dev/sda1 rw
6 1 8:1 /srv/projects/users/u/p1 /srv/projects/users/u/p1 rw - ext4 /dev/sda1 rw
7 1 0:30 /collie/p1 /run/collie ro - tmpfs tmpfs rw
8 1 8:1 /srv/collie/users/u1/effective /opt/collie/profile ro - ext4 /dev/sda1 rw
13 1 8:1 /srv/collie/users/u1/github/p1 /opt/collie/github ro - ext4 /dev/sda1 rw
9 2 0:6 /null /proc/kcore rw - devtmpfs udev rw
10 5 8:1 /srv/collie/homes/p1/u1/.claude /home/agent/.local/share/containers/storage/volumes/creds/_data rw - ext4 /dev/sda1 rw
11 5 8:1 /srv/projects/users/u/p1/data /home/agent/.local/share/containers/storage/volumes/data/_data rw - ext4 /dev/sda1 rw
12 1 8:1 /srv/my\040dir /srv/my\040dir rw - ext4 /dev/sda1 rw
`

var (
	deny  = []string{"/home/agent", "/run/collie", "/run/collie-net", "/opt/collie/profile", "/opt/collie/github", "/proc"}
	allow = []string{"/home/agent/.local/share/containers"}
)

func TestRefuse(t *testing.T) {
	g := newGuard(deny, allow, parseMountinfo(strings.NewReader(mountinfo)))
	for _, c := range []struct {
		path string
		ok   bool
	}{
		// the project, the inner storage, system files and devices
		{"/srv/projects/users/u/p1", true},
		{"/srv/projects/users/u/p1/db/init.sql", true},
		{"/home/agent/.local/share/containers/storage/overlay/abc/merged", true},
		{"/home/agent/.local/share/containers/storage/volumes/mysql/_data", true},
		{"/home/agent/.local/share/containers/storage/volumes/data/_data", true}, // a volume bound to the project
		{"/tmp/storage-run-1000/containers/overlay-containers/x/userdata/hosts", true},
		{"/etc/localtime", true},
		{"/dev/fuse", true},
		{"/dev/null", true},
		{"/srv/my dir", true},
		// what the agent has, and anything holding it
		{"/home/agent", false},
		{"/home/agent/.claude", false},
		{"/home/agent/.codex-auth/auth.json", false},
		{"/home/agent/.local", false},
		{"/home/agent/.local/share/containers/../../../.claude", false},
		{"/run/collie/tools.sock", false},
		{"/run/collie-net", false},
		{"/opt/collie/profile", false},
		{"/opt/collie/github", false},
		{"/opt/collie/github/token", false}, // the project's GitHub connection
		{"/opt/collie/github/hosts.yml", false},
		{"/proc", false},
		{"/proc/1/environ", false},
		{"/", false},
		{"/home", false},
		{"/run", false},
		{"/opt", false},
		// a volume bound to the agent's files
		{"/home/agent/.local/share/containers/storage/volumes/creds/_data", false},
	} {
		why := g.refuse(c.path)
		if (why == "") != c.ok {
			t.Errorf("%s: ok %v, want %v (%s)", c.path, why == "", c.ok, why)
		}
	}
}

func TestSymlinks(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "home", ".claude")
	if err := os.MkdirAll(secret, 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "project")
	_ = os.MkdirAll(proj, 0o755)
	link := filepath.Join(proj, "creds")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	g := newGuard([]string{filepath.Join(dir, "home")}, nil, nil)
	if g.refuse(link) == "" {
		t.Error("a link in the project to the home was let through")
	}
	if why := g.refuse(proj); why != "" {
		t.Errorf("the project itself: %s", why)
	}
}

func TestRun(t *testing.T) {
	spec := func(mounts ...map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{
			"ociVersion": "1.0.2",
			"root":       map[string]any{"path": "/home/agent/.local/share/containers/storage/overlay/x/merged"},
			"mounts":     mounts,
		})
		return b
	}
	bind := func(src string) map[string]any {
		return map[string]any{"destination": "/x", "type": "bind", "source": src, "options": []string{"rbind", "rprivate"}}
	}
	run := func(b []byte) (int, string, string) {
		var out, errw bytes.Buffer
		code := Run(bytes.NewReader(b), &out, &errw, deny, allow)
		return code, out.String(), errw.String()
	}

	ok := spec(bind("/tmp"), map[string]any{"destination": "/proc", "type": "proc", "source": "proc"})
	if code, out, errs := run(ok); code != 0 || out != string(ok) {
		t.Fatalf("allowed: %d %q %s", code, out, errs)
	}
	for name, b := range map[string][]byte{
		"bind":    spec(bind("/home/agent/.claude")),
		"volume":  spec(map[string]any{"destination": "/x", "type": "volume", "source": "/run/collie", "options": []string{"bind"}}),
		"overlay": spec(map[string]any{"destination": "/x", "type": "overlay", "source": "overlay", "options": []string{"lowerdir=/tmp:/home/agent/.codex-auth", "upperdir=/tmp/u", "workdir=/tmp/w"}}),
		"rootfs":  []byte(`{"root":{"path":"/home/agent"},"mounts":[]}`),
	} {
		code, out, errs := run(b)
		if code == 0 || out != "" || !strings.Contains(errs, "may not mount") {
			t.Errorf("%s: %d %q %s", name, code, out, errs)
		}
	}
	if code, _, _ := run([]byte("not json")); code == 0 {
		t.Error("garbage let through")
	}
}
