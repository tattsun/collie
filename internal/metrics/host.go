package metrics

import (
	"bufio"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// What the machine tells of itself, read from /proc and /sys (Linux).
// Elsewhere the files aren't there and those measures stay unknown.

// cpuFields are the counters of one line of /proc/stat, in ticks: user,
// nice, system, idle, iowait, irq, softirq, steal. (Guest time is already
// in user and nice.)
type cpuFields [8]uint64

const (
	fUser = iota
	fNice
	fSystem
	fIdle
	fIOWait
	fIRQ
	fSoftIRQ
	fSteal
)

// cpuTimes are the CPU's time counters since boot: busy and in all.
type cpuTimes struct{ busy, total uint64 }

// times: waiting for I/O counts as idle.
func (f cpuFields) times() cpuTimes {
	var t cpuTimes
	for i, n := range f {
		t.total += n
		if i != fIdle && i != fIOWait {
			t.busy += n
		}
	}
	return t
}

// procStat is what /proc/stat tells.
type procStat struct {
	all   cpuFields
	cores []cpuFields // cpu0, cpu1… (those online)
	boot  int64       // unix seconds
	ok    bool
}

func parseCPU(f []string) (cpuFields, bool) {
	var c cpuFields
	if len(f) < 4 {
		return c, false
	}
	for i := 0; i < len(f) && i < len(c); i++ {
		n, err := strconv.ParseUint(f[i], 10, 64)
		if err != nil {
			return cpuFields{}, false
		}
		c[i] = n
	}
	return c, true
}

// readStat reads /proc/stat: "cpu  user nice system idle iowait irq
// softirq steal guest guest_nice", a line like it for each CPU, and
// "btime" (when the machine booted).
func readStat(r io.Reader) procStat {
	var s procStat
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20) // (the intr line is long)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		switch {
		case len(f) == 0:
		case f[0] == "cpu":
			s.all, s.ok = parseCPU(f[1:])
		case strings.HasPrefix(f[0], "cpu"):
			if c, ok := parseCPU(f[1:]); ok {
				s.cores = append(s.cores, c)
			}
		case f[0] == "btime" && len(f) > 1:
			s.boot, _ = strconv.ParseInt(f[1], 10, 64)
		}
	}
	return s
}

// cpuPct is the share of the time between two readings the CPUs were busy
// (0-100; NaN without two readings).
func cpuPct(prev, cur cpuTimes) float64 {
	if cur.total <= prev.total || cur.busy < prev.busy {
		return math.NaN()
	}
	return math.Min(100, float64(cur.busy-prev.busy)/float64(cur.total-prev.total)*100)
}

// cpuSplit is where the CPUs' time between two readings went, in %.
type cpuSplit struct{ user, system, iowait, steal float64 }

func splitPct(prev, cur cpuFields) cpuSplit {
	var d cpuFields
	var total uint64
	for i := range cur {
		if cur[i] < prev[i] {
			return cpuSplit{math.NaN(), math.NaN(), math.NaN(), math.NaN()}
		}
		d[i] = cur[i] - prev[i]
		total += d[i]
	}
	if total == 0 {
		return cpuSplit{math.NaN(), math.NaN(), math.NaN(), math.NaN()}
	}
	p := func(n uint64) float64 { return float64(n) / float64(total) * 100 }
	return cpuSplit{p(d[fUser] + d[fNice]), p(d[fSystem] + d[fIRQ] + d[fSoftIRQ]), p(d[fIOWait]), p(d[fSteal])}
}

// loadAvg is /proc/loadavg: "1.25 0.50 0.10 2/300 4000", the load over 1, 5
// and 15 minutes, then the threads running and in all.
type loadAvg struct {
	load             [3]float64
	running, threads int
	ok               bool
}

func readLoadAvg(r io.Reader) loadAvg {
	l := loadAvg{load: [3]float64{math.NaN(), math.NaN(), math.NaN()}}
	b, err := io.ReadAll(io.LimitReader(r, 512))
	if err != nil {
		return l
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return l
	}
	for i := range 3 {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return loadAvg{load: [3]float64{math.NaN(), math.NaN(), math.NaN()}}
		}
		l.load[i] = v
	}
	l.ok = true
	if len(f) > 3 {
		if a, b, found := strings.Cut(f[3], "/"); found {
			l.running, _ = strconv.Atoi(a)
			l.threads, _ = strconv.Atoi(b)
		}
	}
	return l
}

