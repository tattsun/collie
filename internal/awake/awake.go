// Package awake keeps the machine from going to sleep on its own while
// Collie's agents work, for Collie in the desktop app: a Mac sleeps after
// a while without anyone at it, and its agents stop until it wakes.
package awake

import (
	"context"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// command keeps the machine awake while it runs. On a Mac, caffeinate -i:
// no sleep for want of input (the display may still turn off, and a
// closed lid still puts a laptop to sleep), until Collie ends (-w) at the
// latest, should it end without stopping it. Nothing elsewhere.
func command() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return []string{"/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid())}
}

// Run looks every so often whether busy, and keeps the machine awake while
// it is, until ctx ends.
func Run(ctx context.Context, busy func() bool, every time.Duration) {
	argv := command()
	if argv == nil {
		return
	}
	k := &keeper{argv: argv}
	defer k.set(false)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		k.set(busy())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// keeper runs argv while it is told to keep the machine awake.
type keeper struct {
	argv   []string
	cmd    *exec.Cmd
	done   chan struct{} // closed when cmd has ended
	failed bool          // (said once)
}

// set keeps the machine awake, or lets it sleep again.
func (k *keeper) set(awake bool) {
	if k.cmd != nil {
		select {
		case <-k.done: // ended by someone else: again, if still wanted
			k.cmd = nil
		default:
		}
	}
	switch {
	case awake && k.cmd == nil:
		cmd := exec.Command(k.argv[0], k.argv[1:]...)
		if err := cmd.Start(); err != nil {
			if !k.failed {
				log.Printf("awake: can't keep this machine awake while agents work: %v", err)
				k.failed = true
			}
			return
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		k.cmd, k.done, k.failed = cmd, done, false
	case !awake && k.cmd != nil:
		_ = k.cmd.Process.Kill()
		<-k.done
		k.cmd = nil
	}
}
