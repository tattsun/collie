package netprobe

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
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
