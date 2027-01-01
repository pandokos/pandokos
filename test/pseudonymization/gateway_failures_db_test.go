package pseudonymization_test

// What fails while a call is protected: each failure is a refusal and nothing reaches the provider.

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// T-2057 and T-2069: every row of the failures of the design.
func TestGatewayDependencyFails(t *testing.T) {
	t.Parallel()
	g := newGateway(t, "PANDOKOS_CACHE_PRINCIPAL_TTL=1s", "PANDOKOS_CACHE_DATA_KEY_TTL=1s", "PANDOKOS_CACHE_CREDENTIAL_TTL=60s")
	a := g.bound(t, obj{"kinds": []string{"email", "person"}, "terms": terms("PROJECT", "Aurora"), "scope_required": false})
	g.ai.people("Zelmira Quantobelli")
	g.ai.emails(append(addresses(1, 16), address(900))...)
	n := 0
	call := func(t *testing.T) reply {
		n++
		return g.call(t, a, chatPath, bodyFor(chatPath, "Zelmira Quantobelli scrive a "+address(n), false), scopeHeader, "fail")
	}
	ok := func(t *testing.T, what string) {
		t.Helper()
		g.served(t, what, call(t), "Zelmira", "@esempio")
	}
	ok(t, "with everything up")

	refusal := func(name string, break_ func() (repair func())) {
		t.Run(name, func(t *testing.T) {
			repair := break_()
			defer repair()
			time.Sleep(1500 * time.Millisecond) // the age of what the process remembers
			before := g.up.count()
			r := call(t)
			g.unavailable(t, name, r, before)
			if r.status == http.StatusServiceUnavailable && r.header.Get("Retry-After") != "5" {
				t.Errorf("Retry-After is %q", r.header.Get("Retry-After"))
			}
		})
	}
	revoked := func(privilege, object string) func() func() {
		return func() func() { return g.revoke(t, privilege, object) }
	}
	refusal("the policy cannot be read", revoked("SELECT", "pandokos.pseudonymization_binding"))
	refusal("the vault cannot be read", revoked("SELECT", "pandokos.pseudonymization_scope"))
	refusal("the vault cannot be written", revoked("INSERT", "pandokos.pseudonymization_entry"))
	refusal("the tables of the module are missing", func() func() {
		g.super(t, `ALTER TABLE pandokos.pseudonymization_policy RENAME TO test_away`)
		return func() { g.super(t, `ALTER TABLE pandokos.test_away RENAME TO pseudonymization_policy`) }
	})
	refusal("the recognizer is away", func() func() {
		g.ai.fail(http.StatusInternalServerError)
		return func() { g.ai.fail(0) }
	})
	// The text is new at each call, so the answers kept in memory do not serve it.
	refusal("the lock of the scope is not had in time", func() func() {
		tx, err := g.api.Super(t).Begin(ctxFor(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctxFor(t), `SELECT 1 FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid FOR UPDATE`, g.tid); err != nil {
			t.Fatal(err)
		}
		return func() { _ = tx.Rollback(context.Background()) }
	})
	refusal("a stored value does not open", func() func() {
		g.super(t, `CREATE TABLE pandokos.test_sealed AS SELECT id, sealed FROM pandokos.pseudonymization_entry`)
		g.d.SuperExecReplica(t, "break the values", `UPDATE pandokos.pseudonymization_entry
			SET sealed = set_byte(sealed, octet_length(sealed) - 1, get_byte(sealed, octet_length(sealed) - 1) # 1)`)
		return func() {
			g.d.SuperExecReplica(t, "mend the values", `UPDATE pandokos.pseudonymization_entry e SET sealed = s.sealed
				FROM pandokos.test_sealed s WHERE s.id = e.id`)
			g.super(t, `DROP TABLE pandokos.test_sealed`)
		}
	})
	refusal("the policy cannot be opened", func() func() {
		flip := `UPDATE pandokos.pseudonymization_policy
			SET sealed = set_byte(sealed, octet_length(sealed) - 1, get_byte(sealed, octet_length(sealed) - 1) # 1) WHERE sealed IS NOT NULL`
		g.d.SuperExecReplica(t, "break the policy", flip)
		return func() { g.d.SuperExecReplica(t, "mend the policy", flip) }
	})
	// The provider's credential stays in memory for its own age; the data key does not.
	refusal("the data key cannot be opened", func() func() {
		flip := `UPDATE pandokos.tenant_data_key
			SET wrapped_key = set_byte(wrapped_key, octet_length(wrapped_key) - 1, get_byte(wrapped_key, octet_length(wrapped_key) - 1) # 1)
			WHERE tenant_id = '` + g.tid + `'`
		g.d.SuperExecReplica(t, "break the key", flip)
		return func() { g.d.SuperExecReplica(t, "mend the key", flip) }
	})
	t.Run("a tenant at its number of scopes", func(t *testing.T) {
		g.super(t, `UPDATE pandokos.pseudonymization_settings SET scopes = 1000000 WHERE tenant_id = $1::uuid`, g.tid)
		before := g.up.count()
		r := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(900), false), scopeHeader, "one-more")
		g.refusedCall(t, "a scope more", r, before, http.StatusRequestEntityTooLarge, "protection_limit")
	})
	t.Run("a value longer than its kind allows", func(t *testing.T) {
		long := "Qor " + strings.Repeat("vandelmar", 70)
		g.ai.people(long)
		before := g.up.count()
		r := g.call(t, a, chatPath, bodyFor(chatPath, long, false))
		g.refusedCall(t, "a long value", r, before, 422, "content_not_protectable")
	})
}

