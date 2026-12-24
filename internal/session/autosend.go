package session

import (
	"errors"

	"github.com/tattsun/collie/internal/agent"
	"github.com/tattsun/collie/internal/model"
)

// Messages Collie sends an agent on its own, so that its work goes on
// while nobody is there. Whatever Collie writes one for (see
// autocontinue.go) goes through autoSend, which keeps to this:
//
//   - at most maxAutoSent in a row, for all reasons together, until a
//     person writes to the session or asks Collie to go on. Messages from
//     the user's Home agent don't count as theirs: Home also acts on what
//     Collie tells it, and the two would keep each other going;
//   - only to a session between turns: never into a turn, nor to one that
//     waits for an approval or an answer;
//   - the timeline says that Collie wrote it, and why (Item.Via "collie",
//     Item.Code), and so does its text, to the agent.

const maxAutoSent = 3

// Why Collie wrote a message on its own (Item.Code).
const (
	autoLimit = "limit" // the usage limit that stopped the last turn has reset
)

// autoMessage is a message for autoSend.
type autoMessage struct {
	why  string
	text string
	by   string // who asked for this one ("": a setting of the owner's)
}

// errNotReady: the session isn't one to send to now, or no longer.
var errNotReady = errors.New("the session has moved on")

// autoReady says whether Collie may send the session a message on its own
// now.
func autoReady(s *model.Session) bool {
	return (s.Status == model.StatusIdle || s.Status == model.StatusStopped) && !s.Archived && s.DoneAsk == 0 && s.AutoSent < maxAutoSent
}

// autoSend sends the session a message on Collie's own account. claim, in
// the same step that counts the message, says whether it is still to be
// sent, and clears what asked for it: nothing is sent twice, nor after its
// owner cancelled it or wrote themselves.
func (m *Manager) autoSend(s model.Session, msg autoMessage, claim func(*model.Session) bool) error {
	if err := m.wakeable(s); err != nil {
		return err
	}
	r, err := m.runtime(s.ID)
	if err != nil {
		return err
	}
	it := &model.Item{ID: "u-" + model.NewID(), Kind: model.KindUser, Text: msg.text, Done: true, By: msg.by, Via: "collie", Code: msg.why}
	// With r.mu held, as when someone writes (postUser): it is one or the
	// other first.
	r.mu.Lock()
	r.ensureLoaded()
	ok := false
	m.updateSession(s.ID, func(x *model.Session) {
		if ok = autoReady(x) && claim(x); ok {
			x.AutoSent++
			x.UpdatedAt = model.NowMs()
		}
	})
	if ok {
		r.put(it)
		r.sentBy(it.Via)
	}
	r.mu.Unlock()
	if !ok {
		return errNotReady
	}
	r.enqueue(agent.Input{ItemID: it.ID, Text: it.Text}, nil)
	return nil
}
