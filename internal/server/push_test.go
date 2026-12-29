package server

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/ops"
	"github.com/tattsun/collie/internal/push"
	"github.com/tattsun/collie/internal/session"
)

type pushed struct {
	path    string
	urgency string
	topic   string
}

// fakePushService stands in for FCM & co.: every request to an allowed
// push service host lands here.
func fakePushService(t *testing.T, ps *push.Service) chan pushed {
	t.Helper()
	got := make(chan pushed, 16)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- pushed{r.URL.Path, r.Header.Get("Urgency"), r.Header.Get("Topic")}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	ps.SetTransport(&http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	})
	return got
}

func browserKeys(t *testing.T) string {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	enc := base64.RawURLEncoding.EncodeToString
	return fmt.Sprintf(`{"p256dh":%q,"auth":%q}`, enc(k.PublicKey().Bytes()), enc(auth))
}

func TestWebPush(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	s := newTestServer(t, Options{Push: ps})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	phone, _ := s.users.NewSession(s.owner, "iPhone", "")
	_, phoneSess, _ := s.users.SessionUser(phone, "")
	me := cookie(hostSessionCookie, phone)
	origin := func(r *http.Request) {
		r.Header.Set("Origin", "https://collie.example.com")
		r.Header.Set("X-Forwarded-Proto", "https")
	}

	if w := s.do("GET", "/api/push", "", me); w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("key: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("GET", "/api/push", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("key without signing in: %d", w.Code)
	}
	bad := `{"endpoint":"https://169.254.169.254/latest","keys":` + browserKeys(t) + `}`
	if w := s.do("POST", "/api/push/subscriptions", bad, me, origin); w.Code != http.StatusBadRequest {
		t.Fatalf("endpoint outside the push services: %d %s", w.Code, w.Body.String())
	}
	endpoint := "https://fcm.googleapis.com/fcm/send/phone"
	w := s.do("POST", "/api/push/subscriptions", `{"endpoint":"`+endpoint+`","keys":`+browserKeys(t)+`,"lang":"ja"}`, me, origin)
	if w.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", w.Code, w.Body.String())
	}
	var reg struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &reg)
	sub, ok := ps.Get(s.owner, endpoint)
	if !ok || sub.ID != reg.ID || sub.Session != phoneSess.Hash || sub.Lang != "ja" || sub.Contact != "https://collie.example.com" {
		t.Fatalf("registration %+v (id %q)", sub, reg.ID)
	}

	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "webapp", OwnerUser: s.owner})
	sess := model.Session{ID: "0123456789abcdef", ProjectID: "p1", Owner: s.owner, Title: "Fix the login bug", Status: model.StatusWaiting}
	st.PutSession(sess)
	expect := func(what string) pushed {
		t.Helper()
		select {
		case p := <-got:
			return p
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: nothing pushed", what)
		}
		return pushed{}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case p := <-got:
			t.Fatalf("%s: pushed %+v", what, p)
		case <-time.After(150 * time.Millisecond):
		}
	}

	s.notifySession(sess, "approval")
	if p := expect("approval"); p.path != "/fcm/send/phone" || p.urgency != "high" || p.topic != sess.ID {
		t.Fatalf("pushed %+v", p)
	}
	s.notifySession(sess, "done")
	if p := expect("done"); p.urgency != "normal" {
		t.Fatalf("pushed %+v", p)
	}

	// Collie open in front of the user on the phone: the page notifies itself.
	c := session.NewClient(s.owner, phoneSess.Hash, func() {})
	s.m.Hub().Add(c)
	c.SetPresence(session.Page{Visible: true, PushID: reg.ID})
	s.notifySession(sess, "done")
	quiet("foreground")
	c.SetPresence(session.Page{PushID: reg.ID})
	s.notifySession(sess, "done")
	expect("background")
	s.m.Hub().Remove(c)

	// Someone else's session never reaches this phone.
	st.PutProject(model.Project{ID: "p2", Name: "theirs", OwnerUser: "someone-else"})
	s.notifySession(model.Session{ID: "fedcba9876543210", ProjectID: "p2", Owner: "someone-else"}, "done")
	quiet("other user's session")

	// A session this server doesn't keep: only with its project named (a
	// build that shows it from elsewhere says so), and the same holds.
	far := model.Session{ID: "aaaaaaaaaaaaaaaa", ProjectID: "elsewhere", Owner: s.owner, Title: "Train it"}
	s.notifySession(far, "done")
	quiet("unknown session")
	s.NotifySession(far, "on another machine", "question")
	if p := expect("session from elsewhere"); p.urgency != "high" || p.topic != far.ID {
		t.Fatalf("pushed %+v", p)
	}
	c2 := session.NewClient(s.owner, phoneSess.Hash, func() {})
	s.m.Hub().Add(c2)
	c2.SetPresence(session.Page{Visible: true, PushID: reg.ID})
	s.NotifySession(far, "on another machine", "done")
	quiet("session from elsewhere, foreground")
	s.m.Hub().Remove(c2)
	s.NotifyComment(far, "on another machine", s.owner, map[string]string{s.owner: "comment"})
	if p := expect("comment from elsewhere"); p.topic != "comment-"+far.ID {
		t.Fatalf("pushed %+v", p)
	}
	s.notifyComment(far, s.owner, map[string]string{s.owner: "comment"})
	quiet("comment in an unknown session")

	// The test button.
	if w := s.do("POST", "/api/push/test", `{"endpoint":"`+endpoint+`"}`, me); w.Code != http.StatusOK {
		t.Fatalf("test: %d %s", w.Code, w.Body.String())
	}
	if p := expect("test"); p.urgency != "high" || p.topic != "" {
		t.Fatalf("test pushed %+v", p)
	}
	if w := s.do("POST", "/api/push/test", `{"endpoint":"https://fcm.googleapis.com/fcm/send/other"}`, me); w.Code != http.StatusNotFound {
		t.Fatalf("test of an unregistered browser: %d", w.Code)
	}

	// Signing the phone out ends its notifications.
	s.users.DeleteSession(phoneSess.Hash)
	s.notifySession(sess, "error")
	quiet("signed out")
	if _, ok := ps.Get(s.owner, endpoint); ok {
		t.Fatal("the signed-out browser's registration was kept")
	}

	// Unsubscribing.
	laptop, _ := s.users.NewSession(s.owner, "Mac", "")
	lc := cookie(hostSessionCookie, laptop)
	ep2 := "https://updates.push.services.mozilla.com/wpush/v2/laptop"
	if w := s.do("POST", "/api/push/subscriptions", `{"endpoint":"`+ep2+`","keys":`+browserKeys(t)+`}`, lc, origin); w.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/push/unsubscribe", `{"endpoint":"`+ep2+`"}`, lc); w.Code != http.StatusOK {
		t.Fatalf("unsubscribe: %d", w.Code)
	}
	if len(ps.ForUser(s.owner)) != 0 {
		t.Fatal("unsubscribe kept the registration")
	}
}

