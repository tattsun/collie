package update

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tattsun/collie/internal/ops"
)

// `collie update --rollback` puts back the version an update replaced: the
// binary it kept as <exe>.prev. With restoreData it also puts back
// state.json and auth.json as they were when that update started (see
// apply.go), which loses every change made since.

type rollbackOpts struct {
	data, exe, unit, current string
	restoreData              bool
	out                      io.Writer
}

// rollback stops Collie, swaps the previous binary in, starts it and waits
// for it to come up. It returns the version now running.
func rollback(o rollbackOpts, svc Service, t timing) (string, error) {
	prev := o.exe + ".prev"
	if _, err := os.Stat(prev); err != nil {
		return "", fmt.Errorf("there is no previous version to go back to (%s): Collie keeps one only after it updated itself", prev)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	out, err := exec.CommandContext(ctx, prev, "--version").Output()
	cancel()
	if err != nil {
		return "", fmt.Errorf("the previous version (%s) does not run: %w", prev, err)
	}
	to := strings.TrimSpace(string(out))
	if to == o.current {
		return "", fmt.Errorf("the previous version is %s, the one running now", to)
	}
	backup := filepath.Join(o.data, "update", "backup")
	if o.restoreData {
		if _, err := os.Stat(filepath.Join(backup, "state.json")); err != nil {
			return "", fmt.Errorf("there is no copy of the data from before the update (%s)", backup)
		}
	}
	dir := filepath.Join(o.data, "update")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "apply.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return "", errors.New("an update is being applied; try again in a few minutes")
	}

	fmt.Fprintf(o.out, "stopping %s …\n", o.unit)
	if err := svc.Stop(o.unit); err != nil {
		_ = svc.Start(o.unit)
		return "", fmt.Errorf("stop %s: %w", o.unit, err)
	}
	// The version rolled back from stays next to it, to go forward again.
	if err := copyFile(o.exe, o.exe+".rolled-back", 0o755); err != nil {
		_ = svc.Start(o.unit)
		return "", fmt.Errorf("keep the current binary: %w; nothing was changed", err)
	}
	next := o.exe + ".new"
	err = copyFile(prev, next, 0o755)
	if err == nil {
		err = os.Rename(next, o.exe)
	}
	if err != nil {
		_ = os.Remove(next)
		_ = svc.Start(o.unit)
		return "", fmt.Errorf("put the previous binary in place: %w", err)
	}
	if o.restoreData {
		if err := restoreData(backup, o.data); err != nil {
			fmt.Fprintf(o.out, "warning: restoring the data failed: %v\n", err)
		}
	}
	fmt.Fprintf(o.out, "starting %s (%s) …\n", o.unit, to)
	runErr := startAndWait(applyOpts{data: o.data, unit: o.unit, to: to}, svc, t)
	res := Result{From: o.current, To: to, OK: runErr == nil, Rollback: true, At: time.Now().UnixMilli()}
	if runErr != nil {
		res.Error = runErr.Error()
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	if err := writeFileAtomic(filepath.Join(dir, "result.json"), b, 0o600); err != nil {
		fmt.Fprintf(o.out, "warning: write %s: %v\n", filepath.Join(dir, "result.json"), err)
	}
	if runErr != nil {
		return to, fmt.Errorf("%v (the version rolled back from is %s)", runErr, o.exe+".rolled-back")
	}
	return to, nil
}

func runRollback(args []string, current, defaultData string) int {
	fs := flag.NewFlagSet("update --rollback", flag.ContinueOnError)
	data := fs.String("data", defaultData, "data directory")
	unit := fs.String("unit", "collie.service", "systemd user unit running Collie")
	restore := fs.Bool("restore-data", false, "also put back state.json and auth.json as they were before the update (loses every change since)")
	yes := fs.Bool("yes", false, "do it")
	_ = fs.Bool("rollback", true, "")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !*yes {
		fmt.Printf("This stops Collie (%s), puts back the version the last update replaced (%s.prev) and starts it.\n", *unit, exe)
		fmt.Println("Running agents and terminals stop; conversations resume with the next message.")
		if *restore {
			fmt.Println("With --restore-data it also puts back state.json and auth.json from before that update: everything since (sessions, projects, users, settings) is lost.")
		}
		fmt.Println("Run again with --yes to do it. See \"Roll back an update\" in docs/setup.md for what a rollback can't undo.")
		return 1
	}
	to, err := rollback(rollbackOpts{data: *data, exe: exe, unit: *unit, current: current, restoreData: *restore, out: os.Stdout}, systemctl{}, defaultTiming)
	if err != nil {
		fmt.Fprintln(os.Stderr, "collie update --rollback:", err)
		return 1
	}
	ops.Emit(ops.Event{Kind: "update.rolled_back", Level: ops.Warn, Attrs: map[string]any{"from": current, "to": to, "via": "cli"},
		Text: fmt.Sprintf("Rolled Collie back by hand from %s to %s", current, to)})
	fmt.Printf("Collie %s is running. Automatic updates won't install %s again; Settings → Updates still offers it.\n", to, current)
	return 0
}
