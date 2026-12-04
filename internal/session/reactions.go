package session

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/model"
)

// Reactions: whoever can see a session reacts with an emoji to an item
// of its timeline (a message, a reply, files the agent showed) or to a
// comment, as in a chat app. Like comments (comments.go) they never reach
// the session's agent. They tell nobody either: no notification, no
// unread count.
//
// An item's reactions are kept in the session's comment book, in a log of
// their own (store.AppendReactions); a comment's are kept with it, in its
// thread.

const maxReactionKinds = 20 // different emoji on one item or comment

var (
	errNotEmoji         = errors.New("that is not an emoji")
	errTooManyReactions = fmt.Errorf("this already has %d different reactions: add yours to one of them", maxReactionKinds)
	errReactTarget      = errors.New("react to a timeline item or to a comment")
	errReactKind        = errors.New("reactions go on messages, replies and files the agent showed, and on comments")
)

// ReactReq adds the actor's reaction with Emoji to Item or to Comment, or
// takes it back (On false).
type ReactReq struct {
	Item    string `json:"item"`
	Comment string `json:"comment"`
	Emoji   string `json:"emoji"`
	On      bool   `json:"on"`
}

// ReactResult is what was reacted to as it is now: the comment's thread,
// or the item's reactions.
type ReactResult struct {
	Thread    *model.Thread    `json:"thread,omitempty"`
	Item      string           `json:"item,omitempty"`
	Reactions []model.Reaction `json:"reactions"`
}

// React adds or takes back a reaction (see ReactReq). Doing what is
// already done changes nothing.
func (m *Manager) React(a Actor, sid string, req ReactReq) (ReactResult, error) {
	if _, err := m.visibleSession(a.ID, sid); err != nil {
		return ReactResult{}, err
	}
	if !isEmoji(req.Emoji) {
		return ReactResult{}, errNotEmoji
	}
	switch {
	case req.Item != "" && req.Comment == "":
		// The items comments go on (and not while m.cmtMu is held: it
		// reads the timeline).
		if _, err := m.anchorFor(sid, req.Item, ""); err != nil {
			if errors.Is(err, errAnchorKind) {
				err = errReactKind
			}
			return ReactResult{}, err
		}
		m.cmtMu.Lock()
		defer m.cmtMu.Unlock()
		b := m.bookLocked(sid)
		list, changed, err := toggleReaction(b.reacts[req.Item], req.Emoji, a.ID, req.On)
		if err != nil {
			return ReactResult{}, err
		}
		if changed {
			if err := m.saveReactionsLocked(sid, b, req.Item, list); err != nil {
				return ReactResult{}, err
			}
		}
		return ReactResult{Item: req.Item, Reactions: model.CloneReactions(b.reacts[req.Item])}, nil
	case req.Comment != "" && req.Item == "":
		m.cmtMu.Lock()
		defer m.cmtMu.Unlock()
		b := m.bookLocked(sid)
		t, i := b.comment(req.Comment)
		if t == nil {
			return ReactResult{}, ErrNotFound
		}
		list, changed, err := toggleReaction(t.Comments[i].Reactions, req.Emoji, a.ID, req.On)
		if err != nil {
			return ReactResult{}, err
		}
		if changed {
			old := t.Comments[i].Reactions
			t.Comments[i].Reactions = list
			if err := m.saveLocked(sid, b, t); err != nil {
				t.Comments[i].Reactions = old
				return ReactResult{}, err
			}
		}
		return ReactResult{Thread: t.Clone(), Reactions: model.CloneReactions(t.Comments[i].Reactions)}, nil
	}
	return ReactResult{}, errReactTarget
}

// saveReactionsLocked writes an item's new reactions to the log and tells
// the session's viewers. m.cmtMu must be held.
func (m *Manager) saveReactionsLocked(sid string, b *commentBook, item string, list []model.Reaction) error {
	if err := m.st.AppendReactions(sid, model.ItemReactions{Item: item, Reactions: list}); err != nil {
		return err
	}
	if len(list) == 0 {
		delete(b.reacts, item)
	} else {
		b.reacts[item] = list
	}
	b.rlines++
	if b.rlines > 2*len(b.reacts)+64 {
		if err := m.st.CompactReactions(sid, b.reacts); err != nil {
			log.Printf("session %s: compact reactions: %v", sid, err)
		} else {
			b.rlines = len(b.reacts)
		}
	}
	m.hub.publish(sid, mustJSON(map[string]any{"t": "reaction", "sid": sid, "item": item, "reactions": list}))
	return nil
}

