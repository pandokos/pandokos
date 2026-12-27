package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// The process gives the gateway the turn of the calls that read what is not cached: with one place, a call that
// cannot have it in time is refused before it reads, and counted.
func TestGatewayCallsReadInTheirTurn(t *testing.T) {
	d := dbtest.NewMigrated(t)
	p, _, metrics := metricsServe(t, d, "gateway,worker", "PANDOKOS_DATABASE_GATEWAY_MAX_CONNECTIONS=1")
	address := p.listening(t, "inference")["inference"]

	// Nothing can be read of a key while this transaction is open.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := d.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `LOCK TABLE pandokos.virtual_key, pandokos.virtual_key_directory IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	// A call with a key that is in no cache.
	call := func() {
		key, _, _, err := authn.Generate(authn.KindTenant)
		if err != nil {
			t.Error(err)
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+address+"/openai/v1/chat/completions",
			strings.NewReader(`{"model":"m","messages":[]}`))
		if err != nil {
			t.Error(err)
			return
		}
		req.Header.Set("Authorization", "Bearer "+key.Reveal())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		_ = resp.Body.Close()
	}
	refused := func() bool {
		for _, l := range strings.Split(metrics(), "\n") {
			if strings.HasPrefix(l, "pandokos_gateway_first_reads_refused_total") {
				return !strings.HasSuffix(l, " 0")
			}
		}
		return false
	}

	// The first call holds the place for as long as its reads may take, which is what the next ones are told.
	call()
	held := make(chan struct{})
	go func() { defer close(held); call() }()
	testutil.Eventually(t, 4*time.Second, "a read that waits", func() bool {
		var n int
		err := d.Super(t).QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
		return err == nil && n > 0
	})
	call()
	if !refused() {
		t.Error("no call was refused its turn: the gateway reads without one")
	}
	<-held
}
