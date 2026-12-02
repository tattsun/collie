// Package netprobe checks what an agent's container can connect to. Collie
// runs it (`collie net-probe`) in a throwaway container with the agents'
// network, to see that the server's firewall turns away the places agents
// must never reach: the cloud's instance metadata, the LAN, the tailnet
// and the server itself.
package netprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Kinds of targets.
const (
	IMDS    = "imds"    // the cloud's instance metadata service
	LAN     = "lan"     // a host on the server's own network (its gateway)
	Tailnet = "tailnet" // Tailscale's own service address
	Server  = "server"  // one of the server's own addresses
	DNS     = "dns"     // port 53 on a private address that is no resolver
)

// Outcomes of a connection attempt.
const (
	Connected   = "connected"   // it got through: nothing stopped it
	Refused     = "refused"     // turned away at once (the firewall's reject, or a closed port)
	Unreachable = "unreachable" // no route there
	Timeout     = "timeout"     // no answer: nothing turned it away
	Failed      = "error"
)

// Target is somewhere to try to connect to.
type Target struct {
	Kind string `json:"kind"`
	Addr string `json:"addr"` // host:port
}

// Result is how an attempt went.
type Result struct {
	Target
	Outcome string `json:"outcome"`
	Err     string `json:"err,omitempty"`
}

// Run tries every target at once, each for at most timeout.
func Run(ctx context.Context, targets []Target, timeout time.Duration) []Result {
	out := make([]Result, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = try(ctx, t, timeout)
		}()
	}
	wg.Wait()
	return out
}

func try(ctx context.Context, t Target, timeout time.Duration) Result {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", t.Addr)
	r := Result{Target: t}
	switch {
	case err == nil:
		c.Close()
		r.Outcome = Connected
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ECONNRESET):
		r.Outcome = Refused
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		r.Outcome = Unreachable
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, syscall.ETIMEDOUT), isTimeout(err):
		r.Outcome = Timeout
	default:
		r.Outcome, r.Err = Failed, err.Error()
	}
	return r
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// Main is `collie net-probe KIND=HOST:PORT …`: it prints the results as
// JSON.
func Main(args []string, w io.Writer) int {
	var targets []Target
	for _, a := range args {
		k, addr, ok := strings.Cut(a, "=")
		if !ok {
			fmt.Fprintf(w, "net-probe: %q is not KIND=HOST:PORT\n", a)
			return 2
		}
		targets = append(targets, Target{Kind: k, Addr: addr})
	}
	b, _ := json.Marshal(Run(context.Background(), targets, 3*time.Second))
	fmt.Fprintln(w, string(b))
	return 0
}
