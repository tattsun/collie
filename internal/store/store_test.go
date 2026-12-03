package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/fsutil"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
)

func TestTimelineFold(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = st.AppendItem("s", &model.Item{ID: "a", Kind: "text", Text: "one"})
	_ = st.AppendItem("s", &model.Item{ID: "b", Kind: "text", Text: "two"})
	_ = st.AppendItem("s", &model.Item{ID: "a", Kind: "text", Text: "one, final"})
	items, lines, err := st.LoadItems("s")
	if err != nil {
		t.Fatal(err)
	}
	if lines != 3 || len(items) != 2 {
		t.Fatalf("lines=%d items=%d", lines, len(items))
	}
	if items[0].ID != "a" || items[0].Text != "one, final" || items[1].ID != "b" {
		t.Fatalf("bad fold: %+v %+v", items[0], items[1])
	}
	if err := st.CompactItems("s", items); err != nil {
		t.Fatal(err)
	}
	if _, lines, _ = st.LoadItems("s"); lines != 2 {
		t.Fatalf("after compaction lines=%d", lines)
	}
}

func TestStatePersist(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	st.PutProject(model.Project{ID: "p", Name: "demo", Path: "/tmp/demo"})
	st.PutSession(model.Session{ID: "s", ProjectID: "p", Agent: "claude", Status: "idle"})
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st2.Session("s"); !ok {
		t.Fatal("session not persisted")
	}
	if p, ok := st2.Project("p"); !ok || p.Name != "demo" {
		t.Fatal("project not persisted")
	}
}

func TestTimelineRejectsBadSessionIDs(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{"", "../escape", "a/b", "..", "s.jsonl", "/etc/passwd"} {
		if err := st.AppendItem(sid, &model.Item{ID: "a"}); err == nil {
			t.Errorf("AppendItem(%q) wrote a timeline", sid)
		}
		if _, _, err := st.LoadItems(sid); err == nil {
			t.Errorf("LoadItems(%q) read a timeline", sid)
		}
		if err := st.CompactItems(sid, nil); err == nil {
			t.Errorf("CompactItems(%q) wrote a timeline", sid)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.jsonl")); err == nil {
		t.Error("a timeline was written outside the sessions folder")
	}
	if err := st.AppendItem("0123abcdef456789", &model.Item{ID: "a"}); err != nil {
		t.Errorf("a real session id: %v", err)
	}
}

func TestStateKeepsPreviousVersion(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	st.PutProject(model.Project{ID: "p1", Name: "one"})
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	st.PutProject(model.Project{ID: "p2", Name: "two"})
	if err := st.Flush(); err != nil {
		t.Fatal(err)
	}
	prev, err := os.ReadFile(filepath.Join(dir, "state.json.1"))
	if err != nil || !strings.Contains(string(prev), `"p1"`) || strings.Contains(string(prev), `"p2"`) {
		t.Fatalf("state.json.1 = %s (%v)", prev, err)
	}
}

func TestBrokenStateRestoresThePreviousVersion(t *testing.T) {
	for _, broken := range []string{"", "  \n", `{"projects": [`} {
		dir := t.TempDir()
		st, _ := Open(dir)
		st.PutProject(model.Project{ID: "p1", Name: "one"})
		_ = st.Flush()
		st.PutSession(model.Session{ID: "s1", ProjectID: "p1"})
		_ = st.Flush()
		_ = st.AppendItem("s1", &model.Item{ID: "a", Kind: "text"})
		if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		bus := ops.Default
		var got []ops.Event
		unsub := bus.Subscribe(func(e ops.Event) { got = append(got, e) })
		st2, err := Open(dir)
		unsub()
		if err != nil {
			t.Fatalf("%q: %v", broken, err)
		}
		if _, ok := st2.Project("p1"); !ok {
			t.Fatalf("%q: project not restored", broken)
		}
		if len(got) != 1 || got[0].Kind != "state.restored" || !got[0].Alert {
			t.Fatalf("%q: events %+v", broken, got)
		}
		aside, _ := filepath.Glob(filepath.Join(dir, "state.json.broken-*"))
		if len(aside) != 1 {
			t.Fatalf("%q: broken file not kept aside: %v", broken, aside)
		}
	}
}

func TestBrokenStateWithoutPreviousRefusesToStart(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	st.PutProject(model.Project{ID: "p1"})
	_ = st.Flush()
	_ = st.AppendItem("s1", &model.Item{ID: "a", Kind: "text"})
	_ = os.WriteFile(filepath.Join(dir, "state.json"), nil, 0o600)
	_ = os.Remove(filepath.Join(dir, "state.json.1"))
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "won't start") {
		t.Fatalf("started with an empty state.json and sessions on disk: %v", err)
	}
	// A missing one with sessions on disk too.
	_ = os.Remove(filepath.Join(dir, "state.json"))
	if _, err := Open(dir); err == nil {
		t.Fatal("started without state.json and sessions on disk")
	}
	// Garbage is never taken for a fresh start.
	dir2 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir2, "state.json"), []byte("garbage"), 0o600)
	if _, err := Open(dir2); err == nil {
		t.Fatal("started over an unreadable state.json")
	}
	// A new data directory, or an empty file and nothing else, is a start.
	if _, err := Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	dir3 := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir3, "state.json"), nil, 0o600)
	if _, err := Open(dir3); err != nil {
		t.Fatal(err)
	}
}

