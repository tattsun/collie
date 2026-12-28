package ops

import (
	"fmt"
	"math"
	"sync"
	"time"
)

// Disk levels.
const (
	DiskOK   = "ok"
	DiskWarn = "warn" // admins are warned
	DiskFull = "full" // no new sessions or containers start
)

// Default thresholds (shares of a file system in use).
const (
	DefaultDiskWarn = 0.85
	DefaultDiskFull = 0.95
	// diskSlack is how far use must drop below a threshold before its
	// level is left again (so that hovering around it doesn't flap).
	diskSlack = 0.02
)

// DiskUsage is the state of one file system Collie keeps data on.
type DiskUsage struct {
	// Paths are the watched paths on this file system.
	Paths []string `json:"paths"`
	Total uint64   `json:"total"` // bytes
	Free  uint64   `json:"free"`  // available to Collie's user
	Used  uint64   `json:"used"`
	Pct   float64  `json:"pct"` // used / (used + free), 0-100
	Level string   `json:"level"`
	Error string   `json:"error,omitempty"`
}

// DiskWatch watches the free space of the file systems that hold Collie's
// data, projects and containers. Above Warn it warns admins; above Full it
// says so through FullErr, and Collie stops starting sessions and
// containers until space is freed.
type DiskWatch struct {
	Paths      []string
	Warn, Full float64 // 0-1 (default DefaultDiskWarn, DefaultDiskFull)
	Bus        *Bus    // where its events go (default Default)

	mu     sync.Mutex
	levels map[string]string // by file system (its first path)
	last   []DiskUsage
	at     time.Time
	statfs func(path string) (fsStat, error)
}

// fsStat is what statfs tells about a file system.
type fsStat struct {
	dev                uint64
	total, free, avail uint64 // bytes
}

func (w *DiskWatch) thresholds() (warn, full float64) {
	warn, full = w.Warn, w.Full
	if warn <= 0 {
		warn = DefaultDiskWarn
	}
	if full <= 0 {
		full = DefaultDiskFull
	}
	return warn, full
}

func (w *DiskWatch) bus() *Bus {
	if w.Bus != nil {
		return w.Bus
	}
	return Default
}

// Run checks every interval, until the process ends.
func (w *DiskWatch) Run(every time.Duration) {
	for {
		w.Check()
		time.Sleep(every)
	}
}

// Check looks at the file systems now, reports level changes (events) and
// returns their state.
func (w *DiskWatch) Check() []DiskUsage {
	stat := w.statfs
	if stat == nil {
		stat = statfs
	}
	warn, full := w.thresholds()
	byDev := map[uint64]int{}
	var out []DiskUsage
	for _, p := range w.Paths {
		if p == "" {
			continue
		}
		st, err := stat(p)
		if err != nil {
			out = append(out, DiskUsage{Paths: []string{p}, Level: DiskOK, Error: err.Error()})
			continue
		}
		if i, ok := byDev[st.dev]; ok {
			out[i].Paths = append(out[i].Paths, p)
			continue
		}
		byDev[st.dev] = len(out)
		used := st.total - min(st.free, st.total)
		u := DiskUsage{Paths: []string{p}, Total: st.total, Free: st.avail, Used: used}
		if used+st.avail > 0 {
			u.Pct = math.Round(float64(used)/float64(used+st.avail)*1000) / 10
		}
		out = append(out, u)
	}
	type change struct {
		u        DiskUsage
		from, to string
	}
	var changes []change
	w.mu.Lock()
	if w.levels == nil {
		w.levels = map[string]string{}
	}
	for i := range out {
		u := &out[i]
		if u.Error != "" {
			continue
		}
		key := u.Paths[0]
		prev := w.levels[key]
		if prev == "" {
			prev = DiskOK
		}
		share := u.Pct / 100
		lvl := DiskOK
		switch {
		case share >= full, prev == DiskFull && share >= full-diskSlack:
			lvl = DiskFull
		case share >= warn, prev != DiskOK && share >= warn-diskSlack:
			lvl = DiskWarn
		}
		u.Level = lvl
		w.levels[key] = lvl
		if lvl != prev {
			changes = append(changes, change{*u, prev, lvl})
		}
	}
	w.last, w.at = out, time.Now()
	w.mu.Unlock()
	for _, c := range changes {
		w.report(c.u, c.from, c.to)
	}
	return out
}

func (w *DiskWatch) report(u DiskUsage, from, to string) {
	attrs := map[string]any{"path": u.Paths[0], "pct": u.Pct, "free": u.Free, "total": u.Total}
	pct := fmt.Sprintf("%.0f%%", u.Pct)
	switch to {
	case DiskFull:
		w.bus().Emit(Event{Kind: "disk.full", Level: Error, Alert: true, Attrs: attrs,
			Text: fmt.Sprintf("The disk with %s is %s full (%s free): new sessions and containers are refused until space is freed", u.Paths[0], pct, FormatBytes(u.Free))})
	case DiskWarn:
		if from == DiskFull {
			w.bus().Emit(Event{Kind: "disk.warn", Level: Warn, Attrs: attrs,
				Text: fmt.Sprintf("The disk with %s is down to %s full: sessions and containers start again", u.Paths[0], pct)})
			return
		}
		w.bus().Emit(Event{Kind: "disk.warn", Level: Warn, Alert: true, Attrs: attrs,
			Text: fmt.Sprintf("The disk with %s is %s full (%s free)", u.Paths[0], pct, FormatBytes(u.Free))})
	default:
		w.bus().Emit(Event{Kind: "disk.ok", Attrs: attrs,
			Text: fmt.Sprintf("The disk with %s is down to %s full", u.Paths[0], pct)})
	}
}

// Last is the state found by the latest Check (nil before the first).
func (w *DiskWatch) Last() []DiskUsage {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]DiskUsage(nil), w.last...)
}

// Level is the worst level of the watched file systems as last checked.
func (w *DiskWatch) Level() string {
	lvl := DiskOK
	for _, u := range w.Last() {
		switch {
		case u.Level == DiskFull:
			return DiskFull
		case u.Level == DiskWarn:
			lvl = DiskWarn
		}
	}
	return lvl
}

// DiskFullError says why Collie doesn't start something new.
type DiskFullError struct {
	Path string
	Pct  float64
}

func (e *DiskFullError) Error() string {
	return fmt.Sprintf("The server's disk is almost full (%.0f%% used at %s), so Collie doesn't start new sessions or containers. Ask an admin to free space (Settings → Containers and storage → What takes the space).", e.Pct, e.Path)
}

// FullErr is a *DiskFullError while a watched file system is at the Full
// level (as last checked), else nil. A nil watch is never full.
func (w *DiskWatch) FullErr() error {
	if w == nil {
		return nil
	}
	for _, u := range w.Last() {
		if u.Level == DiskFull {
			return &DiskFullError{Path: u.Paths[0], Pct: u.Pct}
		}
	}
	return nil
}

// FormatBytes writes a size the way people read it (1.5 GB).
func FormatBytes(n uint64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTPE"[exp])
}
