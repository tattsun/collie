package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/store"
)

func TestReactionsWhoCanDoWhat(t *testing.T) {
	m := commentFixture(t)

	// Anyone who sees the session reacts, the owner too; others don't see it.
	res, err := m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "👍", On: true})
	if err != nil || res.Item != "x-1" || len(res.Reactions) != 1 {
		t.Fatalf("carol reacts: %+v %v", res, err)
	}
	res, _ = m.React(bob, "s", ReactReq{Item: "x-1", Emoji: "👍", On: true})
	res, _ = m.React(bob, "s", ReactReq{Item: "x-1", Emoji: "🎉", On: true})
	want := []model.Reaction{{Emoji: "👍", By: []string{"carol", "bob"}}, {Emoji: "🎉", By: []string{"bob"}}}
	if !equalReactions(res.Reactions, want) {
		t.Errorf("reactions: %+v", res.Reactions)
	}
	if _, err := m.React(dave, "s", ReactReq{Item: "x-1", Emoji: "👍", On: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("dave reacts: %v", err)
	}

	// Doing it twice changes nothing; taking it back takes only one's own.
	res, _ = m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "👍", On: true})
	if !equalReactions(res.Reactions, want) {
		t.Errorf("after reacting twice: %+v", res.Reactions)
	}
	_, _ = m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "🎉"}) // not hers
	res, _ = m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "👍"})
	want = []model.Reaction{{Emoji: "👍", By: []string{"bob"}}, {Emoji: "🎉", By: []string{"bob"}}}
	if !equalReactions(res.Reactions, want) {
		t.Errorf("after carol took hers back: %+v", res.Reactions)
	}
	res, _ = m.React(bob, "s", ReactReq{Item: "x-1", Emoji: "👍"})
	if !equalReactions(res.Reactions, want[1:]) {
		t.Errorf("an emoji nobody reacts with stays: %+v", res.Reactions)
	}

	// The items comments go on, and comments.
	for item, want := range map[string]error{"tool-1": errReactKind, "x-2": errReactKind, "nope": ErrNotFound} {
		if _, err := m.React(carol, "s", ReactReq{Item: item, Emoji: "👍", On: true}); !errors.Is(err, want) {
			t.Errorf("a reaction to %s: %v", item, err)
		}
	}
	th, _ := m.AddComment(carol, "s", CommentReq{Item: "m-1", Text: "B, please"})
	cid := th.Comments[0].ID
	res, err = m.React(alice, "s", ReactReq{Comment: cid, Emoji: "❤️", On: true})
	if err != nil || res.Thread == nil || !equalReactions(res.Thread.Comments[0].Reactions, []model.Reaction{{Emoji: "❤️", By: []string{"alice"}}}) {
		t.Fatalf("a reaction to a comment: %+v %v", res, err)
	}
	if list, _ := m.Threads(carol, "s"); list[0].UpdatedAt != th.UpdatedAt {
		t.Error("a reaction moved its thread up")
	}
	if _, err := m.React(alice, "s", ReactReq{Comment: "c-nope", Emoji: "👍", On: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a reaction to a missing comment: %v", err)
	}
	for _, req := range []ReactReq{{Emoji: "👍", On: true}, {Item: "x-1", Comment: cid, Emoji: "👍", On: true}} {
		if _, err := m.React(alice, "s", req); !errors.Is(err, errReactTarget) {
			t.Errorf("%+v: %v", req, err)
		}
	}

	// Emoji only, and only so many different ones.
	for _, e := range []string{"", "ok", "👍 nice", "<b>", strings.Repeat("👍", 11), "\u200d", "1", strings.Repeat("🎉", 9), "👍🎉", "🇯🇵🇺🇸", "1️⃣2️⃣", "a\u20e3"} {
		if _, err := m.React(alice, "s", ReactReq{Item: "x-1", Emoji: e, On: true}); !errors.Is(err, errNotEmoji) {
			t.Errorf("emoji %q: %v", e, err)
		}
	}
	emoji := []string{"👍", "❤️", "😂", "🎉", "👀", "🙏", "✅", "🔥", "👍🏽", "👨‍👩‍👧", "🇯🇵", "1️⃣", "©️", "⭐", "🚀", "💯", "🤔", "😅", "🙌", "🏳️‍🌈"}
	for _, e := range emoji {
		if _, err := m.React(alice, "s", ReactReq{Item: "u-1", Emoji: e, On: true}); err != nil {
			t.Errorf("emoji %q: %v", e, err)
		}
	}
	if _, err := m.React(bob, "s", ReactReq{Item: "u-1", Emoji: "🦊", On: true}); !errors.Is(err, errTooManyReactions) {
		t.Errorf("a 21st emoji: %v", err)
	}
	if _, err := m.React(bob, "s", ReactReq{Item: "u-1", Emoji: "👀", On: true}); err != nil {
		t.Errorf("joining one of 20: %v", err)
	}
}

