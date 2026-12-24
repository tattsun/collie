package awake

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestKeeper(t *testing.T) {
	k := &keeper{argv: []string{"sleep", "60"}}
	t.Cleanup(func() { k.set(false) })

	k.set(true)
	if k.cmd == nil {
		t.Fatal("not kept awake")
	}
	pid := k.cmd.Process.Pid
	k.set(true)
	if k.cmd.Process.Pid != pid {
		t.Fatal("started again while it runs")
	}

	k.set(false)
	if k.cmd != nil || alive(pid) {
		t.Fatal("still kept awake")
	}

	// Ended by someone else: started again.
	k.set(true)
	pid = k.cmd.Process.Pid
	_ = k.cmd.Process.Kill()
	<-k.done
	k.set(true)
	if k.cmd == nil || k.cmd.Process.Pid == pid {
		t.Fatal("not started again after it ended")
	}
}

func TestKeeperWithoutTheCommand(t *testing.T) {
	k := &keeper{argv: []string{"/nonexistent/caffeinate"}}
	k.set(true)
	if k.cmd != nil || !k.failed {
		t.Fatalf("cmd = %v, failed = %v", k.cmd, k.failed)
	}
	k.set(false)
}

func TestRunElsewhere(t *testing.T) {
	if command() != nil {
		t.Skip("keeps this machine awake")
	}
	done := make(chan struct{})
	go func() { Run(t.Context(), func() bool { return true }, time.Millisecond); close(done) }()
	select {
	case <-done: // nothing to do here
	case <-time.After(5 * time.Second):
		t.Fatal("Run doesn't return where there is nothing to keep awake")
	}
}

// On a Mac: caffeinate holds the assertion that keeps it from sleeping
// for want of input, and lets go of it.
func TestCaffeinate(t *testing.T) {
	argv := command()
	if argv == nil {
		t.Skip("only on a Mac")
	}
	k := &keeper{argv: argv}
	t.Cleanup(func() { k.set(false) })
	k.set(true)
	if k.cmd == nil {
		t.Fatal("caffeinate didn't start")
	}
	mine := fmt.Sprintf("pid %d(caffeinate)", k.cmd.Process.Pid)
	held := func() bool {
		out, err := exec.Command("pmset", "-g", "assertions").Output()
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(out)) {
			if strings.Contains(line, mine) && strings.Contains(line, "PreventUserIdleSystemSleep") {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(5 * time.Second)
	for !held() {
		if time.Now().After(deadline) {
			t.Fatalf("no PreventUserIdleSystemSleep for %s", mine)
		}
		time.Sleep(100 * time.Millisecond)
	}
	k.set(false)
	if held() {
		t.Fatal("still held after it was let go")
	}
}
