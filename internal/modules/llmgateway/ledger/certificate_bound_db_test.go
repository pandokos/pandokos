package ledger

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCertificateBoundColumn is T-1348 (the ledger half; the record API and the export are read in
// internal/kernel/admin): usage_record.certificate_bound is written and read with its three values, true and false for
// a request authenticated by a token and NULL for any other, and the table refuses a value on a row of another
// principal kind.
func TestCertificateBoundColumn(t *testing.T) {
	t.Parallel()
	dbtest.Need0020(t)
	dbtest.EachMode(t, func(t *testing.T, d *dbtest.Database) {
		tid := d.SeedTenant(t, "ledger-bound")
		yes, no := true, false
		record := func(kind string, bound *bool, offset time.Duration) usage.Record {
			r := testutil.ValidRecord(tid)
			r.StartedAt = time.Now().UTC().Add(-time.Minute + offset).Truncate(time.Microsecond)
			r.ID = usage.NewID(r.StartedAt)
			r.PrincipalKind, r.CertificateBound = kind, bound
			return r
		}
		recs := []usage.Record{
			record("token", &yes, 0), record("token", &no, time.Second), record("token", nil, 2*time.Second),
			record("service_account", nil, 3*time.Second),
		}
		w, err := New(Options{DB: d.Open(t, store.RoleGateway), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), BufferSize: 10, BatchSize: 10, FlushInterval: 10 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		go w.Run(context.Background())
		for _, r := range recs {
			if w.Admit(r.TenantID) != nil {
				t.Fatal("Admit refused")
			}
			w.Record(r)
		}
		testutil.Eventually(t, 10*time.Second, "the records to be written", func() bool { return w.Stats().Written == int64(len(recs)) })
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		w.Close(cctx)

		rows, err := d.Super(t).Query(ctx30(t), `SELECT id, certificate_bound FROM pandokos.usage_record WHERE tenant_id = $1::uuid ORDER BY started_at`, tid.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		i := 0
		for rows.Next() {
			var id string
			var got *bool
			if err := rows.Scan(&id, &got); err != nil {
				t.Fatal(err)
			}
			want := recs[i]
			if id != want.ID {
				t.Fatalf("row %d is %s, want %s", i, id, want.ID)
			}
			switch {
			case want.CertificateBound == nil && got != nil:
				t.Errorf("row %d (%s): certificate_bound = %v, want NULL", i, want.PrincipalKind, *got)
			case want.CertificateBound != nil && (got == nil || *got != *want.CertificateBound):
				t.Errorf("row %d (%s): certificate_bound = %v, want %v", i, want.PrincipalKind, got, *want.CertificateBound)
			}
			i++
		}
		if i != len(recs) {
			t.Fatalf("%d rows, want %d", i, len(recs))
		}
	})

	t.Run("the constraint refuses a value on a row that is not a token's", func(t *testing.T) {
		d := dbtest.NewMigrated(t)
		tid := d.SeedTenant(t, "ledger-bound-constraint")
		insert := func(kind string, bound any) error {
			_, err := d.Super(t).Exec(ctx30(t), `INSERT INTO pandokos.usage_record (tenant_id, id, started_at, request_id, principal_kind, principal_id, provider, api_family, operation, model, outcome,
				duration_ms, input_source, output_source, cost_status, certificate_bound)
				VALUES ($1::uuid, pandokos.uuid_v7(), now(), md5(random()::text), $2, '0192f0f0-0000-7000-8000-0000000000a1', 'openai', 'openai', 'chat.completions', 'm', 'ok', 1, 'none', 'none', 'none', $3)`,
				tid.String(), kind, bound)
			return err
		}
		for _, bound := range []bool{true, false} {
			if err := insert("service_account", bound); err == nil {
				t.Errorf("a service_account row with certificate_bound = %v was accepted", bound)
			}
		}
		for name, bound := range map[string]any{"true": true, "false": false, "NULL": nil} {
			if err := insert("token", bound); err != nil {
				t.Errorf("a token row with certificate_bound = %s: %v", name, err)
			}
		}
		if err := insert("service_account", nil); err != nil {
			t.Errorf("a service_account row with no value: %v", err)
		}
	})
}
