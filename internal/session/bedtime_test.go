package session

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/tattsun/collie/internal/model"
)

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func zoneNamed(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// at is a bedtime check: at UTC time `at`, bedtime is `in`, and (when in)
// began at from and ends at to (UTC).
type bedtimeCase struct {
	at       string
	in       bool
	from, to string
}

func checkBedtime(t *testing.T, b Bedtime, loc *time.Location, cases []bedtimeCase) {
	t.Helper()
	for _, c := range cases {
		at := utc(t, c.at)
		if got := b.At(at, loc); got != c.in {
			t.Errorf("%s–%s in %s, at %s (%s there): bedtime %v, want %v", b.Start, b.End, loc, c.at, at.In(loc).Format("15:04 MST"), got, c.in)
			continue
		}
		if !c.in {
			continue
		}
		from, to := b.Stretch(at, loc)
		if !from.Equal(utc(t, c.from)) || !to.Equal(utc(t, c.to)) {
			t.Errorf("%s–%s in %s, at %s: from %s to %s, want %s to %s", b.Start, b.End, loc, c.at,
				from.UTC().Format("2006-01-02 15:04"), to.UTC().Format("2006-01-02 15:04"), c.from, c.to)
		}
	}
}

func TestBedtimeAcrossMidnight(t *testing.T) {
	tokyo := zoneNamed(t, "Asia/Tokyo") // UTC+9, no daylight saving
	b := Bedtime{On: true, Start: "23:00", End: "06:00"}
	// The night of 17 to 18 December: 23:00 JST is 14:00 UTC, 06:00 JST 21:00 UTC.
	night := func(at string, in bool) bedtimeCase {
		return bedtimeCase{at, in, "2026-12-17 14:00", "2026-12-17 21:00"}
	}
	checkBedtime(t, b, tokyo, []bedtimeCase{
		night("2026-12-17 13:59", false), // 22:59
		night("2026-12-17 14:00", true),  // 23:00
		night("2026-12-17 15:00", true),  // midnight
		night("2026-12-17 18:30", true),  // 03:30
		night("2026-12-17 20:59", true),  // 05:59
		night("2026-12-17 21:00", false), // 06:00
		night("2026-12-18 03:00", false), // noon
	})

	// Within one day.
	nap := Bedtime{On: true, Start: "13:00", End: "14:00"}
	checkBedtime(t, nap, tokyo, []bedtimeCase{
		{"2026-12-17 03:59", false, "", ""},
		{"2026-12-17 04:00", true, "2026-12-17 04:00", "2026-12-17 05:00"},
		{"2026-12-17 04:59", true, "2026-12-17 04:00", "2026-12-17 05:00"},
		{"2026-12-17 05:00", false, "", ""},
	})

	// Off, or times that make no stretch: never.
	for _, x := range []Bedtime{{Start: "23:00", End: "06:00"}, {On: true, Start: "23:00", End: "23:00"}, {On: true, Start: "", End: "06:00"}} {
		if x.At(utc(t, "2026-12-17 15:00"), tokyo) {
			t.Errorf("%+v: bedtime", x)
		}
	}
}

func TestBedtimeTimeZones(t *testing.T) {
	b := Bedtime{On: true, Start: "23:00", End: "06:00"}
	// 15:00 UTC is midnight in Tokyo, 04:00 in Auckland (UTC+13 in
	// December), 15:00 in London, 10:00 in New York and 07:00 in Los Angeles.
	at := utc(t, "2026-12-17 15:00")
	for zone, want := range map[string]bool{"Asia/Tokyo": true, "Pacific/Auckland": true, "Europe/London": false, "America/New_York": false, "America/Los_Angeles": false} {
		if got := b.At(at, zoneNamed(t, zone)); got != want {
			t.Errorf("%s: bedtime %v, want %v", zone, got, want)
		}
	}
	// 07:00 UTC: 23:00 the evening before in Los Angeles, 20:00 in Auckland.
	at = utc(t, "2026-12-17 07:00")
	if b.At(at, zoneNamed(t, "Pacific/Auckland")) || !b.At(at, zoneNamed(t, "America/Los_Angeles")) {
		t.Error("07:00 UTC: Los Angeles' bedtime and not Auckland's")
	}
	// Half-hour zones read the clock there too: 23:30 in India is 18:00 UTC.
	india := zoneNamed(t, "Asia/Kolkata")
	checkBedtime(t, b, india, []bedtimeCase{
		{"2026-12-17 17:29", false, "", ""},
		{"2026-12-17 17:30", true, "2026-12-17 17:30", "2026-12-18 00:30"},
	})
}

func TestBedtimeDaylightSaving(t *testing.T) {
	ny := zoneNamed(t, "America/New_York")
	b := Bedtime{On: true, Start: "23:00", End: "06:00"}
	// 8 March 2026, 02:00 EST: clocks go forward to 03:00 EDT. The night is
	// an hour shorter: 23:00 EST (04:00 UTC) to 06:00 EDT (10:00 UTC).
	spring := func(at string, in bool) bedtimeCase {
		return bedtimeCase{at, in, "2026-03-08 04:00", "2026-03-08 10:00"}
	}
	checkBedtime(t, b, ny, []bedtimeCase{
		spring("2026-03-08 03:59", false),
		spring("2026-03-08 04:00", true),
		spring("2026-03-08 06:59", true), // 01:59 EST
		spring("2026-03-08 07:00", true), // 03:00 EDT
		spring("2026-03-08 09:59", true),
		spring("2026-03-08 10:00", false), // 06:00 EDT
	})
	// 1 November 2026, 02:00 EDT: back to 01:00 EST. An hour longer:
	// 23:00 EDT (03:00 UTC) to 06:00 EST (11:00 UTC).
	fall := func(at string, in bool) bedtimeCase {
		return bedtimeCase{at, in, "2026-11-01 03:00", "2026-11-01 11:00"}
	}
	checkBedtime(t, b, ny, []bedtimeCase{
		fall("2026-11-01 02:59", false),
		fall("2026-11-01 03:00", true),
		fall("2026-11-01 05:30", true), // 01:30 EDT
		fall("2026-11-01 06:30", true), // 01:30 EST
		fall("2026-11-01 10:59", true),
		fall("2026-11-01 11:00", false), // 06:00 EST (10:00 UTC was 05:00 EST)
	})

	// An end in the skipped hour: bedtime ends when the clock jumps past it.
	short := Bedtime{On: true, Start: "01:30", End: "02:30"}
	checkBedtime(t, short, ny, []bedtimeCase{
		{"2026-03-08 06:30", true, "2026-03-08 06:30", "2026-03-08 07:00"}, // 01:30 EST to 03:00 EDT
		{"2026-03-08 07:00", false, "", ""},
	})
	// One wholly in the skipped hour doesn't come that night.
	gone := Bedtime{On: true, Start: "02:00", End: "03:00"}
	for at := utc(t, "2026-03-08 06:00"); at.Before(utc(t, "2026-03-08 09:00")); at = at.Add(time.Minute) {
		if gone.At(at, ny) {
			t.Fatalf("02:00–03:00 on the night the clock skips it: bedtime at %s", at.In(ny))
		}
	}
	// One in the repeated hour comes twice, as the clock shows it twice.
	twice := Bedtime{On: true, Start: "01:00", End: "01:30"}
	checkBedtime(t, twice, ny, []bedtimeCase{
		{"2026-11-01 05:10", true, "2026-11-01 05:00", "2026-11-01 05:30"}, // EDT
		{"2026-11-01 05:45", false, "", ""},
		{"2026-11-01 06:10", true, "2026-11-01 06:00", "2026-11-01 06:30"}, // EST
	})

	// London: 29 March 2026, 01:00 GMT to 02:00 BST.
	checkBedtime(t, b, zoneNamed(t, "Europe/London"), []bedtimeCase{
		{"2026-03-28 22:59", false, "", ""},
		{"2026-03-29 00:30", true, "2026-03-28 23:00", "2026-03-29 05:00"},
		{"2026-03-29 05:00", false, "", ""},
	})
}

func TestBedtimePrefs(t *testing.T) {
	m, _ := newTestManager(t)
	tokyo := zoneNamed(t, "Asia/Tokyo")
	night := time.Date(2026, 12, 18, 1, 0, 0, 0, tokyo)
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("Asia/Tokyo")}); err != nil {
		t.Fatal(err)
	}
	if m.InBedtime("alice", night) {
		t.Fatal("bedtime before it was turned on")
	}

	// Turned on without times: 23:00 to 06:00.
	p, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{On: ptr(true)}})
	if err != nil {
		t.Fatal(err)
	}
	if b := p.Bedtime; b == nil || !b.On || b.Start != "23:00" || b.End != "06:00" {
		t.Fatalf("bedtime %+v", p.Bedtime)
	}
	if !m.InBedtime("alice", night) || m.InBedtime("bob", night) {
		t.Fatal("alice's bedtime is hers")
	}
	in, from, to := m.BedtimeNow("alice", night)
	if !in || !from.Equal(time.Date(2026, 12, 17, 23, 0, 0, 0, tokyo)) || !to.Equal(time.Date(2026, 12, 18, 6, 0, 0, 0, tokyo)) {
		t.Fatalf("BedtimeNow: %v %s %s", in, from, to)
	}
	// It follows the time zone the user's browser last told.
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("Europe/Paris")}); err != nil {
		t.Fatal(err)
	}
	if m.InBedtime("alice", night) { // 17:00 in Paris
		t.Fatal("bedtime read in Tokyo after the browser said Paris")
	}
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("Asia/Tokyo")}); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []BedtimePatch{
		{Start: ptr("06:00")}, // same as the end
		{Start: ptr("24:00")},
		{End: ptr("6")},
		{End: ptr("06:0")},
		{Start: ptr("ab:cd")},
		{Start: ptr("")},
	} {
		if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &bad}); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	p, err = m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{Start: ptr("0:30"), End: ptr(" 7:00 ")}})
	if err != nil || p.Bedtime.Start != "00:30" || p.Bedtime.End != "07:00" || !p.Bedtime.On {
		t.Fatalf("times: %+v %v", p.Bedtime, err)
	}
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{Start: ptr("23:00"), End: ptr("06:00")}}); err != nil {
		t.Fatal(err)
	}
}