// Reactions never reach the agent: its items don't carry them, and nothing
// in what it is sent mentions them.
func TestReactionsStayOffTheTimeline(t *testing.T) {
	m := commentFixture(t)
	_, _ = m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "👍", On: true})
	r, _ := m.runtime("s")
	b, err := os.ReadFile(filepath.Join(m.st.Dir(), "sessions", "s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "👍") {
		t.Error("the reaction is in the timeline")
	}
	if it := item(r, "x-1"); it == nil || strings.Contains(it.Text, "👍") {
		t.Errorf("the item: %+v", it)
	}
}

func TestReactionsKept(t *testing.T) {
	m := commentFixture(t)
	for i := 0; i < 100; i++ {
		_, _ = m.React(carol, "s", ReactReq{Item: "x-1", Emoji: "👍", On: i%2 == 0})
	}
	_, _ = m.React(bob, "s", ReactReq{Item: "x-1", Emoji: "🎉", On: true})
	_, _ = m.React(bob, "s", ReactReq{Item: "m-1", Emoji: "👀", On: true})
	_, _ = m.React(bob, "s", ReactReq{Item: "m-1", Emoji: "👀"})
	th, _ := m.AddComment(carol, "s", CommentReq{Text: "ship it"})
	_, _ = m.React(bob, "s", ReactReq{Comment: th.Comments[0].ID, Emoji: "🚀", On: true})

	path := filepath.Join(m.st.Dir(), "sessions", "s.reactions.jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "\n"); n > 70 {
		t.Errorf("the log wasn't compacted: %d lines", n)
	}
	_ = m.st.Flush()

	st, err := store.Open(m.st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	m2 := &Manager{cfg: m.cfg, st: st, hub: NewHub(), rts: map[string]*Runtime{}}
	m2.SetAccess(m.acc)
	m2.cmtMu.Lock()
	got := m2.bookLocked("s").reacts
	m2.cmtMu.Unlock()
	if len(got) != 1 || !equalReactions(got["x-1"], []model.Reaction{{Emoji: "🎉", By: []string{"bob"}}}) {
		t.Errorf("item reactions after a restart: %+v", got)
	}
	list, _ := m2.Threads(carol, "s")
	if len(list) != 1 || !equalReactions(list[0].Comments[0].Reactions, []model.Reaction{{Emoji: "🚀", By: []string{"bob"}}}) {
		t.Errorf("comment reactions after a restart: %+v", list)
	}

	if err := m.DeleteSession(bob, "s", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the reactions outlived their session: %v", err)
	}
}

func TestToggleReactionLeavesTheOldListAlone(t *testing.T) {
	old := []model.Reaction{{Emoji: "👍", By: []string{"a"}}}
	out, changed, _ := toggleReaction(old, "👍", "b", true)
	if !changed || len(out[0].By) != 2 || len(old[0].By) != 1 {
		t.Errorf("out %+v, old %+v", out, old)
	}
	out, _, _ = toggleReaction(out, "👍", "a", false)
	out, _, _ = toggleReaction(out, "👍", "b", false)
	if out != nil {
		t.Errorf("nobody left: %+v", out)
	}
}

func equalReactions(a, b []model.Reaction) bool {
	return slices.EqualFunc(a, b, func(x, y model.Reaction) bool { return x.Emoji == y.Emoji && slices.Equal(x.By, y.By) })
}
