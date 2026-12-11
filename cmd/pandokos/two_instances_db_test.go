package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestPurgeTwoInstances is T-1202: two purges at once, 20 rounds each, remove the expired sessions and
// idempotency keys and keep the live ones, with no error.
func TestPurgeTwoInstances(t *testing.T) {
	d := dbtest.NewMigrated(t)
	cfg := config.Defaults()
	idle := time.Duration(cfg.Auth.Session.IdleTimeout)
	logs := &testutil.LogBuffer{}

	seed := func(name string) string {
		u := d.PlatformUser(t, name, nil)
		hash := make([]byte, 32)
		_, _ = rand.Read(hash)
		return d.Session(t, u.ID, "local", hash, time.Hour)
	}
	for i := range 6 {
		seed(fmt.Sprintf("live.%d", i))
	}
	for i := range 8 {
		expired, idled := seed(fmt.Sprintf("expired.%d", i)), seed(fmt.Sprintf("idle.%d", i))
		d.Age(t, "user_session", "id = '"+expired+"'::uuid", 13*time.Hour, "created_at", "last_used_at", "expires_at")
		d.Age(t, "user_session", "id = '"+idled+"'::uuid", idle+time.Hour, "last_used_at")
	}
	key := func(name string, expires string) {
		if _, err := d.Super(t).Exec(context.Background(), `INSERT INTO pandokos.idempotency_key (principal_kind, principal_id, key, operation, salt, request_hash, locked_until, expires_at)
			VALUES ('user', 'p', $1, 'op', decode(repeat('ab', 16), 'hex'), decode(repeat('cd', 32), 'hex'), now() `+expires+`, now() `+expires+`)`, name); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 5 {
		key(fmt.Sprintf("live-%d", i), "+ interval '1 day'")
		key(fmt.Sprintf("old-%d", i), "- interval '2 days'")
	}

	mk := func() *people {
		p, err := newPeople(cfg, d.Open(t, store.RoleAdmin))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := mk(), mk()
	loud := slog.New(slog.NewJSONHandler(logs, nil))
	failing := func(p *people) error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		p.purgeOnce(ctx, loud)
		return nil
	}
	testutil.Concurrently(t, 20, func(int) error { return failing(a) }, func(int) error { return failing(b) })

	if n := logs.Find(t, "purge failed"); len(n) != 0 {
		t.Errorf("%d purge failures: %v", len(n), n)
	}
	if n := d.Count(t, `SELECT count(*) FROM pandokos.user_session`); n != 6 {
		t.Errorf("%d sessions remain, want the 6 live ones (the expired and the idle ones are gone)", n)
	}
	if n := d.Count(t, `SELECT count(*) FROM pandokos.idempotency_key WHERE key LIKE 'live-%'`); n != 5 {
		t.Errorf("%d live idempotency keys remain, want 5", n)
	}
	if n := d.Count(t, `SELECT count(*) FROM pandokos.idempotency_key WHERE key LIKE 'old-%'`); n != 0 {
		t.Errorf("%d expired idempotency keys remain, want none", n)
	}
	if n, ok := a.sessionsOpen(); !ok || n != 6 {
		t.Errorf("the first instance counts %d open sessions (%v), want 6", n, ok)
	}
}
