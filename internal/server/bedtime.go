package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
)

// Bedtime mode (session/bedtime.go): during a user's bedtime no push goes
// to them, of any kind. Every push passes push.Service.Send, so the check
// sits there (bedtimeHold), after whatever else decided when a push goes
// out (held while the user is at Collie elsewhere, a question waiting for
// Home first, …). Pushes of another server's sessions go out here too (a
// build passes them on to NotifySession and the like), so the same holds
// for them.
//
// What is held is dropped: the pages show it when the user is back
// (Needs you, the banner, the activity). Two things make up for it when
// bedtime ends: one push saying how many sessions need the user, if one
// did in the night; and the pushes about their account's security
// (push.Message.Keep), which no page tells of by itself.

// bedtimeTick is how often the server looks for bedtimes that ended.
const bedtimeTick = 30 * time.Second

// maxKept bounds the pushes kept for one user until their bedtime ends.
const maxKept = 20

type keptPush struct {
	sub push.Subscription
	msg push.Message
	at  time.Time
}

type bedtimes struct {
	// clock is unix ns standing in for time.Now (tests; 0: the real time).
	clock atomic.Int64

	mu sync.Mutex
	// from is, for each user whose bedtime the last tick saw, when that
	// bedtime began.
	from map[string]time.Time
	kept map[string][]keptPush
}

func (b *bedtimes) now() time.Time {
	if ns := b.clock.Load(); ns != 0 {
		return time.Unix(0, ns)
	}
	return time.Now()
}

// bedtimeHold is the push service's hold (push.Service.SetHold): true for
// every push to a user during their bedtime.
func (s *Server) bedtimeHold(sub push.Subscription, m push.Message) bool {
	now := s.bed.now()
	if !s.m.InBedtime(sub.UserID, now) {
		return false
	}
	if m.Keep {
		s.bed.keep(sub, m, now)
	}
	return true
}

func (b *bedtimes) keep(sub push.Subscription, m push.Message, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.kept == nil {
		b.kept = map[string][]keptPush{}
	}
	list := b.kept[sub.UserID]
	for i, k := range list {
		if k.sub.ID == sub.ID && k.msg.Topic != "" && k.msg.Topic == m.Topic {
			list = append(list[:i:i], list[i+1:]...) // the newer replaces it, as Topic does
			break
		}
	}
	list = append(list, keptPush{sub, m, at})
	if len(list) > maxKept {
		list = list[len(list)-maxKept:]
	}
	b.kept[sub.UserID] = list
}

func (b *bedtimes) takeKept(uid string) []keptPush {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.kept[uid]
	delete(b.kept, uid)
	return list
}

// watchBedtimes looks for bedtimes that ended, from now on.
func (s *Server) watchBedtimes() {
	if s.opt.Push == nil {
		return
	}
	s.opt.Push.SetHold(s.bedtimeHold)
	go func() {
		for range time.Tick(bedtimeTick) {
			s.checkBedtimes(s.bed.now())
		}
	}()
}

// checkBedtimes notes whose bedtime it is at now, and ends the bedtimes
// that were on at the last look and aren't any more (also when it was
// turned off meanwhile).
func (s *Server) checkBedtimes(now time.Time) {
	var ended []auth.User
	var began []time.Time
	for _, u := range s.users.Users() {
		in, from, _ := s.m.BedtimeNow(u.ID, now)
		s.bed.mu.Lock()
		if s.bed.from == nil {
			s.bed.from = map[string]time.Time{}
		}
		was, seen := s.bed.from[u.ID]
		switch {
		case in && (!seen || !was.Equal(from)):
			s.bed.from[u.ID] = from
			if seen { // a new stretch straight after the last (the clock went back)
				ended, began = append(ended, u), append(began, was)
			}
		case !in && seen:
			delete(s.bed.from, u.ID)
			ended, began = append(ended, u), append(began, was)
		}
		s.bed.mu.Unlock()
	}
	for i, u := range ended {
		s.bedtimeEnded(u, began[i])
	}
}

// bedtimeEnded sends the user what bedtime kept for them, and one push
// saying how many sessions need them, if any came to (or still) need them
// since bedtime began.
func (s *Server) bedtimeEnded(u auth.User, from time.Time) {
	ps := s.opt.Push
	kept := s.bed.takeKept(u.ID)
	if ps == nil || u.Disabled {
		return
	}
	now := s.bed.now()
	for _, k := range kept {
		if now.Sub(k.at) >= k.msg.TTL {
			continue // no longer news (as the push service would drop it)
		}
		if _, ok := ps.Get(k.sub.UserID, k.sub.Endpoint); !ok {
			continue // turned off on that device meanwhile
		}
		if k.sub.Session != "" && !s.opt.NoAuth && !s.users.SessionValid(k.sub.Session) {
			continue
		}
		go func(k keptPush) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if err := ps.Send(ctx, k.sub, k.msg); err != nil && !errors.Is(err, push.ErrGone) {
				log.Printf("web push: %v", err)
			}
		}(k)
	}
	n := s.needYou(u.ID, from)
	if n == 0 {
		return
	}
	s.pushAway(u, push.Message{TTL: 12 * time.Hour, Urgency: "normal", Topic: "bedtime"}, func(lang string) []byte {
		return mustJSON(pushPayload{Status: "bedtime", N: n, Lang: lang})
	})
}

// needYou is how many sessions need the user (as Needs you lists them,
// those of other servers too), if one came to need them since from; else
// 0. One that needed them before bedtime and still does isn't news.
func (s *Server) needYou(uid string, from time.Time) int {
	n, fresh := 0, false
	for _, x := range s.m.ClientSessions(uid) {
		if session.NeedsYou(x, uid) {
			n++
			fresh = fresh || x.UnreadAt >= from.UnixMilli()
		}
	}
	if !fresh {
		return 0
	}
	return n
}

// skipBedtime is "Not tonight": Collie doesn't ask again until this
// night's bedtime ends, on any of the user's devices.
func (s *Server) skipBedtime(w http.ResponseWriter, r *http.Request) {
	p, err := s.m.SkipBedtime(current(r).ID, s.bed.now())
	if errors.Is(err, session.ErrNotBedtime) {
		httpError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, p)
}