// While the user is using Collie on one device, their other devices get
// no pushes: the page in use shows what's new itself.
func TestPushesHoldBackWhileInUse(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	s := newTestServer(t, Options{Push: ps})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Add(push.Subscription{UserID: s.owner, Endpoint: "https://web.push.apple.com/phone",
		P256dh: browserKeysP256(t), Auth: browserKeysAuth(t), Lang: "en"}); err != nil {
		t.Fatal(err)
	}
	st := s.m.Store()
	st.PutProject(model.Project{ID: "p1", Name: "webapp", OwnerUser: s.owner})
	sess := model.Session{ID: "0123456789abcdef", ProjectID: "p1", Owner: s.owner, Title: "Fix the login bug", Status: model.StatusIdle}
	st.PutSession(sess)
	expect := func(what, topic string) {
		t.Helper()
		select {
		case p := <-got:
			if p.topic != topic {
				t.Fatalf("%s: pushed %+v, want topic %q", what, p, topic)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: nothing pushed", what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case p := <-got:
			t.Fatalf("%s: pushed %+v", what, p)
		case <-time.After(150 * time.Millisecond):
		}
	}
	waitFor := func(what string, cond func(session.Presence) bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); !cond(s.m.Hub().Presence(s.owner)); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: presence %+v", what, s.m.Hub().Presence(s.owner))
			}
		}
	}

	// The desktop: Collie open in a browser that isn't registered for Web
	// Push, reporting over the live connection like the page does.
	hs := httptest.NewServer(s)
	defer hs.Close()
	secret, _ := s.users.NewSession(s.owner, "Windows", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/ws", &websocket.DialOptions{HTTPHeader: http.Header{
		"Cookie": {sessionCookie + "=" + secret}, "Origin": {hs.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	go func() { // what the server sends: not needed here
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	report := func(vis string) {
		t.Helper()
		if err := ws.Write(ctx, websocket.MessageText, []byte(vis)); err != nil {
			t.Fatal(err)
		}
	}

	s.notifySession(sess, "done")
	expect("nobody at Collie", sess.ID)

	report(`{"t":"vis","v":true,"f":true,"idle":4000,"sid":"","n":true,"push":""}`)
	waitFor("page without Web Push in use", func(p session.Presence) bool { return p.Active && p.Notifies })
	s.notifySession(sess, "done")
	quiet("in use on the desktop: done")
	s.notifySession(sess, "error")
	quiet("in use on the desktop: error")
	s.notifySession(sess, "approval")
	quiet("in use on the desktop, which notifies: approval")

	// Notifications are off on the desktop: it shows that the turn ended
	// in the list, but approvals and questions still reach the phone.
	report(`{"t":"vis","v":true,"f":true,"idle":4000,"sid":"","n":false,"push":""}`)
	waitFor("notifications off", func(p session.Presence) bool { return p.Active && !p.Notifies })
	s.notifySession(sess, "done")
	quiet("notifications off on the desktop: done")
	s.notifySession(sess, "approval")
	expect("notifications off on the desktop: approval", sess.ID)
	s.notifySession(sess, "question")
	expect("notifications off on the desktop: question", sess.ID)

	// The desktop shows that very session: nothing anywhere.
	report(`{"t":"vis","v":true,"f":true,"idle":0,"sid":"0123456789abcdef","n":false,"push":""}`)
	waitFor("showing the session", func(p session.Presence) bool { return p.Shows(sess.ID) })
	s.notifySession(sess, "approval")
	quiet("showing the session: approval")
	s.notifySession(sess, "done")
	quiet("showing the session: done")

	// Left focused while the person walked away: pushes resume.
	idle := (session.ActiveIdle + time.Second).Milliseconds()
	report(fmt.Sprintf(`{"t":"vis","v":true,"f":true,"idle":%d,"sid":"0123456789abcdef","n":true,"push":""}`, idle))
	waitFor("idle", func(p session.Presence) bool { return !p.Active })
	s.notifySession(sess, "done")
	expect("idle past the window", sess.ID)

	// In the background, or another window in front: pushes go out.
	report(`{"t":"vis","v":true,"f":false,"idle":0,"sid":"","n":true,"push":""}`)
	report(`{"t":"vis","v":false,"f":true,"idle":0,"sid":"","n":true,"push":""}`)
	waitFor("hidden", func(p session.Presence) bool { return !p.Active })
	s.notifySession(sess, "done")
	expect("hidden", sess.ID)

	// The server's news: the banner on the page in use tells an admin.
	report(`{"t":"vis","v":true,"f":true,"idle":0,"sid":"","n":false,"push":""}`)
	waitFor("back", func(p session.Presence) bool { return p.Active })
	disk := ops.Event{ID: "e1", Kind: "disk.warn", Alert: true, Attrs: map[string]any{"pct": 91}}
	s.deliver(disk)
	quiet("disk alert while in use")
	// Not news about the account's security, AWS sign-in or schedules,
	// which no page shows by itself.
	s.pushUser(s.owner, "recovery-used")
	expect("a passkey added with a recovery link", "recovery-used")
	s.pushAWS(s.owner, "a1", "")
	expect("AWS sign-in ended", "aws-signin")
	s.notifySchedule(model.Schedule{ID: "fedcba9876543210", Owner: s.owner, ProjectID: "p1", Title: "Deps"}, "paused")
	expect("schedule paused", "schedule-fedcba9876543210")

	// The connection closes: the desktop no longer counts.
	ws.Close(websocket.StatusNormalClosure, "")
	waitFor("closed", func(p session.Presence) bool { return !p.Active })
	s.deliver(ops.Event{ID: "e2", Kind: "disk.warn", Alert: true, Attrs: map[string]any{"pct": 92}})
	expect("disk alert, nobody at Collie", "ops-disk.warn")
	s.notifySession(sess, "done")
	expect("closed", sess.ID)
}

// The service worker re-registers a renewed subscription; it knows no
// language, so the old registration's is kept.
func TestWebPushRenewedSubscription(t *testing.T) {
	ps, _ := push.Open(t.TempDir())
	s := newTestServer(t, Options{Push: ps})
	_ = s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, "")
	secret, _ := s.users.NewSession(s.owner, "iPhone", "")
	me := cookie(sessionCookie, secret)
	old := "https://web.push.apple.com/old"
	if w := s.do("POST", "/api/push/subscriptions", `{"endpoint":"`+old+`","keys":`+browserKeys(t)+`,"lang":"ja"}`, me); w.Code != http.StatusOK {
		t.Fatalf("subscribe: %d %s", w.Code, w.Body.String())
	}
	if w := s.do("POST", "/api/push/subscriptions", `{"endpoint":"https://web.push.apple.com/new","keys":`+browserKeys(t)+`,"replaces":"`+old+`"}`, me); w.Code != http.StatusOK {
		t.Fatalf("renew: %d %s", w.Code, w.Body.String())
	}
	list := ps.ForUser(s.owner)
	if len(list) != 1 || list[0].Endpoint != "https://web.push.apple.com/new" || list[0].Lang != "ja" {
		t.Fatalf("after renewal: %+v", list)
	}
}

func TestPushPayloadCarriesNoContent(t *testing.T) {
	sess := model.Session{ID: "s1", Title: "Fix the login bug", Preview: "secret preview of the reply", Cwd: "/srv/x", Branch: "b"}
	var m map[string]any
	if err := json.Unmarshal(sessionPayload(sess, "webapp", "done", "en"), &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"sid": "s1", "project": "webapp", "title": "Fix the login bug", "status": "done", "lang": "en"}
	if fmt.Sprint(m) != fmt.Sprint(want) {
		t.Fatalf("payload %v", m)
	}
	// Waiting: for what, never what is asked (Asking, for the list).
	sess.Status, sess.Waits, sess.Asking = model.StatusWaiting, model.WaitsApproval, &model.Asking{Tool: "Bash", Text: "secret purpose", Detail: "secret command"}
	m = nil
	if err := json.Unmarshal(sessionPayload(sess, "webapp", "approval", "en"), &m); err != nil {
		t.Fatal(err)
	}
	want["status"] = "approval"
	if fmt.Sprint(m) != fmt.Sprint(want) {
		t.Fatalf("approval payload %v", m)
	}
	// Stopped at the plan's usage limit: whether, and when, it goes on by itself.
	sess.Status, sess.Failed, sess.ResetsAt = model.StatusIdle, "limit", 1798000000000
	for _, c := range []*model.AutoContinue{nil, {At: 1798000060000, Account: "fingerprint"}} {
		sess.AutoContinue, m = c, nil
		if err := json.Unmarshal(sessionPayload(sess, "webapp", "error", "en"), &m); err != nil {
			t.Fatal(err)
		}
		want = map[string]any{"sid": "s1", "project": "webapp", "title": "Fix the login bug", "status": "error", "reason": "limit", "lang": "en"}
		if c != nil {
			want["continues"] = float64(1798000000000)
		}
		if fmt.Sprint(m) != fmt.Sprint(want) {
			t.Fatalf("limit payload %v", m)
		}
	}
	// A schedule's: its title, never its instructions.
	sc := model.Schedule{ID: "sc1", Title: "Deps", Prompt: "secret instructions", Cron: "0 9 * * *"}
	m = nil
	if err := json.Unmarshal(schedulePayload(sc, sc.Title, "paused", "ja"), &m); err != nil {
		t.Fatal(err)
	}
	want = map[string]any{"status": "schedule", "kind": "paused", "schedule": "sc1", "title": "Deps", "lang": "ja"}
	if fmt.Sprint(m) != fmt.Sprint(want) {
		t.Fatalf("schedule payload %v", m)
	}
}

// A schedule's owner hears that it paused itself (or that a run couldn't
// start) on their devices; a disabled owner doesn't.
func TestScheduleNotifications(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	s := newTestServer(t, Options{Push: ps})
	if _, err := ps.Add(push.Subscription{UserID: s.owner, Endpoint: "https://fcm.googleapis.com/fcm/send/phone",
		P256dh: browserKeysP256(t), Auth: browserKeysAuth(t), Lang: "en"}); err != nil {
		t.Fatal(err)
	}
	sc := model.Schedule{ID: "0123456789abcdef", Owner: s.owner, ProjectID: "p1", Prompt: "check", Title: "Deps"}
	s.m.NotifySchedule(sc, "paused")
	select {
	case p := <-got:
		if p.urgency != "high" || p.topic != "schedule-"+sc.ID {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing pushed")
	}
	s.m.NotifySchedule(sc, "failed")
	select {
	case p := <-got:
		if p.urgency != "normal" {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing pushed for a run that couldn't start")
	}
	// It was to run once: nothing makes up for it, and their devices say so.
	missed := sc
	missed.Once, missed.NotRun = "2026-12-28T12:05", "the disk is full"
	s.m.NotifySchedule(missed, "failed")
	select {
	case p := <-got:
		if p.urgency != "high" {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing pushed for a single run that didn't happen")
	}
	yes := true
	if _, err := s.users.CreateUser("other-admin", "Other", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.users.UpdateUser(s.owner, nil, nil, &yes); err != nil {
		t.Fatal(err)
	}
	s.m.NotifySchedule(sc, "paused")
	select {
	case p := <-got:
		t.Fatalf("pushed to a disabled owner: %+v", p)
	case <-time.After(150 * time.Millisecond):
	}
}

func browserKeysP256(t *testing.T) string {
	var k struct{ P256dh string }
	_ = json.Unmarshal([]byte(browserKeys(t)), &k)
	return k.P256dh
}

func browserKeysAuth(t *testing.T) string {
	var k struct{ Auth string }
	_ = json.Unmarshal([]byte(browserKeys(t)), &k)
	return k.Auth
}

// Another build's notices reach the user's devices and open pages, in
// each one's language, with a page of Collie's own to open.
func TestNotices(t *testing.T) {
	ps, err := push.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := fakePushService(t, ps)
	s := newTestServer(t, Options{Push: ps})
	if _, err := ps.Add(push.Subscription{UserID: s.owner, Endpoint: "https://fcm.googleapis.com/fcm/send/phone",
		P256dh: browserKeysP256(t), Auth: browserKeysAuth(t), Lang: "ja"}); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s)
	defer hs.Close()
	secret, _ := s.users.NewSession(s.owner, "Windows", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/ws", &websocket.DialOptions{HTTPHeader: http.Header{
		"Cookie": {sessionCookie + "=" + secret}, "Origin": {hs.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	notices, ready := make(chan map[string]any, 4), make(chan struct{})
	go func() {
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			switch m["t"] {
			case "init":
				close(ready)
			case "notice":
				notices <- m
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the page didn't connect")
	}
	text := func(lang string) (string, string) {
		if lang == "ja" {
			return "新記録", "バンドルが 3% 小さくなりました"
		}
		return "New best", "The bundle is 3% smaller"
	}

	s.Notify(s.owner, Notice{Text: text, URL: "/#/somewhere/1", Tag: "thing-1", Urgent: true})
	select {
	case p := <-got:
		if p.urgency != "high" || p.topic != "notice-thing-1" {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing pushed")
	}
	select {
	case m := <-notices:
		texts, _ := m["texts"].(map[string]any)
		ja, _ := texts["ja"].(map[string]any)
		en, _ := texts["en"].(map[string]any)
		if m["url"] != "/#/somewhere/1" || m["tag"] != "thing-1" || ja["title"] != "新記録" || en["body"] != "The bundle is 3% smaller" {
			t.Fatalf("page got %v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the page got nothing")
	}

	// Only pages of Collie open; a bad tag is dropped.
	s.Notify(s.owner, Notice{Text: text, URL: "https://example.com/", Tag: "not a tag"})
	select {
	case p := <-got:
		if p.urgency != "normal" || p.topic != "" {
			t.Fatalf("pushed %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing pushed")
	}
	if m := <-notices; m["url"] != "/" || m["tag"] != "" {
		t.Fatalf("page got %v", m)
	}

	// Nobody else hears of it, nor a disabled user.
	s.Notify("someone-else", Notice{Text: text})
	yes := true
	if _, err := s.users.CreateUser("other-admin", "Other", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.users.UpdateUser(s.owner, nil, nil, &yes); err != nil {
		t.Fatal(err)
	}
	s.Notify(s.owner, Notice{Text: text})
	select {
	case p := <-got:
		t.Fatalf("pushed %+v", p)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestNoticePayload(t *testing.T) {
	var m map[string]any
	_ = json.Unmarshal(mustJSON(pushPayload{Status: "notice", Title: "T", Body: "B", URL: "/#/x", Tag: "t1", Lang: "en"}), &m)
	want := map[string]any{"status": "notice", "title": "T", "body": "B", "url": "/#/x", "tag": "t1", "lang": "en"}
	if fmt.Sprint(m) != fmt.Sprint(want) {
		t.Fatalf("payload %v", m)
	}
}
