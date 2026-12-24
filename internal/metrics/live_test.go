package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseProcStat(t *testing.T) {
	p, ok := parseProcStat("4242 (my (odd) proc) S 1 4242 4242 0 -1 4194560 100 0 0 0 250 50 0 0 20 0 7 0 12345 1000000 300 18446744073709551615\n")
	if !ok || p.pid != 4242 || p.name != "my (odd) proc" || p.state != "S" || p.ticks != 300 || p.threads != 7 || p.start != 12345 || p.rss != 300 {
		t.Fatalf("got %+v %v", p, ok)
	}
	if _, ok := parseProcStat("12 (short) S 1 2"); ok {
		t.Fatal("a short line read")
	}
}

func TestHostInfo(t *testing.T) {
	model, cores := cpuInfo(strings.NewReader(`processor	: 0
model name	: Some CPU @ 3.00GHz
physical id	: 0
core id		: 0

processor	: 1
model name	: Some CPU @ 3.00GHz
physical id	: 0
core id		: 0

processor	: 2
physical id	: 1
core id		: 0
`))
	if model != "Some CPU @ 3.00GHz" || cores != 2 {
		t.Fatalf("model %q, %d cores", model, cores)
	}
	if _, cores := cpuInfo(strings.NewReader("processor : 0\nBogoMIPS : 50\n")); cores != 0 {
		t.Fatalf("no core ids: %d cores", cores)
	}
	if got := osName(strings.NewReader("NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n")); got != "Ubuntu 24.04 LTS" {
		t.Fatalf("os %q", got)
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"proc/cpuinfo":              "model name : X\nphysical id : 0\ncore id : 0\ncore id : 1\n",
		"proc/sys/kernel/osrelease": "6.8.0-1-generic\n",
		"etc/os-release":            "PRETTY_NAME='Debian 12'\n",
	})
	s := &Sampler{root: root, clock: time.Now, last: unknown()}
	s.readHost()
	if h := s.Host(); h.Model != "X" || h.Cores != 2 || h.Kernel != "6.8.0-1-generic" || h.OS != "Debian 12" || h.CPUs < 1 {
		t.Fatalf("host %+v", h)
	}
}

func TestGPUs(t *testing.T) {
	gs := parseGPUs([]byte("NVIDIA A100-SXM4-80GB, 87, 40000, 81920, 61, 312.5, 400.00\nTesla T4, [N/A], 10, 15360, [N/A], [Not Supported], 70\n"))
	if len(gs) != 2 || gs[0].Name != "NVIDIA A100-SXM4-80GB" || gs[0].Util != 87 || gs[0].MemUsed != 40000<<20 || gs[0].MemTotal != 81920<<20 || gs[0].Temp != 61 || gs[0].Power != 312.5 {
		t.Fatalf("gpus %+v", gs)
	}
	if !math.IsNaN(float64(gs[1].Util)) || !math.IsNaN(float64(gs[1].Power)) {
		t.Fatalf("N/A read as %v %v", gs[1].Util, gs[1].Power)
	}
	if util, mem := gpuTotals(gs); util != 87 || mem != float64((40000+10)<<20) {
		t.Fatalf("totals %v %v", util, mem)
	}
	if apps := parseGPUApps([]byte("4242, 1024\n77, [N/A]\n4242, 1024\n")); apps[4242] != 2048<<20 || apps[77] != 0 {
		t.Fatalf("apps %v", apps)
	}

	calls := 0
	g := gpuReader{run: func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		return nil, errors.New("exec: \"nvidia-smi\": executable file not found in $PATH")
	}}
	if gs, _ := g.get(0); gs != nil {
		t.Fatalf("without nvidia-smi: %v", gs)
	}
	g.get(0)
	if calls != 1 {
		t.Fatalf("nvidia-smi asked %d times, want once until a minute has passed", calls)
	}
	g = gpuReader{run: func(_ context.Context, args ...string) ([]byte, error) {
		if strings.HasPrefix(args[0], "--query-compute-apps") {
			return []byte("10, 512\n"), nil
		}
		return []byte("GPU X, 50, 1024, 2048, 40, 100, 200\n"), nil
	}}
	gs, apps := g.get(0)
	if len(gs) != 1 || apps[10] != 512<<20 {
		t.Fatalf("gpus %+v apps %v", gs, apps)
	}
	if gs, _ := g.latest(); len(gs) != 1 {
		t.Fatal("the last answer wasn't kept")
	}
}

