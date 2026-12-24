package session

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tattsun/collie/internal/audit"
	"github.com/tattsun/collie/internal/model"
)

// Comments: the people who can see a session talk about it among
// themselves, in threads about the session as a whole or about one of its
// timeline items (a message, a reply, files the agent showed), for example
// to discuss a UI mock or a design the agent made.
//
//   - Anyone who can see the session comments on it, replies and marks
//     threads resolved (visibleSession). A session that isn't shared is
//     its owner's alone, comments too: making it private again keeps them,
//     seen by its owner only until it is shared again.
//   - Authors change and delete their own comments. The session's owner
//     also deletes anyone's in their session, and resolves any thread;
//     others resolve the threads they wrote in.
//   - Comments never reach the session's agent: nothing hands them to its
//     driver, and other people's sessions stay view-only (access.go). The
//     owner may quote comments in a message of theirs (SendQuoting), which
//     goes to the agent as theirs, like anything else they send.
//
// A session's threads are kept in a log beside its timeline (see
// store.AppendThread) and in memory once read (commentBook).

const (
	maxCommentLen     = 8 << 10 // bytes of a comment's text
	maxQuoteLen       = 1000    // runes of the passage a thread is about
	maxLabelLen       = 80      // runes of an item's label
	maxThreads        = 2000    // per session
	maxThreadComments = 500
	maxMentions       = 20
	maxQuotes         = 10 // comments quoted in one message
)

var (
	errCommentEmpty     = errors.New("the comment is empty")
	errCommentLong      = fmt.Errorf("the comment is too long (at most %d KB)", maxCommentLen>>10)
	errCommentNUL       = errors.New("the comment contains a NUL character")
	errTooManyThreads   = fmt.Errorf("this session has too many comment threads (at most %d)", maxThreads)
	errThreadFull       = fmt.Errorf("this thread has too many comments (at most %d): start another one", maxThreadComments)
	errAnchorKind       = errors.New("comments go on messages, replies and files the agent showed, or on the session as a whole")
	errNotAuthor        = fmt.Errorf("%w: only the person who wrote a comment can change it", ErrForbidden)
	errNotAuthorOrOwner = fmt.Errorf("%w: only the person who wrote a comment, or the session's owner, can delete it", ErrForbidden)
	errResolveNotIn     = fmt.Errorf("%w: only the people who wrote in a thread, or the session's owner, can resolve it", ErrForbidden)
	errTooManyQuotes    = fmt.Errorf("at most %d comments can be quoted in one message", maxQuotes)
)

// commentBook is a session's threads, oldest first, and the reactions to
// its timeline's items (reactions.go); lines and rlines count the lines of
// their logs (compacted when they are many more than what they hold).
type commentBook struct {
	threads []*model.Thread
	lines   int
	reacts  map[string][]model.Reaction // item id -> its reactions
	rlines  int
}

// CommentReq writes a comment: a reply in Thread, else the start of a
// thread about Item (and the passage Quote of its text), else about the
// session as a whole. A comment about an item without a passage goes in
// the item's thread if it has one.
type CommentReq struct {
	Text   string `json:"text"`
	Thread string `json:"thread"`
	Item   string `json:"item"`
	Quote  string `json:"quote"`
	// Mentions are the users the text names with @login.
	Mentions []string `json:"mentions"`
}

// Lock order: cmtMu is taken after bmu (ForUser reads the books while a
// session update is sent) and never the other way round; nothing else is
// locked while it is held but the hub's clients.

// bookLocked returns the session's threads, read from its log the first
// time. m.cmtMu must be held.
func (m *Manager) bookLocked(sid string) *commentBook {
	if b := m.books[sid]; b != nil {
		return b
	}
	if m.books == nil {
		m.books = map[string]*commentBook{}
	}
	threads, lines, err := m.st.LoadThreads(sid)
	if err != nil {
		log.Printf("session %s: comments: %v", sid, err)
	}
	reacts, rlines, err := m.st.LoadReactions(sid)
	if err != nil {
		log.Printf("session %s: reactions: %v", sid, err)
	}
	if reacts == nil {
		reacts = map[string][]model.Reaction{}
	}
	b := &commentBook{threads: threads, lines: lines, reacts: reacts, rlines: rlines}
	m.books[sid] = b
	return b
}