// toggleReaction returns list with uid's reaction with emoji added (on)
// or taken back, as a new list, and whether that changed anything. A new
// emoji goes last; an emoji nobody reacts with any more goes away.
func toggleReaction(list []model.Reaction, emoji, uid string, on bool) ([]model.Reaction, bool, error) {
	i := slices.IndexFunc(list, func(r model.Reaction) bool { return r.Emoji == emoji })
	has := i >= 0 && slices.Contains(list[i].By, uid)
	if has == on {
		return list, false, nil
	}
	out := model.CloneReactions(list)
	switch {
	case on && i >= 0:
		out[i].By = append(out[i].By, uid)
	case on:
		if len(out) >= maxReactionKinds {
			return list, false, errTooManyReactions
		}
		out = append(out, model.Reaction{Emoji: emoji, By: []string{uid}})
	default:
		out[i].By = slices.DeleteFunc(out[i].By, func(x string) bool { return x == uid })
		if len(out[i].By) == 0 {
			out = slices.Delete(out, i, i+1)
		}
	}
	if len(out) == 0 {
		out = nil
	}
	return out, true, nil
}

// isEmoji reports whether s is one emoji, as emoji pickers and phone
// keyboards make them: pictographs with their variation selectors, skin
// tones, joiners and tags, flags, keycaps. Not text: a reaction is shown
// as it is to everyone who sees the session.
func isEmoji(s string) bool {
	if s == "" || len(s) > 32 || !utf8.ValidString(s) || utf8.RuneCountInString(s) > 10 {
		return false
	}
	keycap := strings.ContainsRune(s, 0x20E3)
	// bases counts what starts an emoji: a pictograph not joined to the
	// one before it, a flag's first letter, a keycap's character.
	bases, flag, joined := 0, 0, false
	for _, r := range s {
		switch {
		case r >= 0x1F1E6 && r <= 0x1F1FF: // a flag is a pair of these
			if flag++; flag%2 == 1 && !joined {
				bases++
			}
		case pictograph(r), keycap && (r == '#' || r == '*' || r >= '0' && r <= '9'):
			if !joined {
				bases++
			}
		case r == 0x200D, r == 0xFE0F, r == 0xFE0E, r >= 0x1F3FB && r <= 0x1F3FF, r >= 0xE0020 && r <= 0xE007F, r == 0x20E3:
			// joiner, variation selectors, skin tones, tag characters, keycap
		default:
			return false
		}
		joined = r == 0x200D
	}
	return bases == 1
}

// pictograph reports whether r is in the ranges of Unicode's emoji
// (Extended_Pictographic, roughly).
func pictograph(r rune) bool {
	switch {
	case r == 0x00A9, r == 0x00AE, r == 0x203C, r == 0x2049, r == 0x2122, r == 0x2139,
		r >= 0x2194 && r <= 0x2199, r == 0x21A9, r == 0x21AA, r == 0x231A, r == 0x231B,
		r == 0x2328, r == 0x23CF, r >= 0x23E9 && r <= 0x23F3, r >= 0x23F8 && r <= 0x23FA,
		r == 0x24C2, r == 0x25AA, r == 0x25AB, r == 0x25B6, r == 0x25C0, r >= 0x25FB && r <= 0x25FE,
		r >= 0x2600 && r <= 0x27BF, r == 0x2934, r == 0x2935, r >= 0x2B05 && r <= 0x2B07,
		r == 0x2B1B, r == 0x2B1C, r == 0x2B50, r == 0x2B55, r == 0x3030, r == 0x303D, r == 0x3297, r == 0x3299,
		r >= 0x1F000 && r <= 0x1F1E5, r >= 0x1F200 && r <= 0x1F3FA, r >= 0x1F400 && r <= 0x1FAFF:
		return true
	}
	return false
}
