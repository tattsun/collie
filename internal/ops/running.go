package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
)

// RunMarker is the file that says Collie is running; a clean shutdown
// removes it. Finding it at start means the last run ended some other way.
const RunMarker = "collie.running"

type runInfo struct {
	PID     int    `json:"pid"`
	Boot    string `json:"boot,omitempty"` // the kernel's boot id
	Version string `json:"version"`
	Started int64  `json:"started"`
}

// bootID tells this boot of the machine from others ("" if unknown).
func bootID() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// MarkStarted records that Collie runs, and reports (as an alert) when the
// previous run didn't end with a clean shutdown: it crashed or was killed,
// or the machine went down under it.
func MarkStarted(dataDir, version string) error {
	return markStarted(dataDir, version, bootID(), Default)
}

func markStarted(dataDir, version, boot string, bus *Bus) error {
	path := filepath.Join(dataDir, RunMarker)
	if b, err := os.ReadFile(path); err == nil {
		var prev runInfo
		_ = json.Unmarshal(b, &prev)
		attrs := map[string]any{"version": prev.Version, "pid": prev.PID}
		if prev.Started > 0 {
			attrs["started"] = time.UnixMilli(prev.Started).UTC().Format(time.RFC3339)
		}
		if prev.Boot != "" && boot != "" && prev.Boot != boot {
			bus.Emit(Event{Kind: "collie.unclean_reboot", Level: Warn, Alert: true, Attrs: attrs,
				Text: "The server restarted without stopping Collie first (a crash, a power cut or a forced reboot). Agents that were working stopped; check the sessions that were at work."})
		} else {
			bus.Emit(Event{Kind: "collie.crashed", Level: Error, Alert: true, Attrs: attrs,
				Text: fmt.Sprintf("Collie %s stopped unexpectedly (it crashed or was killed) and has started again; `journalctl --user -u collie` shows why", prev.Version)})
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	b, _ := json.Marshal(runInfo{PID: os.Getpid(), Boot: boot, Version: version, Started: time.Now().UnixMilli()})
	return fsutil.WriteFile(path, b, 0o600)
}

// MarkStopped records a clean shutdown.
func MarkStopped(dataDir string) {
	_ = os.Remove(filepath.Join(dataDir, RunMarker))
}