// dropBook forgets a deleted session's threads.
func (m *Manager) dropBook(sid string) {
	m.cmtMu.Lock()
	delete(m.books, sid)
	m.cmtMu.Unlock()
}

func (b *commentBook) thread(id string) (int, *model.Thread) {
	for i, t := range b.threads {
		if t.ID == id {
			return i, t
		}
	}
	return -1, nil
}

// comment finds a comment by id: its thread and its index there.
func (b *commentBook) comment(id string) (*model.Thread, int) {
	for _, t := range b.threads {
		for i := range t.Comments {
			if t.Comments[i].ID == id {
				return t, i
			}
		}
	}
	return nil, -1
}

// saveLocked writes a thread's new state to the log and tells the
// session's viewers. m.cmtMu must be held (so viewers get the changes in
// order, and after the list Subscribe sends).
func (m *Manager) saveLocked(sid string, b *commentBook, t *model.Thread) error {
	if err := m.st.AppendThread(sid, t); err != nil {
		return err
	}
	b.lines++
	if b.lines > 2*len(b.threads)+64 {
		if err := m.st.CompactThreads(sid, b.threads); err != nil {
			log.Printf("session %s: compact comments: %v", sid, err)
		} else {
			b.lines = len(b.threads)
		}
	}
	if t.Deleted {
		m.hub.publish(sid, mustJSON(map[string]any{"t": "thread_del", "sid": sid, "id": t.ID}))
	} else {
		m.hub.publish(sid, mustJSON(map[string]any{"t": "thread", "sid": sid, "thread": t}))
	}
	return nil
}

// commentStats is how many of the session's threads are open, and when
// its latest comment was written.
func (m *Manager) commentStats(sid string) (open int, last int64) {
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	for _, t := range m.bookLocked(sid).threads {
		if t.ResolvedAt == 0 {
			open++
		}
		for _, c := range t.Comments {
			last = max(last, c.TS)
		}
	}
	return open, last
}

// commentsChanged brings the session's comment counts up to date and
// sends it to everyone who sees it (their unread counts change).
func (m *Manager) commentsChanged(sid string) {
	m.bmu.Lock()
	defer m.bmu.Unlock()
	open, last := m.commentStats(sid)
	if s, ok := m.st.UpdateSession(sid, func(s *model.Session) { s.Threads, s.CommentAt = open, last }); ok {
		m.pushSession(s)
	}
}

// ForUser is the session as sent to uid: model.Session.ForUser, with how
// many comments others wrote since uid last caught up with them.
func (m *Manager) ForUser(s model.Session, uid string) model.Session {
	u := s.ForUser(uid)
	if s.CommentAt > u.CommentsSeen {
		u.CommentsUnread = m.unreadComments(s.ID, uid, u.CommentsSeen)
	}
	return u
}

func (m *Manager) unreadComments(sid, uid string, since int64) int {
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	n := 0
	for _, t := range m.bookLocked(sid).threads {
		for _, c := range t.Comments {
			if c.TS > since && c.By != uid {
				n++
			}
		}
	}
	return n
}

// Threads lists the session's comment threads, oldest first.
func (m *Manager) Threads(a Actor, sid string) ([]*model.Thread, error) {
	if _, err := m.visibleSession(a.ID, sid); err != nil {
		return nil, err
	}
	return m.threadsOf(sid), nil
}

func (m *Manager) threadsOf(sid string) []*model.Thread {
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	return cloneThreads(m.bookLocked(sid).threads)
}

func cloneThreads(list []*model.Thread) []*model.Thread {
	out := make([]*model.Thread, len(list))
	for i, t := range list {
		out[i] = t.Clone()
	}
	return out
}

