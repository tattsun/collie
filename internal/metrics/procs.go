package metrics

import (
	"bufio"
	"io"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The machine's processes, as top shows them: how much CPU, memory and
// GPU memory each uses. Every process is looked at, to count them and to
// find the busiest; only the busiest are told, with who runs them, their
// command line and the Podman container they run in.

// Proc is a process now.
type Proc struct {
	PID     int     `json:"pid"`
	User    string  `json:"user"` // the system user (or uid) it runs as
	Name    string  `json:"name"`
	Cmd     string  `json:"cmd,omitempty"` // its command line (cut short)
	State   string  `json:"state"`         // R running, S sleeping, D waiting for I/O, Z zombie…
	Threads int     `json:"threads"`
	CPU     Num     `json:"cpu"`              // % of one CPU, since the last look
	Mem     uint64  `json:"mem"`              // resident bytes
	GPUMem  uint64  `json:"gpuMem,omitempty"` // bytes
	Time    float64 `json:"time"`             // CPU seconds used in all
	Start   int64   `json:"start,omitempty"`  // unix ms
	// Container is the ID of the Podman container it runs in.
	Container string `json:"container,omitempty"`
}

// userHZ is how many ticks a second the kernel counts process times in
// (USER_HZ: 100 on Linux).
const userHZ = 100

// How many of the busiest processes are told: by CPU, by memory and by
// GPU memory (one process may be among several).
const (
	topByCPU = 40
	topByMem = 40
	topByGPU = 20
	cmdMax   = 600 // bytes of a command line
)

// procRaw is a process as /proc/<pid>/stat tells it.
type procRaw struct {
	pid     int
	name    string
	state   string
	threads int
	ticks   uint64 // CPU time used (utime + stime)
	start   uint64 // ticks after boot
	rss     uint64 // pages
}

// parseProcStat reads "pid (name) state ppid … utime stime … num_threads
// … starttime vsize rss …"; the name may hold spaces and parentheses.
func parseProcStat(s string) (procRaw, bool) {
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return procRaw{}, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(s[:open]))
	if err != nil {
		return procRaw{}, false
	}
	f := strings.Fields(s[end+1:])
	if len(f) < 22 {
		return procRaw{}, false
	}
	u, _ := strconv.ParseUint(f[11], 10, 64)
	st, _ := strconv.ParseUint(f[12], 10, 64)
	th, _ := strconv.Atoi(f[17])
	start, _ := strconv.ParseUint(f[19], 10, 64)
	rss, _ := strconv.ParseInt(f[21], 10, 64)
	return procRaw{pid: pid, name: s[open+1 : end], state: f[0], threads: th, ticks: u + st, start: start, rss: uint64(max(rss, 0))}, true
}

// listProcs reads every process's /proc/<pid>/stat.
func (s *Sampler) listProcs() []procRaw {
	d, err := os.Open(s.path("proc"))
	if err != nil {
		return nil
	}
	names, _ := d.Readdirnames(-1)
	d.Close()
	out := make([]procRaw, 0, len(names))
	for _, n := range names {
		if n == "" || n[0] < '0' || n[0] > '9' {
			continue
		}
		b, err := os.ReadFile(s.path("proc/" + n + "/stat"))
		if err != nil {
			continue // (gone)
		}
		if p, ok := parseProcStat(string(b)); ok {
			out = append(out, p)
		}
	}
	return out
}

// busiest are the indexes of the processes most worth telling: the top
// ones by CPU, by memory and by GPU memory.
func busiest(cpu []float64, procs []procRaw, gpu map[int]uint64) []int {
	pick := map[int]bool{}
	idx := make([]int, len(procs))
	for i := range idx {
		idx[i] = i
	}
	take := func(n int, key func(i int) float64) {
		slices.SortStableFunc(idx, func(a, b int) int {
			ka, kb := key(a), key(b)
			switch {
			case ka > kb:
				return -1
			case ka < kb:
				return 1
			}
			return procs[a].pid - procs[b].pid
		})
		for _, i := range idx[:min(n, len(idx))] {
			if key(i) > 0 {
				pick[i] = true
			}
		}
	}
	take(topByCPU, func(i int) float64 { return cpu[i] })
	take(topByMem, func(i int) float64 { return float64(procs[i].rss) })
	if len(gpu) > 0 {
		take(topByGPU, func(i int) float64 { return float64(gpu[procs[i].pid]) })
	}
	out := make([]int, 0, len(pick))
	for i := range pick {
		out = append(out, i)
	}
	return out
}

// libpod is how a process in a Podman container shows in its cgroup
// (…/libpod-<id>.scope/… with systemd, …/libpod-<id>/… without).
var libpod = regexp.MustCompile(`libpod-([0-9a-f]{64})`)

// details fills in who runs each process, its command line and its
// container.
func (s *Sampler) details(ps []Proc) {
	for i := range ps {
		p := &ps[i]
		dir := "proc/" + strconv.Itoa(p.PID) + "/"
		s.read(dir+"status", func(r io.Reader) {
			sc := bufio.NewScanner(r)
			for sc.Scan() {
				if v, ok := strings.CutPrefix(sc.Text(), "Uid:"); ok {
					if f := strings.Fields(v); len(f) > 0 {
						p.User = s.userName(f[0])
					}
					return
				}
			}
		})
		s.read(dir+"cmdline", func(r io.Reader) {
			b, _ := io.ReadAll(io.LimitReader(r, cmdMax+1))
			cut := len(b) > cmdMax
			if cut {
				b = b[:cmdMax]
				for len(b) > 0 && !utf8.Valid(b) {
					b = b[:len(b)-1]
				}
			}
			cmd := strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
			if cut {
				cmd += "…"
			}
			p.Cmd = strings.ToValidUTF8(cmd, "?")
		})
		s.read(dir+"cgroup", func(r io.Reader) {
			b, _ := io.ReadAll(io.LimitReader(r, 8<<10))
			if m := libpod.FindSubmatch(b); m != nil {
				p.Container = string(m[1])
			}
		})
	}
}

// usersFor is how long the names of system users are kept.
const usersFor = 10 * time.Minute

// userName is the name of the system user with the uid (the uid if it
// has none, as most of those in containers).
func (s *Sampler) userName(uid string) string {
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	if s.users == nil || time.Since(s.usersAt) > usersFor {
		s.users, s.usersAt = map[string]string{}, time.Now()
	}
	if n, ok := s.users[uid]; ok {
		return n
	}
	n := uid
	if u, err := user.LookupId(uid); err == nil && u.Username != "" {
		n = u.Username
	}
	s.users[uid] = n
	return n
}