// "Not tonight" lasts until this night's bedtime ends, on every device:
// the server keeps it.
func TestBedtimeNotTonight(t *testing.T) {
	m, _ := newTestManager(t)
	tokyo := zoneNamed(t, "Asia/Tokyo")
	if _, err := m.PatchSessionPrefs("alice", SessionPrefsPatch{TimeZone: ptr("Asia/Tokyo"), Bedtime: &BedtimePatch{On: ptr(true)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SkipBedtime("alice", time.Date(2026, 12, 17, 22, 0, 0, 0, tokyo)); !errors.Is(err, ErrNotBedtime) {
		t.Fatalf("Not tonight at 22:00: %v", err)
	}
	c := NewClient("alice", "", func() {})
	m.hub.Add(c)
	defer m.hub.Remove(c)
	p, err := m.SkipBedtime("alice", time.Date(2026, 12, 18, 1, 15, 0, 0, tokyo))
	if err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 12, 18, 6, 0, 0, 0, tokyo).UnixMilli()
	if p.Bedtime.SkipUntil != end || m.SessionPrefs("alice").Bedtime.SkipUntil != end {
		t.Fatalf("skip until %d, want %d (06:00)", p.Bedtime.SkipUntil, end)
	}
	if !sentPrefs(c, end) {
		t.Fatal("alice's other pages weren't told")
	}
	// Notifications stay held all the same.
	if !m.InBedtime("alice", time.Date(2026, 12, 18, 5, 59, 0, 0, tokyo)) {
		t.Fatal("Not tonight ended bedtime")
	}
	// The next night asks again: SkipUntil is behind it.
	if next := time.Date(2026, 12, 18, 23, 0, 0, 0, tokyo); next.UnixMilli() <= m.SessionPrefs("alice").Bedtime.SkipUntil {
		t.Fatal("the next night is skipped too")
	}
	// Changing the times, or turning it off and on, asks again.
	if p, _ := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{End: ptr("07:00")}}); p.Bedtime.SkipUntil != 0 {
		t.Fatal("new times kept Not tonight")
	}
	_, _ = m.SkipBedtime("alice", time.Date(2026, 12, 18, 1, 15, 0, 0, tokyo))
	if p, _ := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{On: ptr(true)}}); p.Bedtime.SkipUntil == 0 {
		t.Fatal("a patch that changed nothing dropped Not tonight")
	}
	if p, _ := m.PatchSessionPrefs("alice", SessionPrefsPatch{Bedtime: &BedtimePatch{On: ptr(false)}}); p.Bedtime.SkipUntil != 0 || p.Bedtime.On {
		t.Fatalf("turned off: %+v", p.Bedtime)
	}
	if _, err := m.SkipBedtime("alice", time.Date(2026, 12, 18, 1, 15, 0, 0, tokyo)); !errors.Is(err, ErrNotBedtime) {
		t.Fatalf("Not tonight with bedtime off: %v", err)
	}
}

