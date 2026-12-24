package metrics

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/ops"
)

func TestReadStat(t *testing.T) {
	sa := readStat(strings.NewReader("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 60 0 20 400 20 0 0 0 0 0\ncpu1 40 0 30 400 30 0 0 0 0 0\nintr 1 2 3\nbtime 1700000000\n"))
	a := sa.all.times()
	if !sa.ok || a.busy != 150 || a.total != 1000 || len(sa.cores) != 2 || sa.boot != 1700000000 {
		t.Fatalf("got %+v", sa)
	}
	sb := readStat(strings.NewReader("cpu  200 0 100 1050 100 0 0 50 0 0\n"))
	b := sb.all.times()
	if got := cpuPct(a, b); got != 40 { // 200 busy of 500 (steal is busy)
		t.Fatalf("cpu %v, want 40", got)
	}
	if got := cpuPct(b, a); !math.IsNaN(got) {
		t.Fatalf("backwards: %v, want NaN", got)
	}
	if sp := splitPct(sa.all, sb.all); sp.user != 20 || sp.system != 10 || sp.iowait != 10 || sp.steal != 10 {
		t.Fatalf("split %+v", sp)
	}
	if readStat(strings.NewReader("intr 1 2 3\n")).ok {
		t.Fatal("no cpu line read as one")
	}
	// The intr line can be very long.
	long := "cpu  1 2 3 4 5 6 7 8 0 0\nintr" + strings.Repeat(" 0", 100000) + "\nbtime 5\n"
	if x := readStat(strings.NewReader(long)); !x.ok || x.boot != 5 {
		t.Fatalf("after a long intr line: %+v", x)
	}
}

