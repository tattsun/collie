package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/tattsun/collie/internal/model"
	"github.com/tattsun/collie/internal/session"
)

// A page back from the background (an iPhone's Home Screen app) asks
// whether its socket still works, and connects again when it doesn't:
// every new socket's first message has the plan usage as it is then.
func TestReconnectGetsUsageAndPingIsAnswered(t *testing.T) {
	s := newTestServer(t, Options{})
	if err := s.users.AddPasskey(s.owner, webauthn.Credential{ID: []byte("c1")}, ""); err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(s)
	defer hs.Close()
	secret, _ := s.users.NewSession(s.owner, "iPhone", "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	type msg struct {
		T     string                       `json:"t"`
		Usage map[string]session.PlanUsage `json:"usage"`
	}
	dial := func() *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(hs.URL, "http")+"/api/ws", &websocket.DialOptions{HTTPHeader: http.Header{
			"Cookie": {sessionCookie + "=" + secret}, "Origin": {hs.URL}}})
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	read := func(ws *websocket.Conn) msg {
		t.Helper()
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var m msg
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// Each report a second newer than the one before: two in the same
	// millisecond (a fast run) would keep the first, as reports of the
	// same time do.
	at := model.NowMs() - 60_000
	report := func(pct float64) {
		at += 1000
		s.m.UsageElsewhere(s.owner, "codex", model.Usage{UpdatedAt: at, Windows: []model.UsageWindow{{ID: "primary", Pct: pct}}})
	}

	report(20)
	ws := dial()
	if m := read(ws); m.T != "init" || len(m.Usage["codex"].Windows) != 1 || m.Usage["codex"].Windows[0].Pct != 20 {
		t.Fatalf("first message: %+v", m)
	}
	if err := ws.Write(ctx, websocket.MessageText, []byte(`{"t":"ping"}`)); err != nil {
		t.Fatal(err)
	}
	// (After what was queued before it: the Home being made, say.)
	for m := read(ws); m.T != "pong"; m = read(ws) {
	}

	// Gone (the phone dropped it); the usage moves on meanwhile.
	ws.CloseNow()
	report(55)
	ws = dial()
	defer ws.CloseNow()
	if m := read(ws); m.T != "init" || m.Usage["codex"].Windows[0].Pct != 55 {
		t.Fatalf("first message after reconnecting: %+v", m)
	}
}
