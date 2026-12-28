package mountcheck

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary is also the command.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Command {
		os.Exit(Main(os.Args[2:], os.Stderr))
	}
	os.Exit(m.Run())
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

func TestOpen(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	write(t, filepath.Join(data, "homes", "p", "file"), "x")
	write(t, filepath.Join(root, "disk", "p", "file"), "x")
	link(t, filepath.Join(root, "disk"), filepath.Join(data, "moved"))
	link(t, filepath.Join(root, "disk", "p"), filepath.Join(data, "homes", "linked"))
	sock := filepath.Join(root, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	homes, moved := filepath.Join(data, "homes"), filepath.Join(data, "moved")
	for _, c := range []struct {
		src, under string
		link       bool
	}{
		{filepath.Join(homes, "p"), "", false},
		{filepath.Join(homes, "p"), homes, false},
		{filepath.Join(homes, "p", "file"), homes, false},
		{sock, "", false},
		{"/", "", false},
		{filepath.Join(homes, "linked"), "", true},
		{filepath.Join(homes, "linked") + "/", "", true},
		{filepath.Join(homes, "linked"), homes, true},
		{moved, moved, true},
		// On the way there: not below under, but above it, or elsewhere.
		{filepath.Join(homes, "linked", "file"), homes, true},
		{filepath.Join(moved, "p"), moved, false},
		{filepath.Join(moved, "p"), homes, false},
	} {
		f, id, err := Open(c.src, c.under)
		if c.link {
			if !errors.Is(err, ErrLink) {
				t.Errorf("Open(%s, %s): %v, want ErrLink", c.src, c.under, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("Open(%s, %s): %v", c.src, c.under, err)
			continue
		}
		defer f.Close()
		g, again, err := Open(c.src, "")
		if err != nil || again != id || id.Ino == 0 || id.Type == 0 {
			t.Errorf("Open(%s) again: %+v %v, was %+v", c.src, again, err, id)
			continue
		}
		g.Close()
	}
	for _, src := range []string{"", "data", filepath.Join(root, "nothing")} {
		if _, _, err := Open(src, ""); err == nil {
			t.Errorf("opened %q", src)
		}
	}
}

// With real bind mounts, in a mount namespace of the test's own.
func TestCommandRunsWithWhatWasChecked(t *testing.T) {
	if err := exec.Command("unshare", "-Urm", "true").Run(); err != nil {
		t.Skipf("no unprivileged user namespaces here: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	a, b, at := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "at")
	write(t, filepath.Join(a, "text"), "a's")
	write(t, filepath.Join(b, "text"), "b's")
	write(t, filepath.Join(at, "text"), "the image's")
	file := filepath.Join(root, "file")
	write(t, file, "")
	id := func(p string) ID {
		t.Helper()
		f, id, err := Open(p, "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return id
	}
	run := func(mount string, mounts []Mount, cmd ...string) (string, string, int) {
		t.Helper()
		args, err := Args(mounts, cmd)
		if err != nil {
			t.Fatal(err)
		}
		c := exec.Command("unshare", append([]string{"-Urm", "sh", "-c", mount + ` && exec "$@"`, "sh", exe}, args...)...)
		c.Env = append(os.Environ(), "A="+a, "B="+b, "AT="+at, "FILE="+file, "KEPT=yes")
		c.Dir, c.Stdin = b, strings.NewReader("input")
		var out, errb bytes.Buffer
		c.Stdout, c.Stderr = &out, &errb
		if err := c.Run(); c.ProcessState == nil {
			t.Fatal(err)
		}
		return out.String(), errb.String(), c.ProcessState.ExitCode()
	}

	both := []Mount{{Dst: at, ID: id(a)}, {Dst: file, ID: id(filepath.Join(b, "text"))}}
	out, errOut, code := run(`mount --bind "$A" "$AT" && mount --bind "$B/text" "$FILE"`, both,
		"sh", "-c", `cat "$AT/text" "$FILE" - ; echo " $KEPT $(cat text) $1"; exit 7`, "sh", "an arg")
	if out != "a'sb'sinput yes b's an arg\n" || errOut != "" || code != 7 {
		t.Errorf("the command: %q %q, exit %d", out, errOut, code)
	}

	for _, c := range []struct {
		name, mount string
		want        []Mount
	}{
		{"another folder", `mount --bind "$B" "$AT" && mount --bind "$B/text" "$FILE"`, both},
		{"one of them missing", `mount --bind "$A" "$AT"`, both},
		{"nothing mounted", `true`, both},
		{"the folder, but no mount", `true`, []Mount{{Dst: a, ID: id(a)}}},
		{"nothing there", `true`, []Mount{{Dst: filepath.Join(root, "none"), ID: id(a)}}},
	} {
		out, errOut, code := run(c.mount, c.want, "echo", "ran")
		if out != "" || !strings.HasPrefix(errOut, Failed) || code != ExitFailed {
			t.Errorf("%s: %q %q, exit %d", c.name, out, errOut, code)
		}
	}

	if out, errOut, code := run("true", nil, "no-such-command"); out != "" || !strings.HasPrefix(errOut, Failed) || code != ExitFailed {
		t.Errorf("a command the image doesn't have: %q %q, exit %d", out, errOut, code)
	}
}