func TestReadMemLoadNet(t *testing.T) {
	m := readMem(strings.NewReader("MemTotal:       16000 kB\nMemFree:  1000 kB\nMemAvailable:    4000 kB\nSwapTotal: 2000 kB\nSwapFree: 1500 kB\n"))
	if !m.ok || m.total != 16000*1024 || m.avail != 4000*1024 || m.swapTotal != 2000*1024 || m.swapFree != 1500*1024 {
		t.Fatalf("mem %+v", m)
	}
	if readMem(strings.NewReader("MemTotal: 1 kB\n")).ok {
		t.Fatal("meminfo without MemAvailable read as complete")
	}
	if l := readLoadAvg(strings.NewReader("1.25 0.50 0.10 2/300 4000\n")); !l.ok || l.load != [3]float64{1.25, 0.5, 0.1} || l.running != 2 || l.threads != 300 {
		t.Fatalf("load %+v", l)
	}
	dev := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0
  eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0
  wlan0: 30 1 0 0 0 0 0 0 40 1 0 0 0 0 0 0
vethab12: 5000 1 0 0 0 0 0 0 5000 1 0 0 0 0 0 0
podman0: 5000 1 0 0 0 0 0 0 5000 1 0 0 0 0 0 0
`
	n, ok := readNet(strings.NewReader(dev))
	if !ok || n.in != 1030 || n.out != 2040 {
		t.Fatalf("net %+v %v", n, ok)
	}
}

// fakeProc writes /proc files for a sampler to read (dir is its root).
func fakeProc(t *testing.T, dir string, cpu string, inBytes, outBytes int) {
	t.Helper()
	writeFiles(t, dir, map[string]string{
		"proc/stat":                   "cpu  " + cpu + "\n",
		"proc/loadavg":                "0.50 0.40 0.30 1/100 1\n",
		"proc/meminfo":                "MemTotal: 8000 kB\nMemAvailable: 6000 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n",
		"proc/net/dev":                "h\nh\n eth0: " + itoa(inBytes) + " 0 0 0 0 0 0 0 " + itoa(outBytes) + " 0 0 0 0 0 0 0\n",
		"proc/diskstats":              "   8       0 sda 10 0 " + itoa(inBytes/512) + " 0 5 0 " + itoa(outBytes/512) + " 0 0 0 0\n   8       1 sda1 10 0 999999 0 5 0 999999 0 0 0 0\n",
		"sys/block/sda/device/vendor": "x",
	})
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func newTest(t *testing.T, cfg Config) (*Sampler, *fakeClock, string) {
	t.Helper()
	proc := t.TempDir()
	clk := &fakeClock{t: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)}
	s := New(cfg)
	s.root, s.clock = proc, clk.now
	return s, clk, proc
}

func TestSample(t *testing.T) {
	disk := &ops.DiskWatch{}
	s, clk, proc := newTest(t, Config{
		Disk:  disk,
		Usage: func() Usage { return Usage{People: 2, Working: 3, Waiting: 1} },
		Containers: func() (int, bool) {
			return 4, true
		},
	})
	fakeProc(t, proc, "100 0 0 900 0 0 0 0 0 0", 1000, 500)
	x := s.Sample()
	if !math.IsNaN(x[CPU]) || !math.IsNaN(x[NetIn]) {
		t.Fatalf("first sample has rates: cpu %v net %v", x[CPU], x[NetIn])
	}
	if x[Mem] != 2000*1024 || x[Load] != 0.5 || x[People] != 2 || x[Working] != 3 || x[Waiting] != 1 {
		t.Fatalf("sample %v", x)
	}
	if !math.IsNaN(x[Containers]) || !math.IsNaN(x[Disk]) {
		t.Fatalf("containers %v disk %v before they were counted", x[Containers], x[Disk])
	}
	s.countContainers()
	clk.t = clk.t.Add(10 * time.Second)
	fakeProc(t, proc, "300 0 0 1700 0 0 0 0 0 0", 11000, 2500)
	x = s.Sample()
	if x[CPU] != 20 || x[NetIn] != 1000 || x[NetOut] != 200 || x[Containers] != 4 || x[IOWait] != 0 {
		t.Fatalf("second sample %v", x)
	}
	// (whole disks only: 10000 bytes read in 10 s, counted in sectors)
	if x[DiskRead] != float64((11000/512-1000/512)*512)/10 || x[DiskWrite] != float64((2500/512-500/512)*512)/10 {
		t.Fatalf("disk read %v written %v", x[DiskRead], x[DiskWrite])
	}
	clk.t = clk.t.Add(containersStale)
	if x = s.Sample(); !math.IsNaN(x[Containers]) {
		t.Fatalf("stale container count %v kept", x[Containers])
	}
	v, ok := s.View(Now)
	if !ok || v.Series != nil || v.Host.Mem != 8000*1024 || v.Host.CPUs < 1 || v.At != clk.t.UnixMilli() {
		t.Fatalf("now view %+v", v)
	}
	if _, ok := s.View("1y"); ok {
		t.Fatal("an unknown range was served")
	}
}

func TestTiers(t *testing.T) {
	s, clk, _ := newTest(t, Config{})
	start := clk.t
	// 30 minutes of samples, every 10 s: CPU is the minute of the hour.
	for i := range 180 {
		clk.t = start.Add(time.Duration(i) * Every)
		x := unknown()
		x[CPU] = float64(clk.t.Minute())
		s.mu.Lock()
		s.add(clk.t, x)
		s.mu.Unlock()
	}
	v, _ := s.View("1h")
	if got := len(v.Series.T); got != 180 {
		t.Fatalf("1h has %d steps, want 180", got)
	}
	v, _ = s.View("24h")
	c := v.Series
	if c.Step != (5*time.Minute).Milliseconds() || len(c.T) != 6 {
		t.Fatalf("24h: step %d, %d steps", c.Step, len(c.T))
	}
	// The first 5 minutes: minutes 0-4, 6 samples each.
	if got := float64(c.Avg["cpu"][0]); got != 2 {
		t.Fatalf("avg %v, want 2", got)
	}
	if got := float64(c.Max["cpu"][0]); got != 4 {
		t.Fatalf("max %v, want 4", got)
	}
	if !math.IsNaN(float64(c.Avg["mem"][0])) {
		t.Fatal("a measure never sampled has a value")
	}
	if c.T[1]-c.T[0] != c.Step {
		t.Fatalf("steps %v", c.T)
	}
	// Two hours on, the hour's range has left the first samples behind.
	clk.t = start.Add(2 * time.Hour)
	x := unknown()
	x[CPU] = 99
	s.mu.Lock()
	s.add(clk.t, x)
	s.mu.Unlock()
	v, _ = s.View("1h")
	if len(v.Series.T) != 1 || float64(v.Series.Avg["cpu"][0]) != 99 {
		t.Fatalf("1h after a gap: %v", v.Series.T)
	}
	v, _ = s.View("24h")
	if len(v.Series.T) != 7 {
		t.Fatalf("24h after a gap has %d steps, want 7 (the gap is no steps)", len(v.Series.T))
	}
}

// A clock set back by more than a step: what was recorded from then on
// goes, and the history goes on from there (rather than standing still
// until the clock catches up).
func TestClockSetBack(t *testing.T) {
	s, clk, _ := newTest(t, Config{})
	start := clk.t
	add := func(at time.Time, v float64) {
		x := unknown()
		x[CPU] = v
		s.mu.Lock()
		s.add(at, x)
		s.mu.Unlock()
	}
	for i := range 180 { // 30 minutes
		add(start.Add(time.Duration(i)*Every), 1)
	}
	back := start.Add(10 * time.Minute)
	for i := range 6 { // a minute, from 10 minutes in
		clk.t = back.Add(time.Duration(i) * Every)
		add(clk.t, 2)
	}
	for _, rng := range []string{"1h", "24h"} {
		v, _ := s.View(rng)
		c := v.Series
		for i := 1; i < len(c.T); i++ {
			if c.T[i] <= c.T[i-1] {
				t.Fatalf("%s: steps out of order %v", rng, c.T)
			}
		}
		if last := c.T[len(c.T)-1]; last > clk.t.UnixMilli() {
			t.Fatalf("%s: a step ahead of the clock: %d > %d", rng, last, clk.t.UnixMilli())
		}
		if got := float64(c.Max["cpu"][len(c.T)-1]); got != 2 {
			t.Fatalf("%s: the latest step has %v, want the samples since", rng, got)
		}
	}
	if v, _ := s.View("1h"); len(v.Series.T) != 60+6 {
		t.Fatalf("1h: %d steps, want the 10 minutes before and the minute since", len(v.Series.T))
	}
}

func TestSaveLoad(t *testing.T) {
	file := filepath.Join(t.TempDir(), "metrics.json")
	s, clk, _ := newTest(t, Config{File: file})
	start := clk.t
	for i := range 40 {
		clk.t = start.Add(time.Duration(i) * Every)
		x := unknown()
		x[Working] = float64(i % 4)
		s.mu.Lock()
		s.add(clk.t, x)
		s.mu.Unlock()
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("saved: %v %v", fi, err)
	}
	before, _ := s.View("24h")

	// A restart a minute later: the history is back, the step being filled
	// goes on.
	s2 := &Sampler{cfg: Config{File: file}, clock: func() time.Time { return start.Add(7 * time.Minute) }, last: unknown()}
	for _, r := range Ranges {
		s2.tiers = append(s2.tiers, &tier{Range: r, step: r.Step.Milliseconds()})
	}
	if err := s2.load(); err != nil {
		t.Fatal(err)
	}
	after, _ := s2.View("24h")
	if len(after.Series.T) != len(before.Series.T) || after.Series.T[0] != before.Series.T[0] {
		t.Fatalf("24h after a restart: %v, before %v", after.Series.T, before.Series.T)
	}
	// (saved to 5 significant digits)
	if a, b := after.Series.Avg["working"][0], before.Series.Avg["working"][0]; math.Abs(float64(a-b)) > 1e-3 {
		t.Fatalf("first step %v, was %v", a, b)
	}
	x := unknown()
	x[Working] = 10
	s2.mu.Lock()
	s2.add(start.Add(7*time.Minute), x)
	s2.mu.Unlock()
	after, _ = s2.View("24h")
	last := len(after.Series.T) - 1
	if after.Series.T[last] != before.Series.T[len(before.Series.T)-1] || float64(after.Series.Max["working"][last]) != 10 {
		t.Fatalf("the step being filled didn't go on: %v %v", after.Series.T, after.Series.Max["working"])
	}
	// It had 10 samples (2 3 0 1 2 3 0 1 2 3): the average counts them all.
	if got := float64(after.Series.Avg["working"][last]); math.Abs(got-27.0/11) > 1e-3 {
		t.Fatalf("the step's average after a restart: %v, want %v", got, 27.0/11)
	}
	// Long after, nothing old is shown.
	s3 := &Sampler{cfg: Config{File: file}, clock: func() time.Time { return start.Add(40 * 24 * time.Hour) }, last: unknown()}
	for _, r := range Ranges {
		s3.tiers = append(s3.tiers, &tier{Range: r, step: r.Step.Milliseconds()})
	}
	if err := s3.load(); err != nil {
		t.Fatal(err)
	}
	if v, _ := s3.View("30d"); len(v.Series.T) != 0 {
		t.Fatalf("40 days later: %v", v.Series.T)
	}
	// Saved with a clock ahead (later set back): the file is put aside,
	// not overwritten, and the history starts over.
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s4 := &Sampler{cfg: Config{File: file}, clock: func() time.Time { return start.Add(-24 * time.Hour) }, last: unknown()}
	for _, r := range Ranges {
		s4.tiers = append(s4.tiers, &tier{Range: r, step: r.Step.Milliseconds()})
	}
	if err := s4.load(); err == nil {
		t.Fatal("a history ahead of the clock was loaded")
	}
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the file is still there: %v", err)
	}
	if aside, _ := filepath.Glob(file + ".ahead-*"); len(aside) != 1 {
		t.Fatalf("put aside: %v", aside)
	}
	if v, _ := s4.View("24h"); len(v.Series.T) != 0 {
		t.Fatalf("loaded: %v", v.Series.T)
	}
	// A broken file: the history starts over.
	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if New(Config{File: file}) == nil {
		t.Fatal("no sampler")
	}
}

func TestNumJSON(t *testing.T) {
	b, err := json.Marshal([]Num{Num(math.NaN()), 1.5, 16234567890, 0})
	if err != nil || string(b) != "[null,1.5,1.6235e+10,0]" {
		t.Fatalf("%s %v", b, err)
	}
	var back []Num
	if err := json.Unmarshal(b, &back); err != nil || !math.IsNaN(float64(back[0])) || back[1] != 1.5 {
		t.Fatalf("%v %v", back, err)
	}
}
