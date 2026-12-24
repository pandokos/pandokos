//go:build a0

// Trial A0 of sprint 16.4: what one row of the audit log costs on the gateway path. A function with the rights of
// its owner appends one row to the chain of a tenant, as record_auth_failure does (kernel 0005 and 0016), with 20
// tokens as its detail; the gateway role calls it. It is not a migration and nothing of the product uses it.
//
//	PANDOKOS_TEST_DATABASE_URL=... go test -tags a0 -run TestAuditRow -v -timeout 60m ./experiments/pseudonymization/a0/audit/
package a0_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

const function = `
CREATE FUNCTION pandokos.a0_record_restoration(p_tenant uuid, p_request_id text, p_account text, p_scope uuid,
                                               p_operation text, p_tokens text[]) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
BEGIN
    IF p_tenant IS DISTINCT FROM (SELECT pandokos.current_tenant_id())
       OR p_request_id !~ '^[0-9a-f]{32}$' OR pg_catalog.cardinality(p_tokens) NOT BETWEEN 1 AND 200
       OR EXISTS (SELECT 1 FROM pg_catalog.unnest(p_tokens) t WHERE t !~ '^<[A-Z][A-Z0-9_: ]{0,110}>$') THEN
        RAISE EXCEPTION 'invalid restoration record' USING ERRCODE = 'check_violation';
    END IF;
    INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_id, action, resource_type, resource_id,
                                      outcome, request_id, detail)
    VALUES (p_tenant, 'service_account', p_account, 'pseudonymization.restore', 'pseudonymization_scope',
            p_scope::text, 'success', p_request_id,
            pg_catalog.jsonb_build_object('operation', p_operation, 'tokens', pg_catalog.to_jsonb(p_tokens)));
    PERFORM pandokos.definer_settings_restore(v_settings);
END
$$;
REVOKE ALL ON FUNCTION pandokos.a0_record_restoration(uuid, text, text, uuid, text, text[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pandokos.a0_record_restoration(uuid, text, text, uuid, text, text[]) TO pandokos_gateway;
`

const (
	account = "00000000-0000-4000-8000-000000000001"
	scope   = "00000000-0000-4000-8000-000000000002"
)

var waited time.Duration // of the 20 minutes the whole trial may wait for a quiet machine

// load gives the load of the last minute, after waiting for one under 2.5 while there is time left to wait.
func load(t *testing.T) string {
	for {
		b, err := os.ReadFile("/proc/loadavg")
		if err != nil {
			t.Fatal(err)
		}
		f := strings.Fields(string(b))
		one, _ := strconv.ParseFloat(f[0], 64)
		if one < 2.5 || waited >= 20*time.Minute {
			return f[0]
		}
		time.Sleep(10 * time.Second)
		waited += 10 * time.Second
	}
}

func TestAuditRow(t *testing.T) {
	seconds := 30 * time.Second
	runs, _ := strconv.Atoi(os.Getenv("A0_RUNS"))
	if runs == 0 {
		runs = 3
	}
	d := dbtest.NewMigrated(t)
	if _, err := d.Super(t).Exec(context.Background(), function); err != nil {
		t.Fatal(err)
	}
	var settings string
	if err := d.Super(t).QueryRow(context.Background(),
		`SELECT current_setting('fsync') || ' ' || current_setting('synchronous_commit') || ' ' || current_setting('full_page_writes')`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	t.Logf("fsync, synchronous_commit, full_page_writes: %s", settings)
	tenants := d.SeedTenants(t, "a0", 8)
	tokens := make([]string, 20)
	for i := range tokens {
		tokens[i] = fmt.Sprintf("<PERSON_%d>", i+1)
	}
	db := d.OpenSized(t, store.RoleGateway, 64)
	for run := 1; run <= runs; run++ {
		for _, over := range []int{1, 8} {
			for _, callers := range []int{1, 8, 32, 64} {
				before := load(t)
				took, elapsed := call(t, db, tenants[:over], callers, tokens, seconds)
				slices.Sort(took)
				at := func(p int) float64 {
					return float64(took[min(len(took)-1, len(took)*p/100)].Microseconds()) / 1000
				}
				t.Logf("run %d tenants %d callers %d rows/s %.0f p50 %.1f p95 %.1f p99 %.1f load %s",
					run, over, callers, float64(len(took))/elapsed.Seconds(), at(50), at(95), at(99), before)
			}
		}
	}
	t.Logf("waited for a quiet machine: %s", waited)
}

// call makes callers call the function, one after the other each, for d. With more tenants than one each caller
// takes them in turn, starting from its own.
func call(t *testing.T, db *store.DB, tenants []tenant.ID, callers int, tokens []string, d time.Duration) ([]time.Duration, time.Duration) {
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		all    []time.Duration
		failed error
	)
	start := time.Now()
	deadline := start.Add(d)
	for c := range callers {
		wg.Go(func() {
			var mine []time.Duration
			var err error
			for n := c; time.Now().Before(deadline) && err == nil; n++ {
				id := tenants[n%len(tenants)]
				began := time.Now()
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err = db.WithTenant(ctx, id, func(ctx context.Context, tx store.Tx) error {
					_, err := tx.Exec(ctx, `SELECT pandokos.a0_record_restoration($1::uuid, $2, $3, $4::uuid, $5, $6::text[])`,
						id.String(), fmt.Sprintf("%032x", n), account, scope, "messages", tokens)
					return err
				})
				cancel()
				mine = append(mine, time.Since(began))
			}
			mu.Lock()
			defer mu.Unlock()
			all = append(all, mine...)
			failed = errors.Join(failed, err)
		})
	}
	wg.Wait()
	if failed != nil {
		t.Fatal(failed)
	}
	return all, time.Since(start)
}