func TestFailedSaveIsRetried(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	var fail atomic.Bool
	fail.Store(true)
	writeState = func(path string, b []byte, perm os.FileMode) error {
		if fail.Load() {
			return errors.New("no space left on device")
		}
		return fsutil.WriteFileKeep(path, b, perm)
	}
	defer func() { writeState = fsutil.WriteFileKeep }()
	var events []string
	var mu sync.Mutex
	unsub := ops.Subscribe(func(e ops.Event) { mu.Lock(); events = append(events, e.Kind); mu.Unlock() })
	defer unsub()

	st.PutProject(model.Project{ID: "p1"})
	if err := st.Flush(); err == nil {
		t.Fatal("flush reported success")
	}
	if st.SaveError() == nil {
		t.Fatal("no save error")
	}
	if err := st.Flush(); err == nil {
		t.Fatal("the change was dropped after a failed write")
	}
	fail.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for st.SaveError() != nil {
		if time.Now().After(deadline) {
			t.Fatal("not retried")
		}
		time.Sleep(20 * time.Millisecond)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if !strings.Contains(string(b), `"p1"`) {
		t.Fatalf("state.json = %s", b)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(events, ",") != "state.save_failed,state.saved" {
		t.Fatalf("events %v", events)
	}
}

// Close saves what is pending, after a save under way, and then writes
// nothing more into the directory (tests remove it right after): no save
// is due or tried again, and timelines are left alone.
func TestCloseStopsWriting(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(dir)
	var writes atomic.Int32
	var fail atomic.Bool
	started, release := make(chan struct{}), make(chan struct{})
	writeState = func(path string, b []byte, perm os.FileMode) error {
		if writes.Add(1) == 1 {
			close(started)
			<-release
		}
		if fail.Load() {
			return errors.New("no space left on device")
		}
		return fsutil.WriteFileKeep(path, b, perm)
	}
	defer func() { writeState = fsutil.WriteFileKeep }()
	timerSet := func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.timer != nil
	}

	st.PutProject(model.Project{ID: "p1"})
	go st.Flush()
	<-started
	st.PutProject(model.Project{ID: "p2"})
	closed := make(chan error, 1)
	go func() { closed <- st.Close() }()
	select {
	case <-closed:
		t.Fatal("Close did not wait for the save under way")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir); err != nil {
		t.Fatal(err)
	} else if _, ok := again.Project("p2"); !ok {
		t.Error("Close didn't save the pending change")
	}

	n := writes.Load()
	st.PutProject(model.Project{ID: "p3"})
	if timerSet() {
		t.Error("a save is due after Close")
	}
	if err := st.Flush(); err == nil || writes.Load() != n {
		t.Errorf("Flush after Close: %v, %d writes", err, writes.Load()-n)
	}
	if err := st.AppendItem("s1", &model.Item{ID: "a", Kind: "text", Done: true}); err == nil {
		t.Error("a timeline was written to after Close")
	}
	if err := st.CompactItems("s1", nil); err == nil {
		t.Error("a timeline was rewritten after Close")
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions", "s1.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("timeline after Close: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Errorf("closing again: %v", err)
	}

	// A save that failed is not tried again once closed.
	st2, _ := Open(t.TempDir())
	fail.Store(true)
	st2.PutProject(model.Project{ID: "p1"})
	if err := st2.Flush(); err == nil {
		t.Fatal("the save didn't fail")
	}
	if err := st2.Close(); err == nil {
		t.Error("Close reported the pending change saved")
	}
	st2.mu.Lock()
	retry := st2.timer != nil
	st2.mu.Unlock()
	if retry {
		t.Error("a failed save is tried again after Close")
	}
}
