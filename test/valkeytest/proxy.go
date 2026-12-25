package valkeytest

import (
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// Mode is what a Proxy does with the traffic.
type Mode struct {
	kind   int
	delay  time.Duration
	client int
	server int
}

// The modes of a Proxy.
var (
	// Pass forwards everything.
	Pass = Mode{kind: modePass}
	// Refuse closes the listening port and every open connection: the server's port is closed.
	Refuse = Mode{kind: modeRefuse}
	// Cut closes every open connection and every new one as soon as it is accepted: a cut network.
	Cut = Mode{kind: modeCut}
	// Stall accepts connections and holds everything: nothing is forwarded in either direction.
	Stall = Mode{kind: modeStall}
)

// Delay forwards everything, each chunk of data d late.
func Delay(d time.Duration) Mode { return Mode{kind: modeDelay, delay: d} }

// Hold forwards the first client bytes that clients send and the first server bytes that the server sends, over
// all connections and counted from the call of Set, and holds what follows. A negative number holds nothing in
// that direction. Passed says how far the traffic has come.
func Hold(client, server int) Mode { return Mode{kind: modeHold, client: client, server: server} }

const (
	modePass = iota
	modeRefuse
	modeCut
	modeStall
	modeDelay
	modeHold
)

// Proxy is a TCP forwarder between a client and a server, which can be told to misbehave. It listens on
// 127.0.0.1 and is closed when the test ends.
type Proxy struct {
	tb     testing.TB
	target string
	addr   string

	mu      sync.Mutex
	mode    Mode
	changed chan struct{} // closed and replaced at every change of mode
	taken   [2]int        // bytes let through since the last Set, by direction
	passed  [2]int        // those of them that were written
	bursts  int           // see Bursts
	ln      net.Listener
	release func() // closes the socket that keeps the port while in Refuse
	conns   map[net.Conn]struct{}
	closed  bool
	wg      sync.WaitGroup
}

// NewProxy starts a Proxy to target (host:port) in the mode Pass.
func NewProxy(tb testing.TB, target string) *Proxy {
	tb.Helper()
	p := &Proxy{tb: tb, target: target, changed: make(chan struct{}), conns: map[net.Conn]struct{}{}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatalf("cannot start a proxy: %v", err)
	}
	p.addr = ln.Addr().String()
	p.ln = ln
	p.wg.Add(1)
	go p.accept(ln)
	tb.Cleanup(p.close)
	return p
}

// Addr returns the address clients connect to.
func (p *Proxy) Addr() string { return p.addr }

// Set changes the mode. Connections that are open follow it at their next chunk of data.
func (p *Proxy) Set(m Mode) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.mode = m
	p.taken, p.passed = [2]int{}, [2]int{}
	close(p.changed)
	p.changed = make(chan struct{})
	switch m.kind {
	case modeRefuse:
		if p.ln != nil {
			_ = p.ln.Close()
			p.ln = nil
			// Keep the port so that nothing else takes it until the mode changes.
			if release, err := testutil.ReservePort(p.addr); err != nil {
				p.tb.Errorf("cannot keep the port %s while refusing: %v", p.addr, err)
			} else {
				p.release = release
			}
		}
		p.dropLocked()
	case modeCut:
		p.dropLocked()
		p.listenLocked()
	default:
		p.listenLocked()
	}
}

// The directions of the traffic.
const (
	fromClient = iota
	fromServer
)

// Passed returns how many bytes of the clients and of the server were forwarded since the last Set.
func (p *Proxy) Passed() (client, server int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.passed[fromClient], p.passed[fromServer]
}

// Bursts returns how many times a client began to send after the server had, or at the start of a connection: for
// a protocol of questions and answers, the round trips that were begun.
func (p *Proxy) Bursts() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bursts
}

// turn is who sent last on one connection; guarded by the mutex of its Proxy.
type turn struct{ client bool }

func (p *Proxy) sent(t *turn, direction int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if direction == fromClient && !t.client {
		p.bursts++
	}
	t.client = direction == fromClient
}

