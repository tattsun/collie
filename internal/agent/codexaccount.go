package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CodexAccount drives a `codex app-server` for its account only: signing
// in with ChatGPT by a device code. Collie runs it in the user's Home
// container, where Codex writes the login through ~/.codex/auth.json to
// the one all of the user's containers share.
type CodexAccount struct {
	p *proc

	mu    sync.Mutex
	next  int64
	calls map[int64]chan rpcReply
	done  chan CodexLoginDone
}

// CodexDeviceCode is a sign-in Codex started: the page to open and the
// code to enter there.
type CodexDeviceCode struct {
	LoginID string
	URL     string
	Code    string
}

// CodexLoginDone is how a sign-in ended (account/login/completed).
type CodexLoginDone struct {
	LoginID string
	OK      bool
	Error   string
}

// ErrCodexNoDeviceCode: the Codex in the container can't sign in by a
// device code for an app (older than its app-server's chatgptDeviceCode).
var ErrCodexNoDeviceCode = errors.New("this Codex is too old to sign in from Collie")

// StartCodexAccount starts the app-server (cfg.Wrap runs it in a
// container) and greets it.
func StartCodexAccount(cfg Config) (*CodexAccount, error) {
	a := &CodexAccount{calls: map[int64]chan rpcReply{}, done: make(chan CodexLoginDone, 4)}
	p, err := startProc(cfg, cfg.Bin, []string{"app-server"}, a.onLine)
	if err != nil {
		return nil, err
	}
	a.p = p
	go func() {
		<-p.done
		a.mu.Lock()
		for id, ch := range a.calls {
			ch <- rpcReply{err: &rpcError{Message: "codex app-server exited"}}
			delete(a.calls, id)
		}
		a.mu.Unlock()
	}()
	if _, err := a.call("initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "collie", "title": "Collie", "version": "0.1.0"},
		"capabilities": nil,
	}, 2*time.Minute); err != nil {
		p.close()
		if e := p.exitError(); e != nil {
			return nil, e
		}
		return nil, err
	}
	if err := p.writeJSON(map[string]any{"method": "initialized"}); err != nil {
		p.close()
		return nil, err
	}
	return a, nil
}

// DeviceCode starts a ChatGPT sign-in by a device code. Its end comes on
// Done.
func (a *CodexAccount) DeviceCode() (CodexDeviceCode, error) {
	res, err := a.call("account/login/start", map[string]any{"type": "chatgptDeviceCode"}, 2*time.Minute)
	if err != nil {
		if strings.Contains(err.Error(), "unknown variant") && strings.Contains(err.Error(), "chatgptDeviceCode") {
			return CodexDeviceCode{}, ErrCodexNoDeviceCode
		}
		return CodexDeviceCode{}, err
	}
	var r struct {
		Type    string `json:"type"`
		LoginID string `json:"loginId"`
		URL     string `json:"verificationUrl"`
		Code    string `json:"userCode"`
	}
	if json.Unmarshal(res, &r) != nil || r.Type != "chatgptDeviceCode" || r.URL == "" || r.Code == "" {
		return CodexDeviceCode{}, ErrCodexNoDeviceCode
	}
	return CodexDeviceCode{LoginID: r.LoginID, URL: r.URL, Code: r.Code}, nil
}

// Cancel ends a sign-in that hasn't completed.
func (a *CodexAccount) Cancel(loginID string) {
	_, _ = a.call("account/login/cancel", map[string]any{"loginId": loginID}, 10*time.Second)
}

// Done delivers how sign-ins ended.
func (a *CodexAccount) Done() <-chan CodexLoginDone { return a.done }

// Exited is closed once the app-server has exited.
func (a *CodexAccount) Exited() <-chan struct{} { return a.p.done }

// Close stops the app-server (waiting a few seconds for it at most).
func (a *CodexAccount) Close() { a.p.close() }

func (a *CodexAccount) call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	a.mu.Lock()
	a.next++
	id := a.next
	ch := make(chan rpcReply, 1)
	a.calls[id] = ch
	a.mu.Unlock()
	if err := a.p.writeJSON(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		a.mu.Lock()
		delete(a.calls, id)
		a.mu.Unlock()
		return nil, err
	}
	reply := func(r rpcReply) (json.RawMessage, error) {
		if r.err != nil {
			return nil, fmt.Errorf("%s: %s", method, r.err.Message)
		}
		return r.result, nil
	}
	select {
	case r := <-ch:
		return reply(r)
	case <-a.p.done:
		select {
		case r := <-ch: // (read before it exited)
			return reply(r)
		default:
		}
		if e := a.p.exitError(); e != nil {
			return nil, e
		}
		return nil, fmt.Errorf("%s: codex app-server exited", method)
	case <-time.After(timeout):
		a.mu.Lock()
		delete(a.calls, id)
		a.mu.Unlock()
		return nil, fmt.Errorf("%s: timed out", method)
	}
}

func (a *CodexAccount) onLine(line []byte) {
	var m rpcMsg
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch {
	case m.Method == "account/login/completed" && len(m.ID) == 0:
		var d struct {
			LoginID *string `json:"loginId"`
			Success bool    `json:"success"`
			Error   *string `json:"error"`
		}
		if json.Unmarshal(m.Params, &d) != nil {
			return
		}
		done := CodexLoginDone{OK: d.Success}
		if d.LoginID != nil {
			done.LoginID = *d.LoginID
		}
		if d.Error != nil {
			done.Error = *d.Error
		}
		select {
		case a.done <- done:
		default:
		}
	case m.Method == "" && len(m.ID) > 0:
		id, err := strconv.ParseInt(string(m.ID), 10, 64)
		if err != nil {
			return
		}
		a.mu.Lock()
		ch := a.calls[id]
		delete(a.calls, id)
		a.mu.Unlock()
		if ch != nil {
			ch <- rpcReply{result: m.Result, err: m.Error}
		}
	}
}