// sendThreads gives a client that just subscribed to the session its
// threads and its items' reactions; later changes follow (saveLocked,
// saveReactionsLocked).
func (m *Manager) sendThreads(c *Client, sid string) {
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	c.mu.Lock()
	subscribed := c.subs[sid]
	c.mu.Unlock()
	if !subscribed {
		return
	}
	b := m.bookLocked(sid)
	c.enqueue(mustJSON(map[string]any{"t": "threads", "sid": sid, "threads": b.threads}))
	c.enqueue(mustJSON(map[string]any{"t": "reactions", "sid": sid, "items": b.reacts}))
}

// cleanComment checks a comment's text.
func cleanComment(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	switch {
	case text == "":
		return "", errCommentEmpty
	case len(text) > maxCommentLen:
		return "", errCommentLong
	case strings.ContainsRune(text, 0):
		return "", errCommentNUL
	}
	return text, nil
}

// mentioned keeps the users a comment names with @login who can see the
// session (others aren't told of it), except its author.
func (m *Manager) mentioned(s model.Session, author, text string, ids []string) []string {
	var out []string
	for _, id := range ids {
		if id == "" || id == author || slices.Contains(out, id) || len(out) >= maxMentions {
			continue
		}
		name := m.userName(id)
		if m.acc == nil || m.acc.UserName(id) == "" || !mentions(text, name) {
			continue
		}
		if !m.SessionVisible(id, s) || !m.userActive(id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// mentions reports whether text names login with @login (not as the
// start of a longer name).
func mentions(text, login string) bool {
	re := regexp.MustCompile(`(^|[^\w.@-])@` + regexp.QuoteMeta(login) + `($|[^\w.-]|\.(\W|$))`)
	return re.MatchString(text)
}

// anchorFor works out what a new thread about a timeline item is about.
func (m *Manager) anchorFor(sid, itemID, quote string) (model.Anchor, error) {
	quote = clipRunes(strings.TrimSpace(quote), maxQuoteLen)
	if itemID == "" {
		return model.Anchor{}, nil
	}
	r, err := m.runtime(sid)
	if err != nil {
		return model.Anchor{}, err
	}
	r.mu.Lock()
	r.ensureLoaded()
	var it *model.Item
	if i, ok := r.idx[itemID]; ok {
		it = r.items[i].Clone()
	}
	r.mu.Unlock()
	if it == nil {
		return model.Anchor{}, ErrNotFound
	}
	if it.Parent != "" {
		return model.Anchor{}, errAnchorKind
	}
	a := model.Anchor{Item: it.ID, Quote: quote, Kind: it.Kind}
	switch it.Kind {
	case model.KindUser, model.KindText:
		a.Label = clipRunes(strings.Join(strings.Fields(it.Text), " "), maxLabelLen)
	case model.KindMedia:
		if len(it.Media) > 0 {
			md := it.Media[0]
			a.Label = clipRunes(cmp.Or(md.Caption, md.Name), maxLabelLen)
			if strings.HasPrefix(md.Mime, "image/") {
				a.Media = md.ID
			}
		} else if len(it.Files) > 0 { // attach_files
			a.Label = clipRunes(cmp.Or(it.Text, it.Files[0].Name), maxLabelLen)
		}
	default:
		return model.Anchor{}, errAnchorKind
	}
	return a, nil
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// AddComment writes a comment (see CommentReq) and returns its thread.
func (m *Manager) AddComment(a Actor, sid string, req CommentReq) (*model.Thread, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	text, err := cleanComment(req.Text)
	if err != nil {
		return nil, err
	}
	var anchor model.Anchor
	if req.Thread == "" {
		if anchor, err = m.anchorFor(sid, req.Item, req.Quote); err != nil {
			return nil, err
		}
	}
	now := model.NowMs()
	c := model.Comment{ID: "c-" + model.NewID(), By: a.ID, Text: text, TS: now, Mentions: m.mentioned(s, a.ID, text, req.Mentions)}

	m.cmtMu.Lock()
	b := m.bookLocked(sid)
	var t *model.Thread
	switch {
	case req.Thread != "":
		if _, t = b.thread(req.Thread); t == nil {
			m.cmtMu.Unlock()
			return nil, ErrNotFound
		}
	case anchor.Item != "" && anchor.Quote == "":
		// One thread per item (a passage of it starts one of its own).
		for _, x := range b.threads {
			if x.Anchor.Item == anchor.Item && x.Anchor.Quote == "" {
				t = x
				break
			}
		}
	}
	// Who was in the thread before (they hear of the reply).
	var before []string
	if t != nil {
		if len(t.Comments) >= maxThreadComments {
			m.cmtMu.Unlock()
			return nil, errThreadFull
		}
		for _, x := range t.Comments {
			if !slices.Contains(before, x.By) {
				before = append(before, x.By)
			}
		}
		t.Comments = append(t.Comments, c)
		t.UpdatedAt = now
		t.ResolvedBy, t.ResolvedAt = "", 0 // a new comment opens it again
	} else {
		if len(b.threads) >= maxThreads {
			m.cmtMu.Unlock()
			return nil, errTooManyThreads
		}
		t = &model.Thread{ID: "t-" + model.NewID(), Anchor: anchor, Comments: []model.Comment{c}, CreatedAt: now, UpdatedAt: now}
		b.threads = append(b.threads, t)
	}
	if err := m.saveLocked(sid, b, t); err != nil {
		// Not kept: take it back out.
		if len(t.Comments) == 1 {
			b.threads = slices.DeleteFunc(b.threads, func(x *model.Thread) bool { return x == t })
		} else {
			t.Comments = t.Comments[:len(t.Comments)-1]
		}
		m.cmtMu.Unlock()
		return nil, err
	}
	out := t.Clone()
	m.cmtMu.Unlock()

	m.commentsChanged(sid)
	m.tellComment(s, out, c, before)
	return out, nil
}

// tellComment tells the people a new comment is for about it: the
// session's owner, those who wrote in its thread before, and those it
// mentions. Each must still see the session.
func (m *Manager) tellComment(s model.Session, t *model.Thread, c model.Comment, before []string) {
	kinds := map[string]string{}
	if s.Owner != "" {
		kinds[s.Owner] = "comment"
	}
	for _, uid := range before {
		kinds[uid] = "reply"
	}
	for _, uid := range c.Mentions {
		kinds[uid] = "mention"
	}
	delete(kinds, c.By)
	for uid := range maps.Clone(kinds) {
		if !m.SessionVisible(uid, s) || !m.userActive(uid) {
			delete(kinds, uid)
		}
	}
	if len(kinds) == 0 {
		return
	}
	// Open pages show it themselves (see maybeNotifyComment in the web UI).
	for uid, kind := range kinds {
		note := mustJSON(map[string]any{"t": "comment_note", "sid": s.ID, "thread": t.ID, "comment": c.ID, "by": c.By, "kind": kind})
		m.hub.each(func(cl *Client) {
			if cl.UserID == uid {
				cl.enqueue(note)
			}
		})
	}
	if m.NotifyComment != nil {
		m.goBg(func() { m.NotifyComment(s, c.By, kinds) })
	}
}

// EditComment changes the text of a comment of a's own.
func (m *Manager) EditComment(a Actor, sid, cid string, req CommentReq) (*model.Thread, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	text, err := cleanComment(req.Text)
	if err != nil {
		return nil, err
	}
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	b := m.bookLocked(sid)
	t, i := b.comment(cid)
	if t == nil {
		return nil, ErrNotFound
	}
	if t.Comments[i].By != a.ID {
		return nil, errNotAuthor
	}
	old := t.Comments[i]
	c := old
	c.Text, c.Edited = text, model.NowMs()
	c.Mentions = m.mentioned(s, a.ID, text, req.Mentions)
	t.Comments[i] = c
	if err := m.saveLocked(sid, b, t); err != nil {
		t.Comments[i] = old
		return nil, err
	}
	return t.Clone(), nil
}

// DeleteComment deletes a comment: one's own, or anyone's in one's own
// session. A thread goes with its last comment.
func (m *Manager) DeleteComment(a Actor, sid, cid string) error {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return err
	}
	m.cmtMu.Lock()
	b := m.bookLocked(sid)
	t, i := b.comment(cid)
	if t == nil {
		m.cmtMu.Unlock()
		return ErrNotFound
	}
	c := t.Comments[i]
	if c.By != a.ID && s.Owner != a.ID {
		m.cmtMu.Unlock()
		return errNotAuthorOrOwner
	}
	saved := t.Clone()
	t.Comments = slices.Delete(t.Comments, i, i+1)
	gone := len(t.Comments) == 0
	if gone {
		t.Deleted = true
	}
	if err := m.saveLocked(sid, b, t); err != nil {
		*t = *saved
		m.cmtMu.Unlock()
		return err
	}
	if gone {
		b.threads = slices.DeleteFunc(b.threads, func(x *model.Thread) bool { return x == t })
	}
	m.cmtMu.Unlock()
	m.commentsChanged(sid)
	if c.By != a.ID {
		m.record(a, m.sessionEntry(s, audit.Entry{Action: audit.CommentDelete, Detail: map[string]any{"author": c.By}}))
	}
	return nil
}

// ResolveThread marks a thread resolved, or open again.
func (m *Manager) ResolveThread(a Actor, sid, tid string, resolved bool) (*model.Thread, error) {
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return nil, err
	}
	m.cmtMu.Lock()
	b := m.bookLocked(sid)
	_, t := b.thread(tid)
	if t == nil {
		m.cmtMu.Unlock()
		return nil, ErrNotFound
	}
	if s.Owner != a.ID && !slices.ContainsFunc(t.Comments, func(c model.Comment) bool { return c.By == a.ID }) {
		m.cmtMu.Unlock()
		return nil, errResolveNotIn
	}
	if resolved == (t.ResolvedAt != 0) {
		out := t.Clone()
		m.cmtMu.Unlock()
		return out, nil
	}
	by, at := t.ResolvedBy, t.ResolvedAt
	if resolved {
		t.ResolvedBy, t.ResolvedAt = a.ID, model.NowMs()
	} else {
		t.ResolvedBy, t.ResolvedAt = "", 0
	}
	if err := m.saveLocked(sid, b, t); err != nil {
		t.ResolvedBy, t.ResolvedAt = by, at
		m.cmtMu.Unlock()
		return nil, err
	}
	out := t.Clone()
	m.cmtMu.Unlock()
	m.commentsChanged(sid)
	return out, nil
}

// CommentsSeen notes that a caught up with the session's comments.
func (m *Manager) CommentsSeen(a Actor, sid string) {
	if m.remoteID(sid) {
		m.remote.CommentsSeen(a, sid)
		return
	}
	s, err := m.visibleSession(a.ID, sid)
	if err != nil {
		return
	}
	// From the threads themselves, not s.CommentAt: had Collie stopped
	// between writing a comment and counting it, the count would lag and
	// the comment would stay unread for good.
	open, last := m.commentStats(sid)
	if last <= s.CommentSeenBy[a.ID] {
		return
	}
	m.updateSession(sid, func(x *model.Session) {
		x.Threads, x.CommentAt = open, max(x.CommentAt, last)
		if x.CommentAt <= x.CommentSeenBy[a.ID] {
			return
		}
		// A new map: copies handed out earlier share the old one.
		seen := make(map[string]int64, len(x.CommentSeenBy)+1)
		maps.Copy(seen, x.CommentSeenBy)
		seen[a.ID] = x.CommentAt
		x.CommentSeenBy = seen
	})
}

// quotesFor looks up the comments the session's owner quotes in a
// message.
func (m *Manager) quotesFor(sid string, ids []string) ([]model.Quote, error) {
	if len(ids) > maxQuotes {
		return nil, errTooManyQuotes
	}
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	b := m.bookLocked(sid)
	var out []model.Quote
	for _, id := range ids {
		if slices.ContainsFunc(out, func(q model.Quote) bool { return q.Comment == id }) {
			continue
		}
		t, i := b.comment(id)
		if t == nil {
			return nil, fmt.Errorf("%w: the quoted comment is gone", ErrNotFound)
		}
		c := t.Comments[i]
		out = append(out, model.Quote{Comment: c.ID, Thread: t.ID, By: c.By, Text: c.Text, On: anchorPhrase(t.Anchor, true)})
	}
	return out, nil
}

// markQuoted notes the message that quoted the comments.
func (m *Manager) markQuoted(sid, itemID string, quotes []model.Quote) {
	m.cmtMu.Lock()
	defer m.cmtMu.Unlock()
	b := m.bookLocked(sid)
	for _, q := range quotes {
		t, i := b.comment(q.Comment)
		if t == nil {
			continue
		}
		t.Comments[i].QuotedIn = itemID
		if err := m.saveLocked(sid, b, t); err != nil {
			log.Printf("session %s: note a quoted comment: %v", sid, err)
		}
	}
}

// anchorPhrase says, to the agent, what a thread is about.
func anchorPhrase(a model.Anchor, own bool) string {
	// own: for the session's own agent ("your reply"); else for someone
	// reading about the session (the reference file of ContinueSession).
	you, your, whole := "you", "your", "this session"
	if !own {
		you, your, whole = "the agent", "the agent's", "the session as a whole"
	}
	switch {
	case a.Quote != "":
		return fmt.Sprintf("the passage %q", a.Quote)
	case a.Kind == model.KindMedia && a.Label != "":
		return fmt.Sprintf("the file %s showed, %q", you, a.Label)
	case a.Kind == model.KindMedia:
		return fmt.Sprintf("a file %s showed", you)
	case a.Kind == model.KindText:
		return fmt.Sprintf("%s reply that starts %q", your, a.Label)
	case a.Kind == model.KindUser:
		return fmt.Sprintf("the message that starts %q", a.Label)
	}
	return whole
}

// quotedText is a user message as its agent gets it: the comments it
// quotes and what it replies to (replies.go), then its own text. A
// /command goes first, as it is one only there.
func (m *Manager) quotedText(it *model.Item) string {
	quoted := m.quotesText(it.Quotes)
	if re := repliesText(it.Replies, true); re != "" {
		quoted += re + "\n\n"
		if it.Text != "" && !slashCommand.MatchString(it.Text) {
			quoted += "My reply:\n"
		}
	}
	if quoted != "" && slashCommand.MatchString(it.Text) {
		return it.Text + "\n\n" + strings.TrimRight(quoted, "\n")
	}
	return strings.TrimRight(quoted+it.Text, "\n")
}

// quotesText is the comments a message quotes, as its agent gets them.
func (m *Manager) quotesText(quotes []model.Quote) string {
	var b strings.Builder
	for _, q := range quotes {
		fmt.Fprintf(&b, "Comment from %s on %s:\n", m.userName(q.By), cmp.Or(q.On, "this session"))
		for _, line := range strings.Split(q.Text, "\n") {
			b.WriteString("> " + line + "\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// withQuotes is items with what user messages quote folded into their
// text, for reading them back (Home's read_session, the file a continuing
// session gets): the comments as their agent got them, and what they reply
// to after their own text, which stays in sight where only a message's
// start is shown.
func (m *Manager) withQuotes(items []*model.Item) []*model.Item {
	out, copied := items, false
	for i, it := range items {
		if it.Kind != model.KindUser || (len(it.Quotes) == 0 && len(it.Replies) == 0) {
			continue
		}
		if !copied {
			out, copied = slices.Clone(items), true
		}
		c := it.Clone()
		c.Text = strings.Trim(m.quotesText(it.Quotes)+it.Text+"\n\n"+repliesText(it.Replies, false), "\n")
		out[i] = c
	}
	return out
}

// openComments is the session's open threads, for the file a session
// continuing it gets (see saveTranscript): "" if it has none.
func (m *Manager) openComments(sid string) string {
	var b strings.Builder
	for _, t := range m.threadsOf(sid) {
		if t.ResolvedAt != 0 {
			continue
		}
		fmt.Fprintf(&b, "### Comments on %s\n", anchorPhrase(t.Anchor, false))
		for _, c := range t.Comments {
			fmt.Fprintf(&b, "- %s: %s\n", m.userName(c.By), strings.ReplaceAll(c.Text, "\n", "\n  "))
		}
		b.WriteString("\n")
	}
	return b.String()
}