// take returns how many of n bytes may be forwarded now in the direction, with the mode and the channel that says
// when it changes.
func (p *Proxy) take(direction, n int) (int, Mode, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, Cut, p.changed
	}
	limit := -1
	switch {
	case p.mode.kind == modeHold && direction == fromClient:
		limit = p.mode.client
	case p.mode.kind == modeHold:
		limit = p.mode.server
	case p.mode.kind == modeCut, p.mode.kind == modeRefuse, p.mode.kind == modeStall:
		n = 0
	}
	if limit >= 0 {
		n = min(n, max(0, limit-p.taken[direction]))
	}
	p.taken[direction] += n
	return n, p.mode, p.changed
}

// wrote counts n bytes that take let through while the mode was the one of changed.
func (p *Proxy) wrote(direction, n int, changed <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.changed == changed {
		p.passed[direction] += n
	}
}

// listenLocked reopens the listening port after Refuse.
func (p *Proxy) listenLocked() {
	if p.ln != nil {
		return
	}
	if p.release != nil {
		p.release()
		p.release = nil
	}
	var ln net.Listener
	var err error
	for deadline := time.Now().Add(5 * time.Second); ; {
		if ln, err = net.Listen("tcp", p.addr); err == nil {
			break
		}
		if time.Now().After(deadline) {
			p.tb.Errorf("cannot listen again on %s: %v", p.addr, err)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.ln = ln
	p.wg.Add(1)
	go p.accept(ln)
}

func (p *Proxy) dropLocked() {
	for c := range p.conns {
		_ = c.Close()
	}
	clear(p.conns)
}

func (p *Proxy) close() {
	p.mu.Lock()
	p.closed = true
	if p.ln != nil {
		_ = p.ln.Close()
		p.ln = nil
	}
	if p.release != nil {
		p.release()
		p.release = nil
	}
	p.dropLocked()
	close(p.changed)
	p.changed = make(chan struct{})
	p.mu.Unlock()
	p.wg.Wait()
}

func (p *Proxy) state() (Mode, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return Cut, p.changed
	}
	return p.mode, p.changed
}

func (p *Proxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.mode.kind == modeCut || p.mode.kind == modeRefuse {
		return false
	}
	p.conns[c] = struct{}{}
	return true
}

func (p *Proxy) untrack(c net.Conn) {
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
	_ = c.Close()
}

func (p *Proxy) accept(ln net.Listener) {
	defer p.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		if !p.track(c) {
			_ = c.Close()
			continue
		}
		p.wg.Add(1)
		go p.serve(c)
	}
}

func (p *Proxy) serve(client net.Conn) {
	defer p.wg.Done()
	defer p.untrack(client)
	if m, _ := p.state(); m.kind == modeStall {
		// Hold the connection without dialling the server until the mode changes.
		for {
			m, changed := p.state()
			if m.kind != modeStall {
				break
			}
			<-changed
		}
	}
	server, err := net.DialTimeout("tcp", p.target, 5*time.Second)
	if err != nil {
		return
	}
	if !p.track(server) {
		_ = server.Close()
		return
	}
	defer p.untrack(server)
	done := make(chan struct{}, 2)
	last := &turn{}
	go func() { p.pipe(server, client, last, fromClient); done <- struct{}{} }()
	go func() { p.pipe(client, server, last, fromServer); done <- struct{}{} }()
	<-done
}

// pipe copies src to dst, chunk by chunk, applying the mode at each chunk.
func (p *Proxy) pipe(dst, src net.Conn, last *turn, direction int) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			p.sent(last, direction)
			if !p.forward(dst, buf[:n], direction) {
				_ = dst.Close()
				_ = src.Close()
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				_ = dst.Close()
			}
			return
		}
	}
}

// forward applies the mode to one chunk: false when the connection must end.
func (p *Proxy) forward(dst net.Conn, b []byte, direction int) bool {
	var waited <-chan struct{} // the mode under which the chunk has been late enough
	for len(b) > 0 {
		m, changed := p.state()
		if m.kind == modeDelay && waited != changed {
			select {
			case <-time.After(m.delay):
				waited = changed
			case <-changed:
			}
			continue
		}
		n, m, changed := p.take(direction, len(b))
		if n > 0 {
			if _, err := dst.Write(b[:n]); err != nil {
				return false
			}
			p.wrote(direction, n, changed)
			b = b[n:]
			continue
		}
		if m.kind == modeCut || m.kind == modeRefuse {
			return false
		}
		<-changed
	}
	return true
}