// A fake machine: two CPUs, a disk, and three processes, one in a
// container.
func fakeMachine(t *testing.T, root string, step int) {
	t.Helper()
	ctr := strings.Repeat("ab", 32)
	n := itoa(step)
	files := map[string]string{
		// step 0 → 1: cpu0 busy 80 of 100 ticks, cpu1 20 of 100; 10 ticks of I/O wait.
		"proc/stat":                   "cpu  " + pick(step, "1000 0 0 1000 0 0 0 0", "1090 0 10 1090 10 0 0 0") + "\ncpu0 " + pick(step, "500 0 0 500 0 0 0 0", "580 0 0 520 0 0 0 0") + "\ncpu1 " + pick(step, "500 0 0 500 0 0 0 0", "510 0 10 570 10 0 0 0") + "\nbtime 1700000000\n",
		"proc/meminfo":                "MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\nSwapTotal: 200 kB\nSwapFree: 150 kB\n",
		"proc/loadavg":                "1.50 1.00 0.50 3/250 999\n",
		"proc/diskstats":              "   8 0 sda 0 0 " + pick(step, "0", "2000") + " 0 0 0 " + pick(step, "0", "4000") + " 0 0 0 0\n 7 0 loop0 0 0 99999 0 0 0 99999 0 0 0 0\n",
		"proc/net/dev":                "h\nh\n eth0: " + pick(step, "0", "1000") + " 0 0 0 0 0 0 0 " + pick(step, "0", "500") + " 0 0 0 0 0 0 0\n",
		"sys/block/sda/device/vendor": "x",
		// pid 1: idle; pid 100 (in a container): 60 ticks in the step; pid 200: big.
		"proc/1/stat":      "1 (systemd) S 0 1 1 0 -1 0 0 0 0 0 10 10 0 0 20 0 1 0 1 0 100 0\n",
		"proc/1/status":    "Name:\tsystemd\nUid:\t0\t0\t0\t0\n",
		"proc/1/cmdline":   "/sbin/init\x00splash\x00",
		"proc/1/cgroup":    "0::/init.scope\n",
		"proc/100/stat":    "100 (python3 train) R 1 1 1 0 -1 0 0 0 0 0 " + pick(step, "100", "150") + " " + pick(step, "0", "10") + " 0 0 20 0 4 0 5000 0 2000 0\n",
		"proc/100/status":  "Name:\tpython3\nUid:\t123456\t123456\t123456\t123456\n",
		"proc/100/cmdline": "python3\x00train.py\x00--epochs\x00" + n + "\x00",
		"proc/100/cgroup":  "0::/user.slice/user-1000.slice/user@1000.service/user.slice/libpod-" + ctr + ".scope/container\n",
		"proc/200/stat":    "200 (postgres) S 1 1 1 0 -1 0 0 0 0 0 5 5 0 0 20 0 2 0 300 0 90000 0\n",
		"proc/200/status":  "Uid:\t0\t0\t0\t0\n",
		"proc/200/cmdline": "",
		"proc/200/cgroup":  "0::/system.slice/postgresql.service\n",
	}
	writeFiles(t, root, files)
}

func pick(step int, a, b string) string {
	if step == 0 {
		return a
	}
	return b
}

