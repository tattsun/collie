package session

import "sync"

// background is the work a Manager does after the call that started it
// returned: applying pending settings, telling Home or the owner's
// devices, a clone, each session's input queue, the reaper, schedules.
// Until Close (Collie itself never closes its Manager) it is plain
// goroutines; Close starts no more of it, ends the loops and waits for
// what is under way.
type background struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
	done   chan struct{} // closed by close
}

// enter counts in one piece of work; false once closed (then it is not
// to be done). leave ends it.
func (b *background) enter() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	b.wg.Add(1)
	return true
}

func (b *background) leave() { b.wg.Done() }

// stopped is closed when the Manager closes: loops that would run for good
// end then.
func (b *background) stopped() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done == nil {
		b.done = make(chan struct{})
	}
	return b.done
}

func (b *background) close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		if b.done == nil {
			b.done = make(chan struct{})
		}
		close(b.done)
	}
	b.mu.Unlock()
	b.wg.Wait()
}

// goBg runs f in a goroutine of its own, which Close waits for; after
// Close, f doesn't run.
func (m *Manager) goBg(f func()) {
	if !m.bg.enter() {
		return
	}
	go func() {
		defer m.bg.leave()
		f()
	}()
}

// runBg runs f (a timer's) here, as background work: not after Close,
// which waits for it.
func (m *Manager) runBg(f func()) {
	if !m.bg.enter() {
		return
	}
	defer m.bg.leave()
	f()
}

// Close stops the Manager for good, so that nothing writes into its
// folders any more: no new background work starts, the loops end, the
// work under way is waited for, the agents stop (as at Shutdown), the
// tools sockets close, the sandbox's own background work is waited for
// too, and the store writes what is pending, then nothing.
// Tests close their Manager before their temporary folders are removed;
// Collie itself stops with Shutdown.
func (m *Manager) Close() {
	m.bg.close()
	m.Shutdown()
	m.homeMu.Lock()
	for k, ln := range m.toolLn {
		_ = ln.Close()
		delete(m.toolLn, k)
	}
	m.homeMu.Unlock()
	if m.sb != nil {
		// Such as the image prune that starting a container in place of
		// an old one sets off (sandbox.Ensure): podman would still be at
		// work after Close.
		m.sb.Wait()
	}
	_ = m.st.Close()
}
