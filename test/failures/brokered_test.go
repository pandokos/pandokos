//go:build failures

package failures

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// externalTimeout is how long the external API has to send the headers of an answer.
const externalTimeout = 2 * time.Second

// externalAPI is the API behind the connections, reached through a proxy: /hang never answers, /half sends the
// beginning of an answer and waits, anything else is answered.
type externalAPI struct {
	proxy    *valkeytest.Proxy
	received atomic.Int64
	hanging  atomic.Int64
}

func newExternalAPI(t *testing.T) *externalAPI {
	t.Helper()
	a := &externalAPI{}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.received.Add(1)
		switch r.URL.Path {
		case "/hang":
			a.hanging.Add(1)
		case "/half":
			_, _ = io.WriteString(w, "first half")
			_ = http.NewResponseController(w).Flush()
		default:
			_, _ = io.WriteString(w, "external")
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	a.proxy = valkeytest.NewProxy(t, hostOf(t, srv.URL))
	return a
}

// connectionUser gives the tenant a connection to the API and returns the key of an account that may call it.
func (w *world) connectionUser(tn *fixture.Tenant, api *externalAPI) string {
	tb := w.tb
	tb.Helper()
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		tb.Fatal(err)
	}
	value := "external-" + hex.EncodeToString(random)
	w.inst.Canaries.Add(value)
	account := fixture.IDOf(tb, w.cli(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "connection-user", "adapter"))
	file := filepath.Join(tb.TempDir(), "adapter.key")
	w.cli(tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", account, "--key-out", file)
	key := fixture.ReadTrim(file)
	w.inst.Canaries.Add(key)
	w.cli(tn.Admin, "connection", "create", "--tenant", tn.ID, "--base-url", "http://"+api.proxy.Addr(), "--private",
		"--scheme", "bearer", "--all-service-accounts", "crm")
	w.cli(tn.Admin, "connection", "set-credential", "--tenant", tn.ID, "--secret-file", testutil.WriteSecret(tb, "external", value), "crm")
	return key
}

const brokeredPath = "/-/connections/crm/"

// calls is the number of records of the brokered call with the request ID.
func (w *world) calls(requestID string) (n int) {
	w.tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := w.db.Super(w.tb).QueryRow(ctx, `SELECT count(*) FROM pandokos.connection_call WHERE request_id = $1`, requestID).Scan(&n); err != nil {
		w.tb.Fatal(err)
	}
	return n
}

// TestBrokeredCallFails: the external API is refused, silent, slow and cut in the middle of a body, then the
// database is refused. Each call ends with its answer and has one record; a silent API holds no more than the
// share of its tenant; nothing is sent without its record.
func TestBrokeredCallFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, instance.BrokerEnv()...)
	api := newExternalAPI(t)
	first, second := w.connectionUser(w.first, api), w.connectionUser(w.second, api)
	p := w.serve("PANDOKOS_CREDENTIAL_BROKER_CALL_TIMEOUT="+externalTimeout.String(),
		"PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT_PER_TENANT=2")
	defer p.Stop(t)
	client := newClient()
	one := func(key, path string) answer { return send(client, p, "adapter", key, brokeredPath+path, "") }
	const quick = externalTimeout
	recorded := func(t *testing.T, what string, a answer) {
		t.Helper()
		if n := w.calls(a.requestID); n != 1 {
			t.Errorf("%s: %d records of the call, want 1", what, n)
		}
	}
	served := func(t *testing.T, what, key string) {
		t.Helper()
		a := one(key, "items")
		expect(t, what, a, http.StatusOK, "", "", quick)
		recorded(t, what, a)
	}
	served(t, "before the failure", first)

	t.Run("refused", func(t *testing.T) {
		api.proxy.Set(valkeytest.Refuse)
		defer api.proxy.Set(valkeytest.Pass)
		before := api.received.Load()
		a := one(first, "items")
		expect(t, "refused", a, http.StatusBadGateway, "upstream_unreachable", "", quick)
		recorded(t, "refused", a)
		if n := api.received.Load() - before; n != 0 {
			t.Errorf("the API received %d calls", n)
		}
		api.proxy.Set(valkeytest.Pass)
		served(t, "after the refusal", first)
	})

	for name, mode := range map[string]valkeytest.Mode{"silent": valkeytest.Stall, "slow": valkeytest.Delay(externalTimeout + time.Second)} {
		t.Run(name, func(t *testing.T) {
			api.proxy.Set(mode)
			defer api.proxy.Set(valkeytest.Pass)
			a := one(first, "items")
			expect(t, name, a, http.StatusGatewayTimeout, "upstream_timeout", "", externalTimeout+2*time.Second)
			if a.took < externalTimeout {
				t.Errorf("the call ended after %v, before its timeout", a.took)
			}
			recorded(t, name, a)
			api.proxy.Set(valkeytest.Pass)
			served(t, "after it", first)
		})
	}

	t.Run("the share of a tenant", func(t *testing.T) {
		// A process of its own, whose calls hang for long enough that the two are still there however slow the
		// machine is.
		const hangTimeout = 10 * time.Second
		p := w.start(t, "PANDOKOS_CREDENTIAL_BROKER_CALL_TIMEOUT="+hangTimeout.String(),
			"PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT_PER_TENANT=2")
		defer p.Stop(t)
		one := func(key, path string) answer { return send(client, p, "adapter", key, brokeredPath+path, "") }
		served := func(t *testing.T, what, key string) {
			t.Helper()
			a := one(key, "items")
			expect(t, what, a, http.StatusOK, "", "", hangTimeout)
			recorded(t, what, a)
		}
		hung := make(chan answer, 2)
		before := api.hanging.Load()
		for range 2 {
			go func() { hung <- one(first, "hang") }()
		}
		testutil.Eventually(t, 10*time.Second, "two calls at the API", func() bool { return api.hanging.Load() == before+2 })
		received := api.received.Load()
		third := one(first, "items")
		expect(t, "a third call of the tenant", third, http.StatusServiceUnavailable, "unavailable", "1", hangTimeout)
		// The two have not ended: the third did not wait for one of them.
		if n := len(hung); n != 0 {
			t.Errorf("%d of the two calls ended before the third was answered", n)
		}
		if n := api.received.Load() - received; n != 0 {
			t.Errorf("the refused call reached the API")
		}
		served(t, "another tenant meanwhile", second)
		for range 2 {
			a := <-hung
			expect(t, "a call that hangs", a, http.StatusGatewayTimeout, "upstream_timeout", "", hangTimeout+2*time.Second)
			recorded(t, "a call that hangs", a)
		}
		served(t, "the share is free again", first)
	})

	t.Run("cut in a body", func(t *testing.T) {
		defer api.proxy.Set(valkeytest.Pass)
		resp, err := request(p, client, first, brokeredPath+"half", "")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		buf := make([]byte, len("first half"))
		if _, err := io.ReadFull(resp.Body, buf); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d, %v", resp.StatusCode, err)
		}
		start := time.Now()
		api.proxy.Set(valkeytest.Cut)
		rest, err := io.ReadAll(resp.Body)
		if !errors.Is(err, io.ErrUnexpectedEOF) || len(rest) != 0 || strings.TrimSpace(string(buf)) != "first half" {
			t.Errorf("the end of the cut answer: %d bytes more, %v, want a broken end", len(rest), err)
		}
		if took := time.Since(start); took > quick {
			t.Errorf("the answer ended %v after the cut", took)
		}
		if n := w.calls(resp.Header.Get("X-Pandokos-Request-Id")); n != 1 {
			t.Errorf("%d records of the call, want 1", n)
		}
		api.proxy.Set(valkeytest.Pass)
		served(t, "after the cut", first)
	})

	t.Run("the database is refused", func(t *testing.T) {
		defer w.postgres.Set(valkeytest.Pass)
		w.postgres.Set(valkeytest.Refuse)
		before := api.received.Load()
		for range 3 { // the connection and the principal are cached: the record is what cannot be written
			expect(t, "without the database", one(first, "items"), http.StatusServiceUnavailable, "unavailable", "5", 3*time.Second)
		}
		if n := api.received.Load() - before; n != 0 {
			t.Errorf("the API received %d calls that have no record", n)
		}
		w.postgres.Set(valkeytest.Pass)
		testutil.Eventually(t, 30*time.Second, "a call served after the failure", func() bool { return one(first, "items").status == http.StatusOK })
	})

	requireLog(t, p, "brokered call")
	if w.counter(p, "pandokos_broker_errors_total") == 0 {
		t.Error("no error of the broker is counted")
	}
}
