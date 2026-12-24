// Package metrics records how loaded the server is and how much Collie is
// used. Every 10 seconds it samples the machine (CPU, load, memory, the
// fullest disk, disk and network I/O, the GPUs) and Collie (people with a
// page open, agents at work, sessions waiting for an answer, project
// containers running),
// and keeps the samples at four resolutions: the last hour in 10-second
// steps, then a day, a week and 30 days in coarser ones, each step with
// its average and its peak. The history is saved to a file now and then,
// and at shutdown, so a restart only leaves a gap.
package metrics

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/ops"
)

// The measures, as indexes of a Sample.
const (
	CPU        = iota // % of the CPUs' time busy
	Load              // 1-minute load average
	Mem               // bytes of memory in use (all but what is available)
	Swap              // bytes of swap in use
	Disk              // % used of the fullest file system Collie keeps data on
	NetIn             // bytes received per second (the machine's own interfaces)
	NetOut            // bytes sent per second
	People            // people with a Collie page open
	Working           // agents at work (starting or running a turn)
	Waiting           // sessions waiting for someone's answer
	Containers        // project containers running
	IOWait            // % of the CPUs' time idle waiting for I/O
	DiskRead          // bytes read per second (the machine's own disks)
	DiskWrite         // bytes written per second
	GPUUtil           // % busy, the average of the GPUs
	GPUMem            // bytes of GPU memory in use, on all the GPUs
	nSeries
)

// Names are the measures' names, as the API and the saved history use them.
var Names = [nSeries]string{"cpu", "load", "mem", "swap", "disk", "netIn", "netOut", "people", "working", "waiting", "containers",
	"iowait", "diskRead", "diskWrite", "gpu", "gpuMem"}

// Sample is one value of each measure; NaN where it is unknown.
type Sample [nSeries]float64

func unknown() Sample {
	var x Sample
	for i := range x {
		x[i] = math.NaN()
	}
	return x
}

// Every is how often the sampler samples.
const Every = 10 * time.Second

// containersEvery is how often it counts the containers (it asks Podman),
// and containersStale when a count is too old to go on with.
const (
	containersEvery = time.Minute
	containersStale = 3 * time.Minute
)

// saveEvery is how often the history is saved.
const saveEvery = 5 * time.Minute

// Range is a span of history and the step it is kept in.
type Range struct {
	Name string
	Step time.Duration
	N    int // steps
}

// Ranges are the spans kept, shortest first.
var Ranges = []Range{
	{"1h", Every, 360},
	{"24h", 5 * time.Minute, 288},
	{"7d", 30 * time.Minute, 336},
	{"30d", 2 * time.Hour, 360},
}

// Now is the range of a View with only the latest sample.
const Now = "now"

// Usage is how Collie is used right now.
type Usage struct{ People, Working, Waiting int }

// Config says where the sampler finds what it records.
type Config struct {
	// File keeps the history across restarts ("": it isn't kept).
	File string
	// Disk watches the file systems Collie keeps data on (nil: no Disk).
	Disk *ops.DiskWatch
	// Usage tells how Collie is used now (nil: unknown). It is called at
	// each sample, so it must be quick.
	Usage func() Usage
	// Containers counts the running project containers (false: it
	// couldn't). It is called once a minute, as it may take a while.
	Containers func() (int, bool)
}

// Sampler samples and keeps the history.
type Sampler struct {
	cfg   Config
	root  string           // / (tests: a folder of their own, with proc, sys…)
	clock func() time.Time // time.Now (tests: their own)
	gpu   gpuReader

	mu       sync.Mutex
	tiers    []*tier
	last     Sample
	lastAt   time.Time
	host     Host
	prevStat procStat
	prevNet  netBytes
	netAt    time.Time
	prevDisk diskBytes
	diskAt   time.Time
	ctrs     float64
	ctrsAt   time.Time

	liveMu   sync.Mutex
	livePrev *snapshot
	liveView LiveView

	usersMu sync.Mutex
	users   map[string]string // uid → name
	usersAt time.Time
}