// sentPrefs reports whether c was sent preferences that skip bedtime until skip.
func sentPrefs(c *Client, skip int64) bool {
	for {
		select {
		case msg := <-c.Send:
			var v struct {
				T     string       `json:"t"`
				Prefs SessionPrefs `json:"prefs"`
			}
			if json.Unmarshal(msg, &v) == nil && v.T == "sessionPrefs" && v.Prefs.Bedtime != nil && v.Prefs.Bedtime.SkipUntil == skip {
				return true
			}
		default:
			return false
		}
	}
}

func TestNeedsYou(t *testing.T) {
	for _, c := range []struct {
		s    model.Session
		want bool
	}{
		{model.Session{Owner: "alice", Status: model.StatusWaiting}, true},
		{model.Session{Owner: "alice", Status: model.StatusIdle, Unread: true}, true},
		{model.Session{Owner: "alice", Status: model.StatusError, Unread: true}, true},
		{model.Session{Owner: "alice", Status: model.StatusIdle}, false},
		// What their Home tells them doesn't, but for a failure.
		{model.Session{Owner: "alice", Status: model.StatusIdle, Unread: true, HomeTells: true}, false},
		{model.Session{Owner: "alice", Status: model.StatusStopped, Unread: true, HomeTells: true}, false},
		{model.Session{Owner: "alice", Status: model.StatusRunning, Unread: true, HomeTells: true}, false},
		{model.Session{Owner: "alice", Status: model.StatusIdle, Unread: true, HomeTells: true, Failed: "error"}, true},
		{model.Session{Owner: "alice", Status: model.StatusError, Unread: true, HomeTells: true}, true},
		{model.Session{Owner: "alice", Status: model.StatusError, HomeTells: true}, false},
		{model.Session{Owner: "alice", Status: model.StatusRunning}, false},
		{model.Session{Owner: "alice", Status: model.StatusWaiting, Archived: true}, false},
		{model.Session{Owner: "bob", Status: model.StatusWaiting}, false},
	} {
		if got := NeedsYou(c.s, "alice"); got != c.want {
			t.Errorf("%+v: %v", c.s, got)
		}
	}
}