// memInfo is what /proc/meminfo tells, in bytes.
type memInfo struct {
	total, avail, free, swapTotal, swapFree uint64
	ok                                      bool
}

func readMem(r io.Reader) memInfo {
	var m memInfo
	seen := 0
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, found := strings.Cut(sc.Text(), ":")
		if !found {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		n *= 1024 // kB
		switch k {
		case "MemTotal":
			m.total = n
			seen++
		case "MemAvailable":
			m.avail = n
			seen++
		case "MemFree":
			m.free = n
		case "SwapTotal":
			m.swapTotal = n
		case "SwapFree":
			m.swapFree = n
		}
	}
	m.ok = seen == 2 && m.total > 0
	return m
}

// used is the memory in use: all but what is available.
func (m memInfo) used() uint64 { return m.total - min(m.avail, m.total) }

// netBytes are the bytes received and sent since boot on the machine's
// own network interfaces.
type netBytes struct{ in, out uint64 }

// virtualIface tells the interfaces that only carry traffic the machine's
// own interfaces carry too (to and from containers), and the loopback.
func virtualIface(name string) bool {
	if name == "lo" {
		return true
	}
	for _, p := range []string{"veth", "podman", "cni", "docker", "br-", "virbr", "vnet"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// readNet adds up /proc/net/dev: after two header lines, "name: rx_bytes
// rx_packets … (8 receive columns) tx_bytes …".
func readNet(r io.Reader) (netBytes, bool) {
	var n netBytes
	found := false
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if len(f) < 9 || virtualIface(name) {
			continue
		}
		in, err1 := strconv.ParseUint(f[0], 10, 64)
		out, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		n.in += in
		n.out += out
		found = true
	}
	return n, found
}

// diskBytes are the bytes read from and written to the machine's disks
// since boot.
type diskBytes struct{ read, written uint64 }

// readDiskStats adds up /proc/diskstats ("major minor name reads merged
// sectors_read ms writes merged sectors_written …", in 512-byte sectors)
// over the disks physical tells (not partitions, loop devices or device
// mapper volumes, whose I/O is the disks' too).
func readDiskStats(r io.Reader, physical func(name string) bool) (diskBytes, bool) {
	var d diskBytes
	found := false
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 || !physical(f[2]) {
			continue
		}
		rd, err1 := strconv.ParseUint(f[5], 10, 64)
		wr, err2 := strconv.ParseUint(f[9], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		d.read += rd * 512
		d.written += wr * 512
		found = true
	}
	return d, found
}

// cpuInfo reads the CPU's model and how many physical cores it has from
// /proc/cpuinfo (0: it doesn't say, as on many ARM machines).
func cpuInfo(r io.Reader) (model string, cores int) {
	seen := map[string]bool{}
	var phys string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, found := strings.Cut(sc.Text(), ":")
		if !found {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "model name", "Hardware", "cpu model", "uarch":
			if model == "" {
				model = v
			}
		case "physical id":
			phys = v
		case "core id":
			seen[phys+"/"+v] = true
		}
	}
	return model, len(seen)
}

// osName is PRETTY_NAME in /etc/os-release.
func osName(r io.Reader) string {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			if u, err := strconv.Unquote(v); err == nil {
				return u
			}
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

// file opens a file of the machine's (under a test's folder instead,
// when set): name is relative to /, as "proc/stat".
func (s *Sampler) file(name string) (io.ReadCloser, error) {
	return os.Open(s.path(name))
}

func (s *Sampler) path(name string) string {
	root := s.root
	if root == "" {
		root = "/"
	}
	return strings.TrimSuffix(root, "/") + "/" + name
}

func (s *Sampler) read(name string, fn func(io.Reader)) bool {
	f, err := s.file(name)
	if err != nil {
		return false
	}
	defer f.Close()
	fn(f)
	return true
}

// physicalDisk: a disk of the machine's own (/sys/block/<name>/device).
func (s *Sampler) physicalDisk(name string) bool {
	if strings.ContainsAny(name, "/.") {
		return false
	}
	_, err := os.Stat(s.path("sys/block/" + name + "/device"))
	return err == nil
}