// Host is what the machine has.
type Host struct {
	CPUs  int    `json:"cpus"`            // logical CPUs (threads)
	Cores int    `json:"cores,omitempty"` // physical cores, when the machine tells
	Model string `json:"model,omitempty"` // the CPU's
	Mem   uint64 `json:"mem,omitempty"`   // bytes
	Swap  uint64 `json:"swap,omitempty"`  // bytes
	// The GPUs: how many, the first one's name, and their memory.
	GPUs    int    `json:"gpus,omitempty"`
	GPUName string `json:"gpuName,omitempty"`
	GPUMem  uint64 `json:"gpuMem,omitempty"`
	OS      string `json:"os,omitempty"`
	Kernel  string `json:"kernel,omitempty"`
	Boot    int64  `json:"boot,omitempty"` // unix ms
}

// New makes a sampler and loads the history saved in cfg.File.
func New(cfg Config) *Sampler {
	s := &Sampler{cfg: cfg, clock: time.Now, last: unknown()}
	for _, r := range Ranges {
		s.tiers = append(s.tiers, &tier{Range: r, step: r.Step.Milliseconds()})
	}
	s.readHost()
	if err := s.load(); err != nil {
		log.Printf("metrics: %v (the history starts over)", err)
	}
	return s
}

// readHost reads what doesn't change while the machine runs.
func (s *Sampler) readHost() {
	h := Host{CPUs: runtime.NumCPU()}
	s.read("proc/cpuinfo", func(r io.Reader) { h.Model, h.Cores = cpuInfo(r) })
	s.read("proc/sys/kernel/osrelease", func(r io.Reader) {
		b, _ := io.ReadAll(io.LimitReader(r, 256))
		h.Kernel = strings.TrimSpace(string(b))
	})
	if !s.read("etc/os-release", func(r io.Reader) { h.OS = osName(r) }) {
		s.read("usr/lib/os-release", func(r io.Reader) { h.OS = osName(r) })
	}
	s.mu.Lock()
	h.Mem, h.Swap, h.Boot = s.host.Mem, s.host.Swap, s.host.Boot
	h.GPUs, h.GPUName, h.GPUMem = s.host.GPUs, s.host.GPUName, s.host.GPUMem
	s.host = h
	s.mu.Unlock()
}

// Host is what the machine has.
func (s *Sampler) Host() Host {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host
}

// Run samples every Every and saves the history every few minutes, until
// the process ends.
func (s *Sampler) Run() {
	if s.cfg.Containers != nil {
		go func() {
			for {
				s.countContainers()
				time.Sleep(containersEvery)
			}
		}()
	}
	go func() {
		for {
			s.gpu.get(Every / 2)
			time.Sleep(Every)
		}
	}()
	// (A ticker, so that the time saving takes doesn't leave steps of
	// the last hour without a sample.)
	tick := time.NewTicker(Every)
	saved := time.Now()
	for {
		s.Sample()
		if time.Since(saved) >= saveEvery {
			if err := s.Save(); err != nil {
				log.Printf("metrics: save: %v", err)
			}
			saved = time.Now()
		}
		<-tick.C
	}
}

func (s *Sampler) countContainers() {
	n, ok := s.cfg.Containers()
	if !ok {
		return
	}
	s.mu.Lock()
	s.ctrs, s.ctrsAt = float64(n), s.clock()
	s.mu.Unlock()
}

