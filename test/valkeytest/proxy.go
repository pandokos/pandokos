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
	kind  int
	delay time.Duration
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

const (
	modePass = iota
	modeRefuse
	modeCut
	modeStall
	modeDelay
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
	go func() { p.pipe(server, client); done <- struct{}{} }()
	go func() { p.pipe(client, server); done <- struct{}{} }()
	<-done
}

// pipe copies src to dst, chunk by chunk, applying the mode at each chunk.
func (p *Proxy) pipe(dst, src net.Conn) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 && !p.forward(dst, buf[:n]) {
			_ = dst.Close()
			_ = src.Close()
			return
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
func (p *Proxy) forward(dst net.Conn, b []byte) bool {
	for {
		m, changed := p.state()
		switch m.kind {
		case modeCut, modeRefuse:
			return false
		case modeStall:
			<-changed
			continue
		case modeDelay:
			select {
			case <-time.After(m.delay):
			case <-changed:
				continue
			}
		}
		_, err := dst.Write(b)
		return err == nil
	}
}
