// Package mountguard keeps what Collie gives the agent out of the
// containers that Podman runs inside a project's container (Allow
// containers inside): the agent's home with its accounts and history,
// Collie's tool socket, the shared profile, and /proc (other processes'
// environments). A compose file, or a third-party image's instructions,
// can't bind them into a container then.
//
// It runs as a Podman precreate hook: Podman passes the container's OCI
// configuration on stdin, and creates the container only if the hook
// succeeds and writes the configuration back.
//
// It guards against what containers are given, not against the agent:
// the agent has these files and could pass them on itself.
package mountguard

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Run checks the OCI configuration on in, writes it back to out if no
// mount reaches a denied path (or one of their parent folders) and
// returns the exit status for the hook. allow are exceptions within the
// denied paths (Podman's own storage in the home).
func Run(in io.Reader, out, errw io.Writer, deny, allow []string) int {
	b, err := io.ReadAll(in)
	if err != nil {
		fmt.Fprintln(errw, "collie mount-guard:", err)
		return 1
	}
	var spec struct {
		Root *struct {
			Path string `json:"path"`
		} `json:"root"`
		Mounts []struct {
			Type    string   `json:"type"`
			Source  string   `json:"source"`
			Options []string `json:"options"`
		} `json:"mounts"`
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		fmt.Fprintln(errw, "collie mount-guard: reading the container's configuration:", err)
		return 1
	}
	var paths []string
	if spec.Root != nil && spec.Root.Path != "" {
		paths = append(paths, spec.Root.Path)
	}
	for _, m := range spec.Mounts {
		switch {
		case m.Type == "bind" || hasOpt(m.Options, "bind") || hasOpt(m.Options, "rbind"):
			paths = append(paths, m.Source)
		case m.Type == "overlay":
			// Overlay volumes (-v src:dst:O) name their folders in options.
			for _, o := range m.Options {
				k, v, _ := strings.Cut(o, "=")
				if k == "lowerdir" || k == "upperdir" || k == "workdir" {
					paths = append(paths, strings.Split(v, ":")...)
				}
			}
		}
	}
	g := newGuard(deny, allow, readMountinfo("/proc/self/mountinfo"))
	for _, p := range paths {
		if why := g.refuse(p); why != "" {
			fmt.Fprintln(errw, "collie mount-guard:", why)
			return 1
		}
	}
	if _, err := out.Write(b); err != nil {
		return 1
	}
	return 0
}

func hasOpt(opts []string, o string) bool {
	for _, x := range opts {
		if x == o {
			return true
		}
	}
	return false
}

// mount is a line of /proc/self/mountinfo: which folder (root) of which
// filesystem (dev, of type fs) shows at point.
type mount struct {
	dev, root, point, fs string
}

// kernelFS are filesystems with nothing of the agent's in them as files
// (/proc is denied by its path). Device nodes bound in (/dev/null) are
// on devtmpfs.
var kernelFS = map[string]bool{"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true, "mqueue": true, "cgroup": true, "cgroup2": true}

type guard struct {
	deny, allow []string
	mounts      []mount
	// denied are the filesystem folders behind the denied paths, to catch
	// another way to the same files (a volume bound to one of them).
	denied []mount
}

func newGuard(deny, allow []string, mounts []mount) *guard {
	g := &guard{deny: clean(deny), allow: clean(allow), mounts: mounts}
	for _, m := range mounts {
		if g.inDenied(m.point) && !kernelFS[m.fs] {
			g.denied = append(g.denied, m)
		}
	}
	return g
}

func clean(ps []string) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = filepath.Clean(p)
	}
	return out
}

func (g *guard) inDenied(p string) bool {
	for _, a := range g.allow {
		if within(p, a) {
			return false
		}
	}
	for _, d := range g.deny {
		if within(p, d) {
			return true
		}
	}
	return false
}

// refuse says why the container may not have p ("" if it may).
func (g *guard) refuse(p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	p = filepath.Clean(p)
	if g.inDenied(p) {
		return fmt.Sprintf("containers here may not mount %s", p)
	}
	for _, d := range g.deny {
		if within(d, p) {
			return fmt.Sprintf("containers here may not mount %s, which holds %s", p, d)
		}
	}
	if b, ok := g.backing(p); ok {
		for _, d := range g.denied {
			if b.dev == d.dev && (within(b.root, d.root) || within(d.root, b.root)) {
				return fmt.Sprintf("containers here may not mount %s, which is %s", p, d.point)
			}
		}
	}
	return ""
}

// backing is the filesystem folder that shows at p: the mount with the
// longest mount point holding p, and p's place in it.
func (g *guard) backing(p string) (mount, bool) {
	best := -1
	for i, m := range g.mounts {
		if within(p, m.point) && (best < 0 || len(m.point) >= len(g.mounts[best].point)) {
			best = i
		}
	}
	if best < 0 {
		return mount{}, false
	}
	m := g.mounts[best]
	rel, _ := filepath.Rel(m.point, p)
	return mount{dev: m.dev, root: filepath.Join(m.root, rel), point: p}, true
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

func readMountinfo(path string) []mount {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	return parseMountinfo(f)
}

func parseMountinfo(r io.Reader) []mount {
	var out []mount
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 {
			continue
		}
		m := mount{dev: f[2], root: unescape(f[3]), point: unescape(f[4])}
		for i := 5; i+1 < len(f); i++ {
			if f[i] == "-" {
				m.fs = f[i+1]
				break
			}
		}
		out = append(out, m)
	}
	return out
}

// unescape undoes mountinfo's octal escapes (\040 for a space).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