// Sample takes a sample now and adds it to the history.
func (s *Sampler) Sample() Sample {
	x := unknown()
	var (
		st          procStat
		mem         memInfo
		nb          netBytes
		netOK       bool
		db          diskBytes
		diskOK      bool
		load        loadAvg
		disk, usage = math.NaN(), Usage{}
	)
	s.read("proc/stat", func(r io.Reader) { st = readStat(r) })
	s.read("proc/loadavg", func(r io.Reader) { load = readLoadAvg(r) })
	s.read("proc/meminfo", func(r io.Reader) { mem = readMem(r) })
	s.read("proc/net/dev", func(r io.Reader) { nb, netOK = readNet(r) })
	s.read("proc/diskstats", func(r io.Reader) { db, diskOK = readDiskStats(r, s.physicalDisk) })
	gpus, _ := s.gpu.latest()
	if s.cfg.Disk != nil {
		for _, u := range s.cfg.Disk.Last() {
			if u.Error == "" && (math.IsNaN(disk) || u.Pct > disk) {
				disk = u.Pct
			}
		}
	}
	if s.cfg.Usage != nil {
		usage = s.cfg.Usage()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if st.ok {
		if s.prevStat.ok {
			x[CPU] = cpuPct(s.prevStat.all.times(), st.all.times())
			x[IOWait] = splitPct(s.prevStat.all, st.all).iowait
		}
		s.prevStat = st
		if st.boot > 0 {
			s.host.Boot = st.boot * 1000
		}
	}
	x[Load] = load.load[0]
	if mem.ok {
		x[Mem] = float64(mem.used())
		x[Swap] = float64(mem.swapTotal - min(mem.swapFree, mem.swapTotal))
		s.host.Mem, s.host.Swap = mem.total, mem.swapTotal
	}
	if netOK {
		if dt := now.Sub(s.netAt).Seconds(); !s.netAt.IsZero() && dt > 0 && nb.in >= s.prevNet.in && nb.out >= s.prevNet.out {
			x[NetIn] = float64(nb.in-s.prevNet.in) / dt
			x[NetOut] = float64(nb.out-s.prevNet.out) / dt
		}
		s.prevNet, s.netAt = nb, now
	}
	if diskOK {
		if dt := now.Sub(s.diskAt).Seconds(); !s.diskAt.IsZero() && dt > 0 && db.read >= s.prevDisk.read && db.written >= s.prevDisk.written {
			x[DiskRead] = float64(db.read-s.prevDisk.read) / dt
			x[DiskWrite] = float64(db.written-s.prevDisk.written) / dt
		}
		s.prevDisk, s.diskAt = db, now
	}
	if len(gpus) > 0 {
		x[GPUUtil], x[GPUMem] = gpuTotals(gpus)
		s.host.GPUs, s.host.GPUName, s.host.GPUMem = len(gpus), gpus[0].Name, 0
		for _, g := range gpus {
			s.host.GPUMem += g.MemTotal
		}
	}
	x[Disk] = disk
	if s.cfg.Usage != nil {
		x[People], x[Working], x[Waiting] = float64(usage.People), float64(usage.Working), float64(usage.Waiting)
	}
	if !s.ctrsAt.IsZero() && now.Sub(s.ctrsAt) < containersStale {
		x[Containers] = s.ctrs
	}
	s.add(now, x)
	return x
}

// add puts a sample taken at t into the history (s.mu held).
func (s *Sampler) add(t time.Time, x Sample) {
	at := t.UnixMilli()
	for _, tr := range s.tiers {
		tr.add(at, x)
	}
	s.last, s.lastAt = x, t
}

// ---- the history ----

// Point is one step of the history: when it began (unix ms), and the
// average and peak of each measure over it.
type Point struct {
	T        int64
	Avg, Max Sample
}

// tier is the history of one range.
type tier struct {
	Range
	step   int64 // ms
	points []Point
	cur    acc // the step being filled
}

// acc adds up the samples of one step.
type acc struct {
	t        int64
	open     bool
	n        [nSeries]int
	sum, max Sample
}

func (a *acc) add(x Sample) {
	for i, v := range x {
		if math.IsNaN(v) {
			continue
		}
		if a.n[i] == 0 || v > a.max[i] {
			a.max[i] = v
		}
		a.sum[i] += v
		a.n[i]++
	}
}

func (a *acc) point() Point {
	p := Point{T: a.t, Avg: unknown(), Max: unknown()}
	for i, n := range a.n {
		if n > 0 {
			p.Avg[i], p.Max[i] = a.sum[i]/float64(n), a.max[i]
		}
	}
	return p
}

// bucket is the start of the step at (unix ms).
func (t *tier) bucket(at int64) int64 {
	b := at - at%t.step
	if at < 0 && at%t.step != 0 {
		b -= t.step
	}
	return b
}

func (t *tier) add(at int64, x Sample) {
	b := t.bucket(at)
	if t.cur.open && b < t.cur.t-t.step {
		t.wentBack(b)
	}
	if t.cur.open && b > t.cur.t {
		t.points = append(t.points, t.cur.point())
		t.cur = acc{}
	}
	if !t.cur.open {
		t.cur = acc{t: b, open: true}
	}
	// (A clock set back by less than a step adds to the step being
	// filled.)
	t.cur.add(x)
	t.trim(at)
}

// wentBack drops what was recorded from b on, b the step the clock went
// back to (by more than a step): else the history would stand still, all
// of it added to a step ahead, until the clock caught up.
func (t *tier) wentBack(b int64) {
	t.cur = acc{}
	i := len(t.points)
	for i > 0 && t.points[i-1].T >= b {
		i--
	}
	t.points = t.points[:i]
}

// from is the oldest step in the range at (unix ms).
func (t *tier) from(at int64) int64 { return t.bucket(at) - int64(t.N-1)*t.step }

// trim drops the steps that have left the range.
func (t *tier) trim(at int64) {
	from := t.from(at)
	i := 0
	for i < len(t.points) && t.points[i].T < from {
		i++
	}
	if i > 0 {
		t.points = append([]Point(nil), t.points[i:]...)
	}
}

// closed is the range's steps at at, but the one being filled.
func (t *tier) closed(at int64) []Point {
	from := t.from(at)
	out := make([]Point, 0, len(t.points)+1)
	for _, p := range t.points {
		if p.T >= from {
			out = append(out, p)
		}
	}
	return out
}

// list is the range's steps at at, the one being filled last.
func (t *tier) list(at int64) []Point {
	out := t.closed(at)
	if t.cur.open && t.cur.t >= t.from(at) {
		out = append(out, t.cur.point())
	}
	return out
}

// ---- what is shown ----

// Num is a measure's value in JSON: null where it is unknown.
type Num float64

func (n Num) MarshalJSON() ([]byte, error) {
	v := float64(n)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return []byte("null"), nil
	}
	return strconv.AppendFloat(nil, v, 'g', 5, 64), nil
}

