package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// BenchmarkPlatformUsageReport measures pandokos.platform_usage_report over 2 000 tenants in 20 organizations with 30 days
// of hourly rollups (risk R-6 of sprint 13.3: above 5 s is a finding). Run with -bench PlatformUsageReport -benchtime 1x.
func BenchmarkPlatformUsageReport(b *testing.B) {
	const orgs, perOrg, days = 20, 100, 30
	d := dbtest.NewMigrated(b)
	admin := d.Open(b, store.RoleAdmin)
	c := d.Super(b)
	ctx := context.Background()
	for o := 0; o < orgs; o++ {
		org := dbtest.NewOrganization(b, d)
		if _, err := c.Exec(ctx, `WITH t AS (INSERT INTO pandokos.tenant (name) SELECT 'bench-' || $1::int || '-' || i FROM generate_series(1, $2::int) i RETURNING id),
			a AS (UPDATE pandokos.tenant SET state = 'active' WHERE id IN (SELECT id FROM t))
			INSERT INTO pandokos.organization_tenant (tenant_id, organization_id) SELECT id, $3::uuid FROM t`, o, perOrg, org.String()); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := c.Exec(ctx, `INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id, currency,
			price_source, outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
			estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
		SELECT l.tenant_id, h, '', '', '', 'openai', 'bench-' || (h::date - now()::date) % 3, '', 'EUR', '', '', true, 3, 10, 5, 0, 0, 0, 0, 0, 0.1, 3, 0
		  FROM pandokos.organization_tenant l, generate_series(date_trunc('day', now()) - make_interval(days => $1), date_trunc('day', now()) - interval '1 hour', interval '1 hour') h`, days); err != nil {
		b.Fatal(err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) SELECT tenant_id, now() FROM pandokos.organization_tenant`); err != nil {
		b.Fatal(err)
	}
	to := time.Now().UTC().Truncate(24 * time.Hour)
	from := to.AddDate(0, 0, -days)
	for _, period := range []string{"day", "total"} {
		b.Run(period, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				rows := 0
				err := admin.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
					r, err := tx.Query(ctx, `SELECT count(*) FROM pandokos.platform_usage_report($1, $2, $3, NULL)`, from, to, period)
					if err != nil {
						return err
					}
					defer r.Close()
					for r.Next() {
						if err := r.Scan(&rows); err != nil {
							return err
						}
					}
					return r.Err()
				})
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(rows), "rows")
			}
		})
	}
}
