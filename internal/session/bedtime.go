package session

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/model"
)

// Bedtime mode: every night, between two times the user chose, Collie asks
// them whether to go on each time they open it (the web app does), and
// sends them no notifications (the server holds every push back, see
// server.bedtimeHold). Nothing else changes: agents, schedules and Home
// keep working, approvals and questions wait for them, and the pages show
// what needs them as always.
//
// The times are read on the user's clock, in the time zone of their
// browser as it last told (SessionPrefs.TimeZone; else as for schedules,
// see defaultTZ): bedtime is whenever that clock shows a time from Start
// up to End, so it follows a user who travels, and a night with a
// daylight saving change is an hour shorter or longer.

// Bedtime is a user's bedtime mode, kept with their preferences.
type Bedtime struct {
	On bool `json:"on"`
	// Start and End are times of day, "23:00" and "06:00": bedtime is
	// from Start up to End, across midnight when End comes first.
	Start string `json:"start"`
	End   string `json:"end"`
	// SkipUntil: the user pressed "Not tonight": Collie doesn't ask them
	// again until then (unix ms: the end of that night's bedtime).
	// Notifications stay held all the same.
	SkipUntil int64 `json:"skipUntil,omitempty"`
}

// BedtimePatch turns bedtime mode on or off, and sets its times when
// given.
type BedtimePatch struct {
	On    *bool   `json:"on"`
	Start *string `json:"start"`
	End   *string `json:"end"`
}

// The times bedtime mode starts with.
const (
	DefaultBedtimeStart = "23:00"
	DefaultBedtimeEnd   = "06:00"
)

var (
	errBedtimeTimes = errors.New("bedtime needs a start and an end that differ")
	// ErrNotBedtime: "Not tonight" outside bedtime.
	ErrNotBedtime = errors.New("it isn't bedtime now")
)

// clockMinutes reads "HH:MM" (24-hour) as minutes after midnight.
func clockMinutes(s string) (int, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || len(h) > 2 || len(m) != 2 || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("%q is not a time of day (HH:MM)", s)
	}
	return hh*60 + mm, nil
}

// span is bedtime's start and end in minutes after midnight.
func (b Bedtime) span() (from, to int, ok bool) {
	from, err1 := clockMinutes(b.Start)
	to, err2 := clockMinutes(b.End)
	return from, to, err1 == nil && err2 == nil && from != to
}

// At reports whether t is in bedtime on a clock in loc.
func (b Bedtime) At(t time.Time, loc *time.Location) bool {
	from, to, ok := b.span()
	if !b.On || !ok {
		return false
	}
	lt := t.In(loc)
	m := lt.Hour()*60 + lt.Minute()
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// Stretch is, for a t in bedtime, the minute that bedtime began and the
// one it ends at (the first that isn't bedtime). They are found minute by
// minute, so that a daylight saving change, which skips or repeats an
// hour of the clock, ends it when the clock says so.
func (b Bedtime) Stretch(t time.Time, loc *time.Location) (from, to time.Time) {
	from = t.Truncate(time.Minute)
	for i := 0; i < 26*60 && b.At(from.Add(-time.Minute), loc); i++ {
		from = from.Add(-time.Minute)
	}
	to = t.Truncate(time.Minute)
	for i := 0; i < 26*60 && b.At(to, loc); i++ {
		to = to.Add(time.Minute)
	}
	return from, to
}

// zones keeps the time zones loaded (time.LoadLocation reads them each time).
var zones sync.Map // name -> *time.Location

func zone(name string) *time.Location {
	if v, ok := zones.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	zones.Store(name, loc)
	return loc
}

// BedtimeZone is the time zone the user's bedtime is read in.
func (m *Manager) BedtimeZone(uid string) *time.Location {
	return zone(m.defaultTZ(uid))
}

// BedtimeNow reports whether it is the user's bedtime at t, and if so,
// when this night's bedtime began and when it ends.
func (m *Manager) BedtimeNow(uid string, t time.Time) (in bool, from, to time.Time) {
	b := m.SessionPrefs(uid).Bedtime
	if b == nil || !b.On {
		return false, time.Time{}, time.Time{}
	}
	loc := m.BedtimeZone(uid)
	if !b.At(t, loc) {
		return false, time.Time{}, time.Time{}
	}
	from, to = b.Stretch(t, loc)
	return true, from, to
}

// InBedtime reports whether it is the user's bedtime at t: no
// notifications go to them.
func (m *Manager) InBedtime(uid string, t time.Time) bool {
	b := m.SessionPrefs(uid).Bedtime
	return b != nil && b.On && b.At(t, m.BedtimeZone(uid))
}

// SkipBedtime is "Not tonight": Collie doesn't ask the user whether to go
// on again until this night's bedtime ends, on any of their devices.
func (m *Manager) SkipBedtime(uid string, t time.Time) (SessionPrefs, error) {
	in, _, to := m.BedtimeNow(uid, t)
	if !in {
		return SessionPrefs{}, ErrNotBedtime
	}
	return m.changePrefs(uid, func(p *SessionPrefs) error {
		if p.Bedtime == nil {
			return ErrNotBedtime
		}
		p.Bedtime.SkipUntil = to.UnixMilli()
		return nil
	})
}

// patchBedtime applies req to the user's bedtime mode. A change of its
// times, or turning it off, also ends a "Not tonight".
func patchBedtime(cur *Bedtime, req BedtimePatch) (*Bedtime, error) {
	b := Bedtime{Start: DefaultBedtimeStart, End: DefaultBedtimeEnd}
	if cur != nil {
		b = *cur
	}
	was := b
	if req.On != nil {
		b.On = *req.On
	}
	if req.Start != nil {
		b.Start = strings.TrimSpace(*req.Start)
	}
	if req.End != nil {
		b.End = strings.TrimSpace(*req.End)
	}
	for _, s := range []string{b.Start, b.End} {
		if _, err := clockMinutes(s); err != nil {
			return nil, err
		}
	}
	if _, _, ok := b.span(); !ok {
		return nil, errBedtimeTimes
	}
	// Kept as the web app's time inputs give them ("6:00" as "06:00").
	from, _ := clockMinutes(b.Start)
	to, _ := clockMinutes(b.End)
	b.Start, b.End = fmt.Sprintf("%02d:%02d", from/60, from%60), fmt.Sprintf("%02d:%02d", to/60, to%60)
	if b.On != was.On || b.Start != was.Start || b.End != was.End {
		b.SkipUntil = 0
	}
	return &b, nil
}

// NeedsYou is whether a session, as uid sees it (model.Session.ForUser),
// is one the web app counts in its title (wantsMe in web/src/attention.ts):
// the user's own, not archived, and waiting on them or not seen since it
// last finished a turn, started waiting or stopped with an error. Not when
// the user's Home tells them that news (HomeTells), unless it is a failure:
// the web app lists those under "Needs you" either way.
func NeedsYou(s model.Session, uid string) bool {
	if (s.Owner != "" && s.Owner != uid) || s.Archived {
		return false
	}
	// (Failed is how the last turn ended, and cleared when the next starts.)
	return s.Status == model.StatusWaiting ||
		s.Unread && (!s.HomeTells || s.Failed != "" || s.Status == model.StatusError)
}