func (n *Num) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*n = Num(math.NaN())
		return nil
	}
	v, err := strconv.ParseFloat(string(b), 64)
	*n = Num(v)
	return err
}

func values(x Sample) map[string]Num {
	m := make(map[string]Num, nSeries)
	for i, v := range x {
		m[Names[i]] = Num(v)
	}
	return m
}

// Columns are steps of the history, one list per measure.
type Columns struct {
	Step int64            `json:"step"` // ms
	T    []int64          `json:"t"`    // each step's start (unix ms)
	Avg  map[string][]Num `json:"avg"`
	Max  map[string][]Num `json:"max"`
}

func columns(step int64, ps []Point) *Columns {
	c := &Columns{Step: step, T: make([]int64, len(ps)), Avg: map[string][]Num{}, Max: map[string][]Num{}}
	for i := range nSeries {
		c.Avg[Names[i]] = make([]Num, len(ps))
		c.Max[Names[i]] = make([]Num, len(ps))
	}
	for j, p := range ps {
		c.T[j] = p.T
		for i := range nSeries {
			c.Avg[Names[i]][j] = Num(p.Avg[i])
			c.Max[Names[i]][j] = Num(p.Max[i])
		}
	}
	return c
}

func (c *Columns) points() []Point {
	ps := make([]Point, len(c.T))
	for j, t := range c.T {
		ps[j] = Point{T: t, Avg: unknown(), Max: unknown()}
		for i := range nSeries {
			if a := c.Avg[Names[i]]; j < len(a) {
				ps[j].Avg[i] = float64(a[j])
			}
			if m := c.Max[Names[i]]; j < len(m) {
				ps[j].Max[i] = float64(m[j])
			}
		}
	}
	return ps
}

// View is what the server tells of itself: the machine, the latest
// sample and, unless the range is Now, the history over the range.
type View struct {
	Range  string         `json:"range"`
	At     int64          `json:"at,omitempty"` // when the latest sample was taken (unix ms)
	Host   Host           `json:"host"`
	Now    map[string]Num `json:"now"`
	Series *Columns       `json:"series,omitempty"`
}

