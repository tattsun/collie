package metrics

import (
	"bufio"
	"bytes"
	"context"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The machine's NVIDIA GPUs, as nvidia-smi tells them. Without it (or
// without such GPUs) there are none, and it is tried again now and then.

// GPU is one GPU now.
type GPU struct {
	Name       string `json:"name"`
	Util       Num    `json:"util"`     // % of the time busy
	MemUsed    uint64 `json:"memUsed"`  // bytes
	MemTotal   uint64 `json:"memTotal"` // bytes
	Temp       Num    `json:"temp"`     // °C
	Power      Num    `json:"power"`    // W
	PowerLimit Num    `json:"powerLimit"`
}

const (
	gpuWait  = 8 * time.Second // for nvidia-smi to answer
	gpuRetry = time.Minute     // after it couldn't
	gpuStale = 30 * time.Second
)

var gpuQuery = []string{"--query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw,power.limit", "--format=csv,noheader,nounits"}
var gpuAppsQuery = []string{"--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits"}

func nvidiaSMI(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "nvidia-smi", args...).Output()
}

// gpuReader asks nvidia-smi, at most once at a time, and keeps its last
// answer.
type gpuReader struct {
	run func(ctx context.Context, args ...string) ([]byte, error)

	mu       sync.Mutex
	at       time.Time // asked
	gpus     []GPU
	procs    map[int]uint64 // pid → bytes of GPU memory
	offUntil time.Time
}

// get is the GPUs and their processes, asking nvidia-smi unless its last
// answer is younger than maxAge.
func (g *gpuReader) get(maxAge time.Duration) ([]GPU, map[int]uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if !g.at.IsZero() && now.Sub(g.at) < maxAge || now.Before(g.offUntil) {
		return g.fresh(now)
	}
	run := g.run
	if run == nil {
		run = nvidiaSMI
	}
	ctx, cancel := context.WithTimeout(context.Background(), gpuWait)
	defer cancel()
	out, err := run(ctx, gpuQuery...)
	g.at = time.Now()
	if err != nil {
		g.gpus, g.procs, g.offUntil = nil, nil, g.at.Add(gpuRetry)
		return nil, nil
	}
	g.gpus = parseGPUs(out)
	g.procs = nil
	if len(g.gpus) > 0 {
		if out, err := run(ctx, gpuAppsQuery...); err == nil {
			g.procs = parseGPUApps(out)
		}
	}
	return g.gpus, g.procs
}

// latest is the last answer, if it isn't too old (it doesn't ask).
func (g *gpuReader) latest() ([]GPU, map[int]uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.fresh(time.Now())
}

func (g *gpuReader) fresh(now time.Time) ([]GPU, map[int]uint64) {
	if g.at.IsZero() || now.Sub(g.at) > gpuStale {
		return nil, nil
	}
	return g.gpus, g.procs
}

// gpuNum reads one of nvidia-smi's numbers ("[N/A]", "[Not Supported]":
// NaN).
func gpuNum(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// gpuBytes reads a size in MiB.
func gpuBytes(s string) uint64 {
	v := gpuNum(s)
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return uint64(v * (1 << 20))
}

func parseGPUs(out []byte) []GPU {
	var gs []GPU
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Split(sc.Text(), ",")
		if len(f) < 7 {
			continue
		}
		gs = append(gs, GPU{
			Name: strings.TrimSpace(f[0]), Util: Num(gpuNum(f[1])), MemUsed: gpuBytes(f[2]), MemTotal: gpuBytes(f[3]),
			Temp: Num(gpuNum(f[4])), Power: Num(gpuNum(f[5])), PowerLimit: Num(gpuNum(f[6])),
		})
	}
	return gs
}

func parseGPUApps(out []byte) map[int]uint64 {
	m := map[int]uint64{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		f := strings.Split(sc.Text(), ",")
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(f[0]))
		if err != nil {
			continue
		}
		m[pid] += gpuBytes(f[1])
	}
	return m
}

// gpuTotals are the GPUs' average use and the memory in use on them all
// (NaN without GPUs).
func gpuTotals(gs []GPU) (util, mem float64) {
	if len(gs) == 0 {
		return math.NaN(), math.NaN()
	}
	n := 0
	for _, g := range gs {
		if !math.IsNaN(float64(g.Util)) {
			util += float64(g.Util)
			n++
		}
		mem += float64(g.MemUsed)
	}
	if n == 0 {
		util = math.NaN()
	} else {
		util /= float64(n)
	}
	return util, mem
}
