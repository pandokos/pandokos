// Package boundtest is for the tests of the bounds of the reads of the request path (lookup.Start): a
// database that never answers, and the check that a read returns when its bound is spent. It needs no database.
// It is apart from test/dbtest, which imports packages whose tests use it.
package boundtest

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
)

// SilentStore is a store whose server accepts connections and never says anything: a database that no network
// error gives away. It needs no database.
func SilentStore(tb testing.TB, role store.Role, maxConns int) *store.DB {
	tb.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	var (
		mu    sync.Mutex
		conns []net.Conn
	)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	db, err := store.Open(store.Options{
		Conn: store.ConnOptions{Host: "127.0.0.1", Port: addr.Port, Database: "silent", User: "silent", Password: secret.New("unused"),
			TLSMode: "disable", ConnectTimeout: time.Minute},
		Role: role, MaxConns: maxConns, Migrations: []migrate.Migration{{}},
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close() // first: the pool waits for the connections it is making
		}
		mu.Unlock()
		db.Close()
	})
	return db
}

// Bounded calls read in a stage of the request path (lookup.Start) whose caller would wait three times
// as long, and requires read to return when the stage is spent. It returns the error of read.
func Bounded(tb testing.TB, what string, read func(ctx context.Context) error) error {
	tb.Helper()
	parent, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
	defer cancel()
	return Within(tb, what, func() error { return read(lookup.Start(parent)) })
}

// Within requires read to return after lookup.Timeout, within a second of it, and returns its error.
func Within(tb testing.TB, what string, read func() error) error {
	tb.Helper()
	start := time.Now()
	err := read()
	if took := time.Since(start); took < lookup.Timeout-100*time.Millisecond || took > lookup.Timeout+time.Second {
		tb.Errorf("%s returned after %v, want %v", what, took.Round(time.Millisecond), lookup.Timeout)
	}
	return err
}
