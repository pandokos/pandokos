package valkeytest

import (
	"errors"
	"io"
	"net"
	"syscall"
	"testing"
	"time"
)

func echoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer func() { _ = c.Close() }(); _, _ = io.Copy(c, c) }()
		}
	}()
	return ln.Addr().String()
}

func roundTrip(c net.Conn, d time.Duration) error {
	_ = c.SetDeadline(time.Now().Add(d))
	if _, err := c.Write([]byte("ping")); err != nil {
		return err
	}
	buf := make([]byte, 4)
	_, err := io.ReadFull(c, buf)
	return err
}

// TestProxyModes walks the modes of the proxy against an echo server.
func TestProxyModes(t *testing.T) {
	t.Parallel()
	p := NewProxy(t, echoServer(t))
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := roundTrip(c, time.Second); err != nil {
		t.Fatalf("pass: %v", err)
	}

	p.Set(Delay(150 * time.Millisecond))
	began := time.Now()
	if err := roundTrip(c, 3*time.Second); err != nil {
		t.Fatalf("delay: %v", err)
	}
	if d := time.Since(began); d < 150*time.Millisecond {
		t.Errorf("delay: the round trip took %v", d)
	}

	p.Set(Stall)
	if err := roundTrip(c, 200*time.Millisecond); err == nil {
		t.Fatal("stall: the round trip completed")
	}
	p.Set(Pass)
	c2, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c2.Close() }()
	if err := roundTrip(c2, time.Second); err != nil {
		t.Fatalf("pass after stall: %v", err)
	}

	p.Set(Cut)
	if err := roundTrip(c2, time.Second); err == nil {
		t.Fatal("cut: the open connection still works")
	}
	if c3, err := net.Dial("tcp", p.Addr()); err == nil {
		if err := roundTrip(c3, time.Second); err == nil {
			t.Error("cut: a new connection works")
		}
		_ = c3.Close()
	}

	p.Set(Refuse)
	if c4, err := net.DialTimeout("tcp", p.Addr(), time.Second); err == nil {
		_ = c4.Close()
		t.Error("refuse: the port accepted a connection")
	}
	p.Set(Pass)
	c5, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("pass after refuse: %v", err)
	}
	defer func() { _ = c5.Close() }()
	if err := roundTrip(c5, time.Second); err != nil {
		t.Fatalf("pass after refuse: %v", err)
	}
}

func TestProxyRefuseKeepsPort(t *testing.T) {
	p := NewProxy(t, echoServer(t))
	p.Set(Refuse)

	// Nobody else can take the port while it is refused, and a dial is refused.
	if ln, err := net.Listen("tcp", p.Addr()); err == nil {
		_ = ln.Close()
		t.Fatal("refuse: another listener bound the port")
	}
	_, err := net.DialTimeout("tcp", p.Addr(), time.Second)
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("refuse: dial error = %v, want connection refused", err)
	}

	p.Set(Pass)
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatalf("pass after refuse: %v", err)
	}
	defer func() { _ = c.Close() }()
	if err := roundTrip(c, time.Second); err != nil {
		t.Fatalf("pass after refuse: %v", err)
	}
}

// TestProxyHoldAndCounters: Hold lets through exactly the bytes it says in each direction, the rest follows when the
// mode changes, and a burst is counted each time the client begins to send.
func TestProxyHoldAndCounters(t *testing.T) {
	t.Parallel()
	p := NewProxy(t, echoServer(t))
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for range 3 {
		if err := roundTrip(c, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if n := p.Bursts(); n != 3 {
		t.Errorf("%d bursts after three round trips", n)
	}

	read := func(n int) string {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, n)
		if _, err := io.ReadFull(c, buf); err != nil {
			t.Fatal(err)
		}
		return string(buf)
	}
	silent := func(what string) {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if n, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatalf("%s: %d bytes more passed", what, n)
		}
	}
	p.Set(Hold(3, -1))
	if _, err := c.Write([]byte("abcdef")); err != nil {
		t.Fatal(err)
	}
	if got := read(3); got != "abc" {
		t.Errorf("held after 3 bytes of the client: %q", got)
	}
	silent("held for the client")
	if client, server := p.Passed(); client != 3 || server != 3 {
		t.Errorf("passed %d and %d bytes, want 3 and 3", client, server)
	}
	p.Set(Hold(-1, 1))
	if got := read(1); got != "d" {
		t.Errorf("held after 1 byte of the server: %q", got)
	}
	silent("held for the server")
	p.Set(Pass)
	if got := read(2); got != "ef" {
		t.Errorf("after the hold: %q", got)
	}
}