func TestLive(t *testing.T) {
	root := t.TempDir()
	s := &Sampler{root: root, clock: time.Now, last: unknown()}
	s.gpu.run = func(_ context.Context, args ...string) ([]byte, error) {
		if strings.HasPrefix(args[0], "--query-compute-apps") {
			return []byte("100, 3000\n"), nil
		}
		return []byte("GPU X, 75, 3000, 16000, 55, 120, 250\n"), nil
	}
	fakeMachine(t, root, 0)
	prev := s.snap()
	prev.at = time.Now().Add(-2 * time.Second)
	fakeMachine(t, root, 1)
	s.livePrev = prev
	v := s.Live()

	if v.CPU != 50 || v.User != 45 || v.System != 5 || v.IOWait != 5 || v.Steal != 0 {
		t.Fatalf("cpu %v: user %v system %v iowait %v steal %v", v.CPU, v.User, v.System, v.IOWait, v.Steal)
	}
	if len(v.Cores) != 2 || v.Cores[0] != 80 || v.Cores[1] != 20 {
		t.Fatalf("cores %v", v.Cores)
	}
	if v.Load != [3]Num{1.5, 1, 0.5} || v.Procs != 3 || v.Running != 3 || v.Threads != 250 {
		t.Fatalf("load %v procs %d running %d threads %d", v.Load, v.Procs, v.Running, v.Threads)
	}
	if m := v.Mem; m == nil || m.Total != 1000<<10 || m.Used != 600<<10 || m.Free != 100<<10 || m.Cache != 300<<10 || m.SwapUsed != 50<<10 {
		t.Fatalf("mem %+v", v.Mem)
	}
	// About 2 s between the looks: 1 MB read, 2 MB written (sectors), 1000 and 500 bytes.
	if r := float64(v.DiskRead); r < 2000*512/2.5 || r > 2000*512/1.5 {
		t.Fatalf("disk read %v", r)
	}
	if v.NetIn <= v.NetOut || math.IsNaN(float64(v.NetOut)) {
		t.Fatalf("net %v %v", v.NetIn, v.NetOut)
	}
	if len(v.GPUs) != 1 || v.GPUs[0].Util != 75 {
		t.Fatalf("gpus %+v", v.GPUs)
	}
	// The processes: the busiest first. Each CPU had 100 ticks; pid 100 used 60.
	if len(v.Top) != 3 {
		t.Fatalf("top %+v", v.Top)
	}
	p := v.Top[0]
	if p.PID != 100 || p.Name != "python3 train" || p.CPU != 60 || p.User != "123456" || p.Cmd != "python3 train.py --epochs 1" ||
		p.Container != strings.Repeat("ab", 32) || p.GPUMem != 3000<<20 || p.Threads != 4 || p.Time != 1.6 || p.Start != 1700000050000 {
		t.Fatalf("the busiest: %+v", p)
	}
	if p.Mem != 2000*uint64(os.Getpagesize()) {
		t.Fatalf("mem %d", p.Mem)
	}
	if v.Top[1].PID != 200 || v.Top[1].User != "root" || v.Top[1].Container != "" || v.Top[1].Cmd != "" {
		t.Fatalf("next: %+v", v.Top[1])
	}
	// Processes are for admins: not in the JSON.
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "python3") {
		t.Fatalf("processes in the JSON: %s", b)
	}

	// Asked again at once: the same look.
	if w := s.Live(); w.At != v.At {
		t.Fatal("looked again within a moment")
	}
}

// The busiest: by CPU, by memory and by GPU memory, idle ones left out.
func TestBusiest(t *testing.T) {
	var procs []procRaw
	var cpu []float64
	for i := range 100 {
		procs = append(procs, procRaw{pid: i + 1, rss: uint64(i)})
		cpu = append(cpu, float64(100-i)/10)
	}
	cpu[99] = 0
	got := busiest(cpu, procs, map[int]uint64{50: 1})
	want := map[int]bool{}
	for i := range topByCPU {
		want[i] = true
	}
	for i := 100 - topByMem; i < 100; i++ {
		want[i] = true
	}
	want[49] = true // pid 50, on the GPU
	if len(got) != len(want) {
		t.Fatalf("%d picked, want %d", len(got), len(want))
	}
	for _, i := range got {
		if !want[i] {
			t.Fatalf("picked %d", i)
		}
	}
}
