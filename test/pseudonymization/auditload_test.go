// Package pseudonymization_test holds the tests of the pseudonymization module that run from outside it.
package pseudonymization_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

const (
	loadFor      = 20 * time.Second
	loadAccounts = 1000 // rows of each tenant in the table that is read
	loadRead     = 5    // rows that a transaction reads
)

type loadCallers struct {
	name    string // suffix of the reported metrics
	tenant  tenant.ID
	ids     []string
	callers int
}

// BenchmarkAuditedRestoreLoad is T-1962: what one row of the audit log costs a transaction that only reads, when the
// calls of one tenant are many. A transaction reads five rows of an indexed table of the tenant and writes one audit
// row; the same without the row is measured beside it. The rows of a tenant are chained under a lock held until the
// commit. Each case runs for loadFor, whatever b.N is: run it with -benchtime 1x (make bench). The pool has a
// connection for each caller, so that no caller waits for one, but in the cases named pool10, which have the
// default size of the pool of the administration process. Last, calls that arrive at a fixed rate, whether the
// earlier ones ended or not: what a tenant that restores that often sees. It asserts no figure.
func BenchmarkAuditedRestoreLoad(b *testing.B) {
	d := dbtest.NewMigrated(b)
	tenants := d.SeedTenants(b, "load", 2)
	var ids [2][]string
	for i, id := range tenants {
		conn := d.Super(b)
		if _, err := conn.Exec(context.Background(), `INSERT INTO pandokos.service_account (tenant_id, name)
			SELECT $1::uuid, 'sa-' || g FROM generate_series(1, $2::int) g`, id.String(), loadAccounts); err != nil {
			b.Fatal(err)
		}
		rows, err := conn.Query(context.Background(), `SELECT id::text FROM pandokos.service_account WHERE tenant_id = $1::uuid`, id.String())
		if err != nil {
			b.Fatal(err)
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				b.Fatal(err)
			}
			ids[i] = append(ids[i], s)
		}
		if err := rows.Err(); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := d.Super(b).Exec(context.Background(), `ANALYZE`); err != nil {
		b.Fatal(err)
	}
	wide, narrow := d.OpenSized(b, store.RoleAdmin, 32), d.OpenSized(b, store.RoleAdmin, 10)
	tenantA := func(n int) loadCallers { return loadCallers{"", tenants[0], ids[0], n} }
	both := []loadCallers{{"A-", tenants[0], ids[0], 8}, {"B-", tenants[1], ids[1], 8}}
	for _, c := range []struct {
		name string
		db   *store.DB
		load []loadCallers
	}{
		{"A1", wide, []loadCallers{tenantA(1)}},
		{"A8", wide, []loadCallers{tenantA(8)}},
		{"A32", wide, []loadCallers{tenantA(32)}},
		{"B8_alone", wide, []loadCallers{{"", tenants[1], ids[1], 8}}},
		{"A8_and_B8", wide, both},
		{"A8_and_B8_pool10", narrow, both},
	} {
		for _, audited := range []bool{true, false} {
			name := c.name + "/audit"
			if !audited {
				name = c.name + "/no_audit"
			}
			b.Run(name, func(b *testing.B) { runLoad(b, c.db, c.load, audited) })
		}
	}
	for _, rate := range []int{50, 100, 200} {
		b.Run("A_at_"+strconv.Itoa(rate)+"_a_second/audit", func(b *testing.B) { runRate(b, wide, rate, tenantA(0)) })
	}
	for _, name := range []string{"B_alone", "B_with_A"} {
		load := []loadCallers{{"B-", tenants[1], ids[1], 0}}
		if name == "B_with_A" {
			load = append(load, loadCallers{"A-", tenants[0], ids[0], 0})
		}
		b.Run(name+"_at_100_a_second/audit", func(b *testing.B) { runRate(b, wide, 100, load...) })
	}
}

// runRate starts rate calls a second for each tenant at random moments, whether the earlier ones ended or not, and
// measures each from the moment it was due.
func runRate(b *testing.B, db *store.DB, rate int, load ...loadCallers) {
	b.Helper()
	took := make([][]time.Duration, len(load))
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		failed error
	)
	start := time.Now()
	for i, l := range load {
		wg.Go(func() {
			for due := start; due.Sub(start) < loadFor; due = due.Add(time.Duration(rand.ExpFloat64() * float64(time.Second) / float64(rate))) {
				time.Sleep(time.Until(due))
				wg.Go(func() {
					err := restoreOnce(db, l, true)
					mu.Lock()
					defer mu.Unlock()
					took[i] = append(took[i], time.Since(due))
					failed = errors.Join(failed, err)
				})
			}
		})
	}
	wg.Wait()
	if failed != nil {
		b.Fatal(failed)
	}
	report(b, load, took, time.Since(start))
}

// report gives the calls a second and the percentiles of each load.
func report(b *testing.B, load []loadCallers, took [][]time.Duration, elapsed time.Duration) {
	b.Helper()
	b.ReportMetric(0, "ns/op")
	for i, l := range load {
		slices.Sort(took[i])
		b.ReportMetric(float64(len(took[i]))/elapsed.Seconds(), l.name+"tx/s")
		for _, p := range []int{50, 95, 99} {
			at := took[i][min(len(took[i])-1, len(took[i])*p/100)]
			b.ReportMetric(float64(at.Microseconds())/1000, l.name+"p"+strconv.Itoa(p)+"-ms")
		}
	}
}

func runLoad(b *testing.B, db *store.DB, load []loadCallers, audited bool) {
	b.Helper()
	took := make([][]time.Duration, len(load))
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		failed error
	)
	start := time.Now()
	deadline := start.Add(loadFor)
	for i, l := range load {
		for range l.callers {
			wg.Go(func() {
				var mine []time.Duration
				var err error
				for time.Now().Before(deadline) && err == nil {
					t := time.Now()
					err = restoreOnce(db, l, audited)
					mine = append(mine, time.Since(t))
				}
				mu.Lock()
				defer mu.Unlock()
				took[i] = append(took[i], mine...)
				failed = errors.Join(failed, err)
			})
		}
	}
	wg.Wait()
	elapsed := time.Since(start)
	if failed != nil {
		b.Fatal(failed)
	}
	report(b, load, took, elapsed)
}

func restoreOnce(db *store.DB, l loadCallers, audited bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	want := make([]string, 0, loadRead)
	for len(want) < loadRead {
		if id := l.ids[rand.IntN(len(l.ids))]; !slices.Contains(want, id) {
			want = append(want, id)
		}
	}
	return db.WithTenant(ctx, l.tenant, func(ctx context.Context, tx store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text, name, state FROM pandokos.service_account
			WHERE tenant_id = $1::uuid AND id = ANY($2::uuid[])`, l.tenant.String(), want)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			n++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if n != loadRead {
			return errors.New("not all the rows were read")
		}
		if !audited {
			return nil
		}
		return audit.RecordTenant(ctx, tx, l.tenant, audit.Event{
			Actor:  audit.Actor{Type: audit.ActorServiceAccount, ID: l.ids[0], Name: "load"},
			Action: "pseudonymization.restore", ResourceType: "pseudonymization_scope", ResourceID: l.ids[1],
			Outcome: "success",
			Detail: map[string]any{"texts": 1, "restored": loadRead, "not_restored": 0,
				"tokens": []string{"NAME_1", "NAME_2", "NAME_3", "NAME_4", "NAME_5"}, "row": 1, "rows": 1},
		})
	})
}
