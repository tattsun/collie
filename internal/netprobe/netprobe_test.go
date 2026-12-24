package netprobe

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestOutcomes(t *testing.T) {
	open, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	go func() {
		for {
			c, err := open.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedAddr := closed.Addr().String()
	closed.Close()
	res := Run(context.Background(), []Target{
		{Kind: Server, Addr: open.Addr().String()},
		{Kind: LAN, Addr: closedAddr},
		{Kind: IMDS, Addr: "192.0.2.1:80"}, // TEST-NET: nothing answers
	}, 500*time.Millisecond)
	want := []string{Connected, Refused}
	for i, w := range want {
		if res[i].Outcome != w {
			t.Errorf("%s: %s (%s), want %s", res[i].Addr, res[i].Outcome, res[i].Err, w)
		}
	}
	if o := res[2].Outcome; o != Timeout && o != Unreachable {
		t.Errorf("nothing there: %s %s", o, res[2].Err)
	}
}

func TestMain_(t *testing.T) {
	var out bytes.Buffer
	if Main([]string{"imds=127.0.0.1:1"}, &out) != 0 {
		t.Fatal(out.String())
	}
	var res []Result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || len(res) != 1 || res[0].Kind != IMDS {
		t.Fatalf("%q %v", out.String(), err)
	}
	if Main([]string{"nonsense"}, &out) == 0 {
		t.Error("bad argument accepted")
	}
}

// Right after a container starts, its IPv6 attempts may go out from ::1,
// which pasta drops: Run waits until it has an address of its own to send
// from, and doesn't try what it still hasn't (a timeout would look like a
// firewall that dropped it).
func TestWaitsForAnAddressToSendFrom(t *testing.T) {
	// Only Run's results say what it did: whatever accepts connections
	// can't. (A goroutine counting them hadn't run yet on one CPU, and
	// something else may connect to any port the test listens on.)
	oldFrom, oldWait := fromLoopback, sourceWait
	t.Cleanup(func() { fromLoopback, sourceWait = oldFrom, oldWait })

	// Ready after a few looks: tried once it is, and not before. (Nothing
	// needs to accept: the kernel completes the connection.)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var asked atomic.Int32
	fromLoopback = func(string) bool { return asked.Add(1) <= 3 }
	sourceWait = time.Minute // only what never gets ready waits this long
	res := Run(context.Background(), []Target{{Kind: Server, Addr: l.Addr().String()}}, time.Minute)
	if res[0].Outcome != Connected || asked.Load() != 4 {
		t.Errorf("tried before it was ready: %+v (asked %d times)", res[0], asked.Load())
	}

	// Never ready: given up on when the wait is over, and not tried (a
	// closed port would have said "refused").
	fromLoopback = func(string) bool { return true }
	sourceWait = 200 * time.Millisecond
	start := time.Now()
	res = Run(context.Background(), []Target{{Kind: Server, Addr: "127.0.0.1:1"}}, time.Minute)
	if res[0].Outcome != Failed || res[0].Err != errNoSource {
		t.Errorf("no address to send from: %+v", res[0])
	}
	if d := time.Since(start); d < sourceWait {
		t.Errorf("gave up after %s, before the wait (%s) was over", d, sourceWait)
	}
}

// Nothing is waited for on the way to the loopback, nor when the kernel
// already picks an address of its own.
func TestFromLoopback(t *testing.T) {
	for _, a := range []string{"127.0.0.1:9", "[::1]:9", "[::ffff:127.0.0.1]:9", "not-an-address:9"} {
		if fromLoopback(a) {
			t.Errorf("%s: from the loopback", a)
		}
	}
}
