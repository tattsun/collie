package metrics

import (
	"io"
	"math"
	"os"
	"slices"
	"time"
)

// Live is the machine right now, as top and htop show it: each CPU, where
// the CPUs' time goes, memory, the GPUs, I/O, and the processes. It
// compares a look at the machine with the one before (so the first
// answer takes a moment), and looks again at most every liveFresh,
// however many ask.

// Live is the range of a View of the machine right now (see LiveView).
const Live = "live"

// MemNow is the memory now, in bytes: Used, Cache and Free add up to
// Total.
type MemNow struct {
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`  // all but what is available
	Cache uint64 `json:"cache"` // available, but holding files: given back when needed
	Free  uint64 `json:"free"`
	// Swap
	SwapTotal uint64 `json:"swapTotal"`
	SwapUsed  uint64 `json:"swapUsed"`
}

// LiveView is the machine right now.
type LiveView struct {
	At int64 `json:"at"` // unix ms
	// CPU: % busy of all CPUs, where their time went (user includes
	// nice; system, interrupts; steal is time a virtual machine's host
	// gave to others), and % busy of each.
	CPU    Num    `json:"cpu"`
	User   Num    `json:"user"`
	System Num    `json:"system"`
	IOWait Num    `json:"iowait"`
	Steal  Num    `json:"steal"`
	Cores  []Num  `json:"cores"`
	Load   [3]Num `json:"load"` // over 1, 5 and 15 minutes
	// Mem is nil when unknown.
	Mem *MemNow `json:"mem,omitempty"`
	// Bytes per second.
	DiskRead  Num `json:"diskRead"`
	DiskWrite Num `json:"diskWrite"`
	NetIn     Num `json:"netIn"`
	NetOut    Num `json:"netOut"`
	// Processes, those running, and threads in all.
	Procs   int   `json:"procs"`
	Running int   `json:"running"`
	Threads int   `json:"threads"`
	GPUs    []GPU `json:"gpus,omitempty"`
	// Top are the busiest processes, by CPU first: only admins see them,
	// so they are left out of the JSON.
	Top []Proc `json:"-"`
}

// snapshot is a look at the machine, to compare with the next.
type snapshot struct {
	at     time.Time
	stat   procStat
	disk   diskBytes
	diskOK bool
	net    netBytes
	netOK  bool
	procs  []procRaw
}

const (
	liveFresh = 1500 * time.Millisecond // a look younger than this is told again
	liveFar   = time.Minute             // one older than this is too old to compare with
)

// liveFirst is the wait between the two looks of a first answer.
var liveFirst = 500 * time.Millisecond

func (s *Sampler) snap() *snapshot {
	x := &snapshot{at: time.Now()}
	s.read("proc/stat", func(r io.Reader) { x.stat = readStat(r) })
	s.read("proc/diskstats", func(r io.Reader) { x.disk, x.diskOK = readDiskStats(r, s.physicalDisk) })
	s.read("proc/net/dev", func(r io.Reader) { x.net, x.netOK = readNet(r) })
	x.procs = s.listProcs()
	return x
}

// Live is the machine right now.
func (s *Sampler) Live() LiveView {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.livePrev != nil && time.Since(s.livePrev.at) < liveFresh {
		return s.liveView
	}
	prev := s.livePrev
	if prev == nil || time.Since(prev.at) > liveFar {
		prev = s.snap()
		time.Sleep(liveFirst)
	}
	cur := s.snap()
	var (
		mem  memInfo
		load loadAvg
	)
	s.read("proc/meminfo", func(r io.Reader) { mem = readMem(r) })
	s.read("proc/loadavg", func(r io.Reader) { load = readLoadAvg(r) })
	gpus, gpuProcs := s.gpu.get(liveFresh)
	v := liveFrom(prev, cur, mem, load, gpus, gpuProcs)
	v.At = s.clock().UnixMilli()
	s.details(v.Top)
	s.livePrev, s.liveView = cur, v
	return v
}

// liveFrom compares two looks at the machine.
func liveFrom(prev, cur *snapshot, mem memInfo, load loadAvg, gpus []GPU, gpuProcs map[int]uint64) LiveView {
	nan := Num(math.NaN())
	v := LiveView{CPU: nan, User: nan, System: nan, IOWait: nan, Steal: nan, DiskRead: nan, DiskWrite: nan, NetIn: nan, NetOut: nan, GPUs: gpus}
	if prev.stat.ok && cur.stat.ok {
		v.CPU = Num(cpuPct(prev.stat.all.times(), cur.stat.all.times()))
		sp := splitPct(prev.stat.all, cur.stat.all)
		v.User, v.System, v.IOWait, v.Steal = Num(sp.user), Num(sp.system), Num(sp.iowait), Num(sp.steal)
		if len(prev.stat.cores) == len(cur.stat.cores) {
			v.Cores = make([]Num, len(cur.stat.cores))
			for i, c := range cur.stat.cores {
				v.Cores[i] = Num(cpuPct(prev.stat.cores[i].times(), c.times()))
			}
		}
	}
	for i, l := range load.load {
		v.Load[i] = Num(l)
	}
	if mem.ok {
		used := mem.used()
		free := min(mem.free, mem.total-used)
		v.Mem = &MemNow{Total: mem.total, Used: used, Cache: mem.total - used - free, Free: free,
			SwapTotal: mem.swapTotal, SwapUsed: mem.swapTotal - min(mem.swapFree, mem.swapTotal)}
	}
	dt := cur.at.Sub(prev.at).Seconds()
	if dt > 0 {
		if prev.diskOK && cur.diskOK && cur.disk.read >= prev.disk.read && cur.disk.written >= prev.disk.written {
			v.DiskRead, v.DiskWrite = Num(float64(cur.disk.read-prev.disk.read)/dt), Num(float64(cur.disk.written-prev.disk.written)/dt)
		}
		if prev.netOK && cur.netOK && cur.net.in >= prev.net.in && cur.net.out >= prev.net.out {
			v.NetIn, v.NetOut = Num(float64(cur.net.in-prev.net.in)/dt), Num(float64(cur.net.out-prev.net.out)/dt)
		}
	}
	v.Procs, v.Running, v.Threads = len(cur.procs), load.running, load.threads

	// Each process's share of one CPU: its ticks against one CPU's
	// (all the CPUs' ticks over how many there are); without those, the
	// time between the looks.
	perCPU := float64(0)
	if prev.stat.ok && cur.stat.ok {
		if a, b := prev.stat.all.times().total, cur.stat.all.times().total; b > a {
			perCPU = float64(b-a) / float64(max(1, len(cur.stat.cores)))
		}
	}
	if perCPU == 0 {
		perCPU = dt * userHZ
	}
	before := make(map[int]procRaw, len(prev.procs))
	for _, p := range prev.procs {
		before[p.pid] = p
	}
	cpu := make([]float64, len(cur.procs))
	for i, p := range cur.procs {
		used := p.ticks // (started since the last look)
		if b, ok := before[p.pid]; ok && b.start == p.start {
			used = p.ticks - min(b.ticks, p.ticks)
		}
		if perCPU > 0 {
			cpu[i] = float64(used) / perCPU * 100
		}
	}
	page := uint64(os.Getpagesize())
	for _, i := range busiest(cpu, cur.procs, gpuProcs) {
		p := cur.procs[i]
		x := Proc{PID: p.pid, Name: p.name, State: p.state, Threads: p.threads, CPU: Num(cpu[i]), Mem: p.rss * page,
			GPUMem: gpuProcs[p.pid], Time: float64(p.ticks) / userHZ}
		if cur.stat.boot > 0 {
			x.Start = cur.stat.boot*1000 + int64(p.start)*1000/userHZ
		}
		v.Top = append(v.Top, x)
	}
	slices.SortFunc(v.Top, func(a, b Proc) int {
		switch {
		case a.CPU > b.CPU:
			return -1
		case a.CPU < b.CPU:
			return 1
		case a.Mem > b.Mem:
			return -1
		case a.Mem < b.Mem:
			return 1
		}
		return a.PID - b.PID
	})
	return v
}
