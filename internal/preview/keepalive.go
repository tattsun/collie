package preview

import (
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// keepaliveEvery is how long a preview's WebSocket may stay quiet before
// Collie pings the browser on it. Proxies in front of Collie close quiet
// WebSockets (Cloudflare after about 100 seconds, nginx after 60 by
// default), and dev servers' pages often reload when theirs closes (Vite
// does).
var keepaliveEvery = 30 * time.Second

// wsPing is an empty ping frame from a server (unmasked).
var wsPing = []byte{0x89, 0x00}

// keepalive wraps the browser's side of a WebSocket passed on to a
// preview's server. When nothing went either way for keepaliveEvery, it
// sends the browser a ping, between two of the server's frames. The
// browser answers with a pong to the server: an unsolicited pong, which
// servers take as a heartbeat and otherwise ignore (RFC 6455, 5.5.3).
type keepalive struct {
	net.Conn
	mu     sync.Mutex   // held while writing
	frames frameTracker // what the server sent the browser so far
	last   atomic.Int64 // the last traffic either way (UnixNano)
	every  time.Duration
	done   chan struct{}
	once   sync.Once
}

func newKeepalive(c net.Conn) *keepalive {
	k := &keepalive{Conn: c, every: keepaliveEvery, done: make(chan struct{})}
	k.last.Store(time.Now().UnixNano())
	go k.run()
	return k
}

func (k *keepalive) Read(p []byte) (int, error) {
	n, err := k.Conn.Read(p)
	if n > 0 {
		k.last.Store(time.Now().UnixNano())
	}
	return n, err
}

func (k *keepalive) Write(p []byte) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	n, err := k.Conn.Write(p)
	k.frames.feed(p[:n])
	k.last.Store(time.Now().UnixNano())
	return n, err
}

func (k *keepalive) Close() error {
	k.once.Do(func() { close(k.done) })
	return k.Conn.Close()
}

func (k *keepalive) run() {
	t := time.NewTicker(k.every / 3)
	defer t.Stop()
	for {
		select {
		case <-k.done:
			return
		case <-t.C:
			k.mu.Lock()
			var err error
			if time.Since(time.Unix(0, k.last.Load())) >= k.every && k.frames.between() {
				_, err = k.Conn.Write(wsPing)
				k.last.Store(time.Now().UnixNano())
			}
			k.mu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// frameTracker follows WebSocket frames as they are written, to tell when
// one ends and another may start.
type frameTracker struct {
	hdr  []byte // the header of the frame under way, as far as it came
	left uint64 // its payload bytes still to come
}

func (f *frameTracker) between() bool { return f.left == 0 && len(f.hdr) == 0 }

func (f *frameTracker) feed(p []byte) {
	for len(p) > 0 {
		if f.left > 0 {
			n := min(uint64(len(p)), f.left)
			f.left -= n
			p = p[n:]
			continue
		}
		f.hdr = append(f.hdr, p[0])
		p = p[1:]
		if need, size, ok := frameHeader(f.hdr); ok && len(f.hdr) == need {
			f.left, f.hdr = size, f.hdr[:0]
		}
	}
}

// frameHeader reads a frame header: how long it is and the payload's size
// (ok once that is known, from its first two bytes on).
func frameHeader(h []byte) (need int, size uint64, ok bool) {
	if len(h) < 2 {
		return 0, 0, false
	}
	need = 2
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		need += 2
	case 127:
		need += 8
	}
	if h[1]&0x80 != 0 {
		need += 4 // masked (servers don't, but either way)
	}
	if len(h) < need {
		return need, 0, true
	}
	switch n {
	case 126:
		size = uint64(h[2])<<8 | uint64(h[3])
	case 127:
		for _, b := range h[2:10] {
			size = size<<8 | uint64(b)
		}
	default:
		size = n
	}
	return need, size, true
}
