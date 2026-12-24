package ops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestEmitLogsAndDelivers(t *testing.T) {
	b := NewBus()
	var lines []string
	b.SetLog(func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) })
	var got []string
	unsub := b.Subscribe(func(e Event) { got = append(got, "1:"+e.Kind) })
	b.Subscribe(func(e Event) { got = append(got, "2:"+e.Kind) })
	e := b.Emit(Event{Kind: "disk.warn", Level: Warn, Text: "The disk is 87% full", Attrs: map[string]any{"pct": 87, "path": "/home/collie data"}})
	if e.ID == "" || e.At == 0 {
		t.Fatalf("id/at not filled: %+v", e)
	}
	if strings.Join(got, ",") != "1:disk.warn,2:disk.warn" {
		t.Fatalf("delivered %v", got)
	}
	want := `event kind=disk.warn level=warn path="/home/collie data" pct=87 msg="The disk is 87% full"`
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("log %q, want %q", lines, want)
	}
	unsub()
	b.Emit(Event{Kind: "user.deleted", Actor: "alice", Attrs: map[string]any{"user": "bob"}})
	if strings.Join(got, ",") != "1:disk.warn,2:disk.warn,2:user.deleted" {
		t.Fatalf("after unsubscribe: %v", got)
	}
	if lines[1] != `event kind=user.deleted level=info actor=alice user=bob` {
		t.Fatalf("log %q", lines[1])
	}
	if r := b.Recent(); len(r) != 2 || r[0].Kind != "disk.warn" {
		t.Fatalf("recent %+v", r)
	}
}

func TestRecentIsBounded(t *testing.T) {
	b := NewBus()
	b.SetLog(nil)
	for i := range maxRecent + 10 {
		b.Emit(Event{Kind: fmt.Sprint(i)})
	}
	r := b.Recent()
	if len(r) != maxRecent || r[0].Kind != "10" {
		t.Fatalf("kept %d, first %s", len(r), r[0].Kind)
	}
}

func TestChecks(t *testing.T) {
	RegisterCheck("good", func(context.Context) error { return nil })
	RegisterCheck("bad", func(context.Context) error { return errors.New("nope") })
	defer RegisterCheck("good", nil)
	defer RegisterCheck("bad", nil)
	fails := RunChecks(context.Background())
	if len(fails) != 1 || fails["bad"] == nil {
		t.Fatalf("failures %v", fails)
	}
}

func TestRunMarker(t *testing.T) {
	dir := t.TempDir()
	b := NewBus()
	b.SetLog(nil)
	var kinds []string
	b.Subscribe(func(e Event) { kinds = append(kinds, e.Kind) })
	if err := markStarted(dir, "1.0.0", "boot-a", b); err != nil {
		t.Fatal(err)
	}
	MarkStopped(dir)
	_ = markStarted(dir, "1.0.0", "boot-a", b) // after a clean stop: nothing to say
	_ = markStarted(dir, "1.0.0", "boot-a", b) // not stopped: crashed
	_ = markStarted(dir, "1.0.0", "boot-b", b) // the machine went down under it
	if strings.Join(kinds, ",") != "collie.crashed,collie.unclean_reboot" {
		t.Fatalf("events %v", kinds)
	}
}
