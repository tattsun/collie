package server

import (
	"regexp"
	"strings"
	"time"

	"github.com/tattsun/collie/internal/push"
)

// Notice is news of another build's own (app.Parts.Notify) for one user:
// a Web Push notification on their devices, and a "notice" message to
// the pages they have open, where the build's code shows it (see
// web/src/modules.ts). What it says is the build's: unlike Collie's own
// pushes, it may carry any text.
type Notice struct {
	// Text is the title and the body in a language ("en" or "ja").
	Text func(lang string) (title, body string)
	// URL is the page of Collie's UI a tap opens ("/#/…"; anything else
	// opens the start page).
	URL string
	// Tag: a newer notice with the same tag replaces an older one not yet
	// seen (letters, digits, - and _; at most 24).
	Tag string
	// Urgent notices are pushed at high urgency.
	Urgent bool
}

var noticeTagRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)

// noticeLangs are the languages a notice's text is asked in for pages.
var noticeLangs = []string{"en", "ja"}

// Notify tells user uid a Notice: pushed to each of their browsers where
// Collie isn't open in front of them, also while they use Collie on
// another device (a page doesn't show this news by itself), and sent to
// the pages they have open.
func (s *Server) Notify(uid string, n Notice) {
	u, found := s.users.User(uid)
	if !found || u.Disabled || n.Text == nil {
		return
	}
	url := n.URL
	if !strings.HasPrefix(url, "/#/") || strings.ContainsAny(url, "\r\n") || len(url) > 300 {
		url = "/"
	}
	tag := n.Tag
	if !noticeTagRe.MatchString(tag) {
		tag = ""
	}
	text := func(lang string) (string, string) {
		t, b := n.Text(lang)
		return clipRunes(t, 120), clipRunes(b, 300)
	}
	texts := map[string]map[string]string{}
	for _, l := range noticeLangs {
		t, b := text(l)
		texts[l] = map[string]string{"title": t, "body": b}
	}
	s.m.Hub().BroadcastWhere(map[string]any{"t": "notice", "texts": texts, "url": url, "tag": tag},
		func(id string) bool { return id == uid })
	msg := push.Message{TTL: 24 * time.Hour, Urgency: "normal"}
	if n.Urgent {
		msg.Urgency = "high"
	}
	if tag != "" {
		msg.Topic = "notice-" + tag
	}
	s.pushTo(u, msg, func(lang string) []byte {
		t, b := text(lang)
		return mustJSON(pushPayload{Status: "notice", Title: t, Body: b, URL: url, Tag: tag, Lang: lang})
	})
}
