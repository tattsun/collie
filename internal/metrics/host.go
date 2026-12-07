package metrics

import (
	"bufio"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// What the machine tells of itself, read from /proc (Linux). Elsewhere the
// files aren't there and those measures stay unknown.

// cpuTimes are the CPU's time counters since boot (/proc/stat, in ticks):
// busy and in all.
type cpuTimes struct{ busy, total uint64 }

// readCPU reads the first line of /proc/stat ("cpu  user nice system idle
// iowait irq softirq steal guest guest_nice"). Waiting for I/O counts as
// idle; guest time is already in user and nice.
func readCPU(r io.Reader) (cpuTimes, bool) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var t cpuTimes
		for i, s := range f[1:] {
			if i >= 8 { // guest, guest_nice
				break
			}
			n, err := strconv.ParseUint(s, 10, 64)
			if err != nil {
				return cpuTimes{}, false
			}
			t.total += n
			if i != 3 && i != 4 { // idle, iowait
				t.busy += n
			}
		}
		return t, true
	}
	return cpuTimes{}, false
}

// cpuPct is the share of the time between two readings the CPUs were busy
// (0-100; NaN without two readings).
func cpuPct(prev, cur cpuTimes) float64 {
	if cur.total <= prev.total || cur.busy < prev.busy {
		return math.NaN()
	}
	return math.Min(100, float64(cur.busy-prev.busy)/float64(cur.total-prev.total)*100)
}

// readLoad reads the 1-minute load average (/proc/loadavg).
func readLoad(r io.Reader) float64 {
	b, err := io.ReadAll(io.LimitReader(r, 512))
	if err != nil {
		return math.NaN()
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// memInfo is what /proc/meminfo tells, in bytes.
type memInfo struct {
	total, avail, swapTotal, swapFree uint64
	ok                                bool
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
		case "SwapTotal":
			m.swapTotal = n
		case "SwapFree":
			m.swapFree = n
		}
	}
	m.ok = seen == 2 && m.total > 0
	return m
}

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

// procFile opens a file of /proc (a test's folder instead, when set).
func (s *Sampler) procFile(name string) (io.ReadCloser, error) {
	root := s.procRoot
	if root == "" {
		root = "/proc"
	}
	return os.Open(root + "/" + name)
}

func (s *Sampler) readProc(name string, fn func(io.Reader)) bool {
	f, err := s.procFile(name)
	if err != nil {
		return false
	}
	defer f.Close()
	fn(f)
	return true
}
