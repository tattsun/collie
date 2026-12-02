package preview

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// frame is a WebSocket frame header and payload as a server writes it.
func frame(size int, masked bool) []byte {
	var b bytes.Buffer
	b.WriteByte(0x82)
	m := byte(0)
	if masked {
		m = 0x80
	}
	switch {
	case size < 126:
		b.WriteByte(m | byte(size))
	case size < 1<<16:
		b.Write([]byte{m | 126, byte(size >> 8), byte(size)})
	default:
		b.WriteByte(m | 127)
		for i := 7; i >= 0; i-- {
			b.WriteByte(byte(uint64(size) >> (8 * i)))
		}
	}
	if masked {
		b.Write([]byte{1, 2, 3, 4})
	}
	b.Write(bytes.Repeat([]byte{0x81}, size)) // (bytes that look like headers)
	return b.Bytes()
}

func TestFrameTracker(t *testing.T) {
	var stream []byte
	ends := map[int]bool{0: true}
	for _, f := range [][]byte{frame(0, false), frame(5, false), frame(125, false), frame(126, false),
		frame(300, true), frame(70000, false), frame(1, true)} {
		stream = append(stream, f...)
		ends[len(stream)] = true
	}
	for _, chunk := range []int{1, 3, 7, 1000, len(stream)} {
		var f frameTracker
		for i := 0; i < len(stream); i += chunk {
			end := min(i+chunk, len(stream))
			f.feed(stream[i:end])
			if chunk == 1 && f.between() != ends[end] {
				t.Fatalf("after %d bytes: between=%v, want %v", end, f.between(), ends[end])
			}
		}
		if !f.between() {
			t.Fatalf("chunks of %d: not between frames at the end", chunk)
		}
	}
}

// A quiet preview WebSocket gets pings, between the server's own frames,
// and the browser's pongs go to the server.
func TestPreviewWebSocketKeepalive(t *testing.T) {
	defer func(d time.Duration) { keepaliveEvery = d }(keepaliveEvery)
	keepaliveEvery = 150 * time.Millisecond
	var pongs atomic.Int32
	big := strings.Repeat("x", 200_000)
	p, _ := testProxy(t)
	port := listen(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true,
			OnPongReceived: func(context.Context, []byte) { pongs.Add(1) }})
		if err != nil {
			return
		}
		defer c.CloseNow()
		for {
			_, b, err := c.Read(r.Context())
			if err != nil {
				return
			}
			// Large messages, written while pings may be due.
			for range 20 {
				if c.Write(r.Context(), websocket.MessageText, append([]byte(big), b...)) != nil {
					return
				}
				time.Sleep(keepaliveEvery + 20*time.Millisecond) // pings come between
			}
		}
	}))
	_, c := openIn(t, p, Grant{UserID: "u", Port: port, Target: "host"}, "")
	srv := httptest.NewServer(p)
	defer srv.Close()
	var pings atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h := http.Header{"Cookie": {CookieName(0) + "=" + c}, "Origin": {"https://p.test"}}
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", &websocket.DialOptions{HTTPHeader: h,
		OnPingReceived: func(context.Context, []byte) bool { pings.Add(1); return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	// (Reading keeps the client answering pings.)
	got := make(chan string, 64)
	go func() {
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				close(got)
				return
			}
			got <- string(b)
		}
	}()
	time.Sleep(4 * keepaliveEvery)
	if pings.Load() == 0 {
		t.Fatal("no ping on a quiet WebSocket")
	}
	if err := ws.Write(ctx, websocket.MessageText, []byte("!")); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		if m, ok := <-got; !ok || m != big+"!" {
			t.Fatalf("message %d came through broken (%d bytes, open=%v)", i, len(m), ok)
		}
	}
	time.Sleep(4 * keepaliveEvery)
	if pongs.Load() == 0 {
		t.Fatal("the browser's pongs didn't reach the server")
	}
}
