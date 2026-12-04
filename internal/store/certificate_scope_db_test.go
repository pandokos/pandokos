package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// addScope inserts a certificate scope as the platform does (admin role, platform scope).
func addScope(t *testing.T, db *store.DB, id tenant.ID, kind, pattern string) error {
	t.Helper()
	return db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, "INSERT INTO pandokos.certificate_scope (tenant_id, kind, pattern) VALUES ($1::uuid, $2, $3)", id.String(), kind, pattern)
		return err
	})
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// TestCertificateScopeOverlap is T-1320: two scopes never overlap, whatever their tenants and in whichever
// order they are made, concurrently too; a pattern ending in "/" or starting with "." is a prefix or a
// suffix and nothing else is.
func TestCertificateScopeOverlap(t *testing.T) {
	t.Parallel()
	dbtest.Need0019(t)
	d := dbtest.NewMigrated(t)
	a, b := seed(t, d)
	admin := d.Open(t, store.RoleAdmin)

	type step struct {
		tenant  tenant.ID
		kind    string
		pattern string
		ok      bool
	}
	cases := []struct {
		name  string
		steps []step
	}{
		{"equal", []step{{a, "uri", "spiffe://eq/ns/x", true}, {a, "uri", "spiffe://eq/ns/x", false}}},
		{"equal across tenants", []step{{a, "uri", "spiffe://eqt/ns/x", true}, {b, "uri", "spiffe://eqt/ns/x", false}}},
		{"equal dns", []step{{a, "dns", "svc.eqd.example", true}, {b, "dns", "svc.eqd.example", false}}},
		{"prefix then longer", []step{{a, "uri", "spiffe://pre/", true}, {a, "uri", "spiffe://pre/ns/x", false}, {a, "uri", "spiffe://pre/ns/", false}}},
		{"longer then prefix", []step{{a, "uri", "spiffe://rev/ns/x", true}, {a, "uri", "spiffe://rev/ns/", false}, {a, "uri", "spiffe://rev/", false}}},
		{"prefix across tenants", []step{{a, "uri", "spiffe://pxt/ns/", true}, {b, "uri", "spiffe://pxt/ns/app", false}, {b, "uri", "spiffe://pxt/", false}}},
		{"suffix then longer", []step{{a, "dns", ".suf.example", true}, {a, "dns", "api.suf.example", false}, {a, "dns", ".x.suf.example", false}}},
		{"longer then suffix", []step{{a, "dns", "api.sfr.example", true}, {a, "dns", ".sfr.example", false},
			// The bare domain is not under its own suffix (section 5.11, "a bare domain is not under its own suffix"):
			// ".api.sfr.example" covers the names below api.sfr.example, not api.sfr.example, so it overlaps nothing.
			{a, "dns", ".api.sfr.example", true}}},
		{"suffix across tenants", []step{{a, "dns", ".sxt.example", true}, {b, "dns", "api.sxt.example", false}}},
		{"an exact URI does not cover a longer one", []step{{a, "uri", "spiffe://ex/b", true}, {b, "uri", "spiffe://ex/bc", true}, {b, "uri", "spiffe://ex/b/c", true}}},
		{"a bare domain is not under its own suffix", []step{{a, "dns", ".bare.example", true}, {b, "dns", "bare.example", true}}},
		{"the same text in the two kinds does not overlap", []step{{a, "dns", "same.kinds.example", true}, {b, "uri", "spiffe://same.kinds.example", true}}},
		{"two siblings", []step{{a, "uri", "spiffe://sib/ns/a/", true}, {b, "uri", "spiffe://sib/ns/b/", true}, {a, "uri", "spiffe://sib/ns/ab", true}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i, s := range c.steps {
				err := addScope(t, admin, s.tenant, s.kind, s.pattern)
				if s.ok && err != nil {
					t.Fatalf("step %d (%s %s): refused: %v", i, s.kind, s.pattern, err)
				}
				if !s.ok {
					if err == nil {
						t.Fatalf("step %d (%s %s): accepted, it overlaps", i, s.kind, s.pattern)
					}
					if !isUnique(err) {
						t.Errorf("step %d: %v, want a unique violation (the problem the API maps to 409)", i, err)
					}
				}
			}
		})
	}

	t.Run("concurrent inserts see each other", func(t *testing.T) {
		const n = 8
		for round, pair := range [][2]string{{"spiffe://race/ns/x", "spiffe://race/ns/x"}, {"spiffe://rc2/", "spiffe://rc2/ns/x"}, {"spiffe://rc3/ns/x", "spiffe://rc3/ns/"}} {
			var wg sync.WaitGroup
			results := make([]error, n)
			start := make(chan struct{})
			for i := 0; i < n; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					tid := a
					if i%2 == 1 {
						tid = b
					}
					results[i] = addScope(t, admin, tid, "uri", pair[i%2])
				}()
			}
			close(start)
			wg.Wait()
			okCount := 0
			for _, err := range results {
				if err == nil {
					okCount++
				} else if !isUnique(err) {
					t.Errorf("round %d: %v", round, err)
				}
			}
			if okCount != 1 {
				t.Errorf("round %d: %d of %d concurrent overlapping inserts succeeded, want exactly 1", round, okCount, n)
			}
		}
	})

	t.Run("kind, pattern and tenant never change", func(t *testing.T) {
		if err := addScope(t, admin, a, "uri", "spiffe://fixed/ns/"); err != nil {
			t.Fatal(err)
		}
		for _, set := range []string{"pattern = 'spiffe://fixed/other/'", "kind = 'dns'", "tenant_id = '" + b.String() + "'"} {
			err := admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
				_, err := tx.Exec(c, "UPDATE pandokos.certificate_scope SET "+set+" WHERE pattern = 'spiffe://fixed/ns/'")
				return err
			})
			if err == nil {
				t.Errorf("UPDATE SET %s was accepted", set)
			}
		}
		err := admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, "UPDATE pandokos.certificate_scope SET enabled = false, description = 'off' WHERE pattern = 'spiffe://fixed/ns/'")
			return err
		})
		if err != nil {
			t.Errorf("enabled and description may change: %v", err)
		}
	})

	t.Run("the pattern format is checked", func(t *testing.T) {
		for _, p := range []struct{ kind, pattern string }{
			{"uri", "SPIFFE://upper/x"}, {"uri", "spiffe://host:8080/x"}, {"uri", "spiffe://h/x?q=1"}, {"uri", "spiffe://h/x#f"},
			{"uri", "spiffe://h/ x"}, {"uri", "no-scheme"}, {"dns", "*.example.org"}, {"dns", "Upper.example.org"},
			{"dns", "nodots"}, {"other", "x.example.org"},
		} {
			if err := addScope(t, admin, a, p.kind, p.pattern); err == nil {
				t.Errorf("%s %q was accepted", p.kind, p.pattern)
			}
		}
	})
}
