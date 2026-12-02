package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiskWatchLevels(t *testing.T) {
	b := NewBus()
	b.SetLog(nil)
	var got []string
	b.Subscribe(func(e Event) {
		a := "-"
		if e.Alert {
			a = "alert"
		}
		got = append(got, e.Kind+":"+a)
	})
	used := uint64(50)
	w := &DiskWatch{Paths: []string{"/data", "/projects", "/missing"}, Bus: b}
	w.statfs = func(p string) (fsStat, error) {
		if p == "/missing" {
			return fsStat{}, errors.New("no such file")
		}
		// Both paths on one file system of 100 bytes.
		return fsStat{dev: 1, total: 100, free: 100 - used, avail: 100 - used}, nil
	}
	check := func(u uint64, want string) {
		t.Helper()
		used = u
		w.Check()
		if lvl := w.Level(); lvl != want {
			t.Fatalf("at %d%%: level %s, want %s", u, lvl, want)
		}
	}
	check(50, DiskOK)
	if l := w.Last(); len(l) != 2 || len(l[0].Paths) != 2 || l[1].Error == "" {
		t.Fatalf("usage %+v", l)
	}
	check(86, DiskWarn)
	check(84, DiskWarn) // within the slack
	check(96, DiskFull)
	if err := w.FullErr(); err == nil || !strings.Contains(err.Error(), "96% used at /data") {
		t.Fatalf("FullErr %v", err)
	}
	check(94, DiskFull)
	check(90, DiskWarn)
	if w.FullErr() != nil {
		t.Fatal("still full")
	}
	check(70, DiskOK)
	want := "disk.warn:alert,disk.full:alert,disk.warn:-,disk.ok:-"
	if strings.Join(got, ",") != want {
		t.Fatalf("events %v, want %s", got, want)
	}
	var nilWatch *DiskWatch
	if nilWatch.FullErr() != nil {
		t.Fatal("nil watch full")
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[uint64]string{999: "999 B", 1500: "1.5 kB", 2_500_000_000: "2.5 GB"} {
		if got := FormatBytes(n); got != want {
			t.Errorf("%d: %s, want %s", n, got, want)
		}
	}
}

func TestSizerCountsHardLinksOnce(t *testing.T) {
	dir := t.TempDir()
	big := make([]byte, 64<<10)
	if err := os.WriteFile(filepath.Join(dir, "a"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink("/", filepath.Join(dir, "root"))
	var s Sizer
	n := s.Size(dir)
	if n < 64<<10 || n >= 2*(64<<10) {
		t.Fatalf("size %d", n)
	}
	if s.Size(filepath.Join(dir, "missing")) != 0 || len(s.Partial) != 0 {
		t.Fatalf("missing: partial %v", s.Partial)
	}
}