// T-2058: a caller that goes away while the call is protected, and during a stream.
func TestGatewayClientGoesAway(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.emails(address(1), address(2))

	t.Run("during the protection", func(t *testing.T) {
		g.ai.slow(time.Second) // a text of this length takes over a minute
		defer g.ai.slow(0)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			if res, err := g.request(ctx, g.proc, a, chatPath, bodyFor(chatPath, strings.Repeat("testo ", 20), false), scopeHeader, "gone"); err == nil {
				_ = res.Body.Close()
			}
		}()
		testutil.Eventually(t, 10*time.Second, "the recognizer is asked", func() bool { return len(g.ai.asked()) > 0 })
		cancel()
		<-done
		testutil.Eventually(t, 5*time.Second, "the request to the recognizer ends", func() bool {
			g.ai.mu.Lock()
			defer g.ai.mu.Unlock()
			return g.ai.inFlight == 0
		})
		if g.up.count() != 0 {
			t.Error("the provider was called for a caller that went away")
		}
	})

	// stall answers a stream with the first token of the request and then waits.
	stall := func(ended chan<- struct{}, release <-chan struct{}) {
		g.up.answer(func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
			s := sse{w}
			s.start()
			s.send("", obj{"id": "c", "object": "chat.completion.chunk", "created": 1, "model": chatModel,
				"choices": []obj{{"index": 0, "finish_reason": nil, "delta": obj{"role": "assistant", "content": "<EMAIL_1> poi "}}}})
			select {
			case <-r.Context().Done():
				ended <- struct{}{}
			case <-release:
				s.send("", obj{"id": "c", "object": "chat.completion.chunk", "created": 1, "model": chatModel,
					"choices": []obj{{"index": 0, "finish_reason": "stop", "delta": obj{}}}})
				s.send("", "[DONE]")
			}
			return true
		})
	}
	readUntil := func(t *testing.T, res *http.Response, want string) {
		t.Helper()
		var seen []byte
		buf := make([]byte, 512)
		for !strings.Contains(string(seen), want) {
			n, err := res.Body.Read(buf)
			seen = append(seen, buf[:n]...)
			if err != nil {
				t.Fatalf("the stream ended before the restored value (%v)", err)
			}
		}
	}

	t.Run("during a stream", func(t *testing.T) {
		ended := make(chan struct{}, 1)
		stall(ended, make(chan struct{}))
		before := len(g.auditRows(t))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		res, err := g.request(ctx, g.proc, a, chatPath, bodyFor(chatPath, "scrivi a "+address(1), true))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("status %d", res.StatusCode)
		}
		g.leftInClear(t, address(1))
		readUntil(t, res, address(1))
		cancel()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Error("the request to the provider did not end")
		}
		var rows []string
		soon(t, func() bool { rows = g.restorationRows(t, before); return len(rows) > 0 })
		if len(rows) != 1 {
			t.Errorf("%d audit rows for what was written before the caller went away, want 1", len(rows))
		}
	})

	t.Run("a database that does not answer does not hold the end of a stream", func(t *testing.T) {
		release := make(chan struct{})
		stall(make(chan struct{}, 1), release)
		b := g.bound(t, emails())
		res, err := g.request(context.Background(), g.proc, b, chatPath, bodyFor(chatPath, "scrivi a "+address(2), true))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		g.leftInClear(t, address(2))
		readUntil(t, res, address(2))
		tx, err := g.api.Super(t).Begin(ctxFor(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := tx.Exec(ctxFor(t), `LOCK TABLE pandokos.audit_event IN EXCLUSIVE MODE`); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		close(release)
		_, _ = io.Copy(io.Discard, res.Body)
		u := g.records(t, b, 1)[0]
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("the call ended after %v", took)
		}
		if u.Audited == nil || *u.Audited {
			t.Error("the record does not say that the row was not written")
		}
	})
}

// T-2059: more new values than a call may add, and a full scope.
func TestGatewayLimitsOfValues(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, emails())
	g.ai.emails(slices.Concat([]string{address(1)}, addresses(1000, 2001), addresses(5000, 2000))...)
	entries := func() int {
		return g.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, g.tid)
	}

	t.Run("2001 new values write nothing", func(t *testing.T) {
		values := addresses(1000, 2001)
		had, before := entries(), g.up.count()
		r := g.call(t, a, chatPath, bodyFor(chatPath, strings.Join(values, " "), false), scopeHeader, "cap")
		g.refusedCall(t, "2001 new values", r, before, http.StatusRequestEntityTooLarge, "protection_limit")
		if n := entries(); n != had {
			t.Errorf("%d entries were written by a refused call", n-had)
		}
	})

	t.Run("2000 new values pass", func(t *testing.T) {
		values := addresses(5000, 2000)
		g.served(t, "2000 new values", g.call(t, a, chatPath, bodyFor(chatPath, strings.Join(values, " "), false), scopeHeader, "cap"), values...)
	})

	t.Run("a full scope", func(t *testing.T) {
		g.fill(t, "full", 10000)
		had, before := entries(), g.up.count()
		r := g.call(t, a, chatPath, bodyFor(chatPath, "scrivi a "+address(1), false), scopeHeader, "full")
		g.refusedCall(t, "a full scope", r, before, http.StatusRequestEntityTooLarge, "protection_limit")
		if n := entries(); n != had {
			t.Errorf("%d entries were written by a refused call", n-had)
		}
	})
}
