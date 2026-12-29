package sandbox

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/tattsun/collie/internal/model"
)

// Limits are the resource limits of a container: its memory ("4g"), CPUs
// ("2") and processes. "" and 0 are unset; a memory or CPUs of "0" is no
// limit.
//
// Which apply to a project's containers, field by field: the project's
// own (its Settings), else the admins' default (Settings → Containers and
// storage, SetDefaultLimits), else the server's (Config: its --container-*
// flags or COLLIE_CONTAINER_* variables, else worked out from the machine).
// Every project's, a Home's too, and its checks'.
type Limits struct {
	Memory string `json:"memory,omitempty"`
	CPUs   string `json:"cpus,omitempty"`
	Pids   int    `json:"pids,omitempty"`
}

// Or is l with its unset fields taken from d.
func (l Limits) Or(d Limits) Limits {
	if l.Memory == "" {
		l.Memory = d.Memory
	}
	if l.CPUs == "" {
		l.CPUs = d.CPUs
	}
	if l.Pids <= 0 {
		l.Pids = d.Pids
	}
	return l
}

// SetDefaultLimits sets where the admins' default limits come from: they
// apply to the containers of projects without limits of their own, in
// place of the server's (see Limits). f is called for every container
// started, and must not wait for Collie's state to be saved.
func (m *Manager) SetDefaultLimits(f func() Limits) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.adminLimits = f
}

// LimitsChanged tells the pages that the default limits changed (OnChange):
// projects' settings show them.
func (m *Manager) LimitsChanged() { m.changed() }

// ServerLimits are the server's default limits: its flags or environment,
// else worked out from the machine.
func (m *Manager) ServerLimits() Limits {
	return Limits{Memory: m.cfg.Memory, CPUs: m.cfg.CPUs, Pids: m.cfg.Pids}
}

// DefaultLimits are the limits of a project's containers when it has none
// of its own: the admins', else the server's.
func (m *Manager) DefaultLimits() Limits {
	m.mu.Lock()
	f := m.adminLimits
	m.mu.Unlock()
	var a Limits
	if f != nil {
		a = f()
	}
	return a.Or(m.ServerLimits())
}

// Limits are the limits the project's containers get (see Limits).
func (m *Manager) Limits(p model.Project) Limits {
	return Limits{Memory: p.Memory, CPUs: p.CPUs, Pids: p.Pids}.Or(m.DefaultLimits())
}

// Machine is the memory (in bytes, 0 if unknown) and the number of CPUs
// of the machine the containers run on.
func (m *Manager) Machine() (memory int64, cpus int) {
	memory, cpus = m.cfg.MachineMemory, m.cfg.MachineCPUs
	if memory == 0 {
		memory = MachineMemory()
	}
	if cpus == 0 {
		cpus = runtime.NumCPU()
	}
	return memory, cpus
}

// MachineMemory is this machine's memory in bytes (0 if unknown).
func MachineMemory() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(l, "MemTotal:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				kb, _ := strconv.ParseInt(f[0], 10, 64)
				return kb << 10
			}
		}
	}
	return 0
}

// The bounds of the admins' default limits, besides the machine's: less
// than these would keep agents from running at all.
const (
	minDefaultMemory = 512 << 20
	minDefaultPids   = 64
	maxPids          = 4194304 // the kernel's most (pid_max)
)

var (
	memoryRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([kmgKMG]?)$`)
	cpusRe   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

// MemoryBytes is a memory limit ("512m", "8g", "1.5g", bytes without a
// unit) in bytes.
func MemoryBytes(s string) (int64, bool) {
	sm := memoryRe.FindStringSubmatch(s)
	if sm == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(sm[1], 64)
	if err != nil {
		return 0, false
	}
	switch strings.ToLower(sm[2]) {
	case "k":
		n *= 1 << 10
	case "m":
		n *= 1 << 20
	case "g":
		n *= 1 << 30
	}
	if n >= math.MaxInt64 {
		return 0, false
	}
	return int64(n), true
}

// CheckDefaultLimits says what is wrong with l's set fields as the default
// limits of containers here: a memory like a project's ("8g", or "0" for
// none) of at least 512 MB, CPUs as a number ("2", "1.5", or "0" for none),
// a process limit of at least 64, and neither more memory nor more CPUs
// than the machine has.
func (m *Manager) CheckDefaultLimits(l Limits) error {
	mem, cpus := m.Machine()
	if l.Memory != "" && l.Memory != "0" {
		n, ok := MemoryBytes(l.Memory)
		switch {
		case !ok:
			return fmt.Errorf("memory %q: give a number with k, m or g, such as 8g", l.Memory)
		case n < minDefaultMemory:
			return fmt.Errorf("memory %q: give at least 512m, which agents need to run", l.Memory)
		case mem > 0 && n > mem:
			return fmt.Errorf("memory %q: this server has %s", l.Memory, gb(mem))
		}
	}
	if l.CPUs != "" && l.CPUs != "0" {
		n, err := strconv.ParseFloat(l.CPUs, 64)
		switch {
		case !cpusRe.MatchString(l.CPUs) || err != nil:
			return fmt.Errorf("CPUs %q: give a number, such as 2 or 1.5", l.CPUs)
		case n < 0.01:
			return fmt.Errorf("CPUs %q: give at least 0.01", l.CPUs)
		case n > float64(cpus):
			return fmt.Errorf("CPUs %q: this server has %d", l.CPUs, cpus)
		}
	}
	switch {
	case l.Pids < 0:
		return errors.New("give a process limit of 64 or more")
	case l.Pids > 0 && l.Pids < minDefaultPids:
		return fmt.Errorf("processes %d: give at least %d, which agents need to run", l.Pids, minDefaultPids)
	case l.Pids > maxPids:
		return fmt.Errorf("processes %d: give at most %d", l.Pids, maxPids)
	}
	return nil
}

// gb says a size in bytes in GB, to a tenth.
func gb(n int64) string {
	return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
}