// View is the history over the named range (one of Ranges, or Now); false
// if there is no such range.
func (s *Sampler) View(rng string) (View, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := View{Range: rng, Host: s.host, Now: values(s.last)}
	if !s.lastAt.IsZero() {
		v.At = s.lastAt.UnixMilli()
	}
	if rng == Now {
		return v, true
	}
	for _, t := range s.tiers {
		if t.Name == rng {
			v.Series = columns(t.step, t.list(s.clock().UnixMilli()))
			return v, true
		}
	}
	return View{}, false
}

// ---- saving ----

type saved struct {
	V int `json:"v"`
	// Tiers are the steps of each range but the one being filled.
	Tiers map[string]*Columns `json:"tiers"`
	// Open are the steps being filled, with how many samples each
	// measure had, so that a restart goes on filling them as they were.
	Open map[string]*openStep `json:"open,omitempty"`
}

type openStep struct {
	T   int64          `json:"t"`
	N   map[string]int `json:"n"`
	Sum map[string]Num `json:"sum"`
	Max map[string]Num `json:"max"`
}

func (a *acc) saved() *openStep {
	o := &openStep{T: a.t, N: map[string]int{}, Sum: map[string]Num{}, Max: map[string]Num{}}
	for i, n := range a.n {
		if n > 0 {
			o.N[Names[i]], o.Sum[Names[i]], o.Max[Names[i]] = n, Num(a.sum[i]), Num(a.max[i])
		}
	}
	return o
}

func (o *openStep) acc() acc {
	a := acc{t: o.T, open: true}
	for i, name := range Names {
		sum, mx := float64(o.Sum[name]), float64(o.Max[name])
		if n := o.N[name]; n > 0 && !math.IsNaN(sum) && !math.IsNaN(mx) {
			a.n[i], a.sum[i], a.max[i] = n, sum, mx
		}
	}
	return a
}

// Save writes the history to the file (if there is one).
func (s *Sampler) Save() error {
	if s.cfg.File == "" {
		return nil
	}
	s.mu.Lock()
	out := saved{V: 1, Tiers: map[string]*Columns{}, Open: map[string]*openStep{}}
	now := s.clock().UnixMilli()
	for _, t := range s.tiers {
		out.Tiers[t.Name] = columns(t.step, t.closed(now))
		if t.cur.open {
			out.Open[t.Name] = t.cur.saved()
		}
	}
	s.mu.Unlock()
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return fsutil.WriteFile(s.cfg.File, b, 0o600)
}

// aheadSlack is how far ahead of the clock saved steps may be before the
// clock is taken to be behind.
const aheadSlack = time.Minute

// load reads the history saved in the file. Saved with a clock ahead of
// this one (one that is behind, before it is set), the file is moved
// aside rather than overwritten, and the history starts over.
func (s *Sampler) load() error {
	if s.cfg.File == "" {
		return nil
	}
	b, err := os.ReadFile(s.cfg.File)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var in saved
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	if in.V != 1 {
		return nil
	}
	now := s.clock()
	latest := int64(math.MinInt64)
	for _, c := range in.Tiers {
		if c != nil && len(c.T) > 0 {
			latest = max(latest, c.T[len(c.T)-1])
		}
	}
	for _, o := range in.Open {
		if o != nil {
			latest = max(latest, o.T)
		}
	}
	if latest > now.Add(aheadSlack).UnixMilli() {
		aside := s.cfg.File + ".ahead-" + now.UTC().Format("20060102T150405")
		if err := os.Rename(s.cfg.File, aside); err != nil {
			return err
		}
		return errors.New("the saved history is ahead of the clock (is the clock set?); moved it to " + aside)
	}
	at := now.UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tiers {
		c := in.Tiers[t.Name]
		if c == nil || c.Step != t.step {
			continue
		}
		from, cur := t.from(at), t.bucket(at)
		t.points = nil
		last := int64(math.MinInt64)
		for _, p := range c.points() {
			if p.T < from || p.T >= cur || p.T <= last {
				continue
			}
			last = p.T
			t.points = append(t.points, p)
		}
		o := in.Open[t.Name]
		switch {
		case o == nil || o.T < from || o.T <= last || o.T > cur:
		case o.T == cur:
			t.cur = o.acc() // goes on being filled
		default:
			a := o.acc()
			t.points = append(t.points, a.point()) // its time is over
		}
	}
	return nil
}
