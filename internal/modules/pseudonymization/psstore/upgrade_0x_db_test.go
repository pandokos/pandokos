package psstore

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// bedFrom56 is a database that seed fills at schema 56 as release 0.7 left it, then upgraded.
func bedFrom56(t *testing.T, seed func(d *dbtest.Database, tid tenant.ID)) (*bed, tenant.ID) {
	t.Helper()
	d := dbtest.New(t)
	d.MigrateTo(t, 56)
	tid := d.SeedTenant(t, "from-0x")
	seed(d, tid)
	d.Migrate(t) // 0057: must pass, the tenant holds no policy and no stored value
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: d.Open(t, store.RoleAdmin)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	ctx = authz.WithPrincipal(ctx, authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"})
	return &bed{t: t, d: d, ring: ring, lines: &lockedBuffer{}, ctx: ctx}, tid
}

func protectFound(b *bed, s *Store, tid tenant.ID, name string, f scope.Found) string {
	b.t.Helper()
	view, err := jsontext.Decode(f.Written, true)
	if err != nil {
		b.t.Fatal(err)
	}
	f.Start, f.End = 0, len(f.Written)
	var repl [][]jsontext.Replacement
	compute := func(state *scope.State, _ Meta) (p scope.Plan, err error) {
		repl, p, _, err = state.Protect([]scope.Text{{View: view}}, [][]scope.Found{{f}})
		return p, err
	}
	_, meta, err := s.Read(b.ctx, tid, name)
	if err != nil {
		b.t.Fatalf("read: %v", err)
	}
	if _, _, err = s.Write(b.ctx, tid, name, meta, true, compute, nil); err != nil {
		b.t.Fatalf("write: %v", err)
	}
	out, err := view.Rewrite(repl[0])
	if err != nil {
		b.t.Fatal(err)
	}
	return out
}

// TestNoNumberOf0xIsIssuedAgain is part of T-2822: a scope emptied before the upgrade keeps the numbers it issued,
// also for a label that names another kind in 1.0. A token of 0.x kept in a text never restores to a value of 1.0.
func TestNoNumberOf0xIsIssuedAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, series string
		found        scope.Found
		token        string
	}{
		{"a label of the tenant that 1.0 reserves", "other:DATE", scope.Found{Kind: scope.KindDate, Written: "3 marzo 1985"}, "<DATE_1>"},
		{"a label of 0.7 that 1.0 no longer reserves", "iban", scope.Found{Kind: scope.KindOther, Label: "IBAN", Written: "ZZ00INVENTED0001"}, "<IBAN_1>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			b, tid := bedFrom56(t, func(d *dbtest.Database, tid tenant.ID) {
				var id string
				if err := d.Super(t).QueryRow(t.Context(), `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore)
					VALUES ($1::uuid, 'contact-1', 'normalized') RETURNING id::text`, tid.String()).Scan(&id); err != nil {
					t.Fatal(err)
				}
				if _, err := d.Super(t).Exec(t.Context(), `INSERT INTO pandokos.pseudonymization_settings (tenant_id, scopes) VALUES ($1::uuid, 1)`, tid.String()); err != nil {
					t.Fatal(err)
				}
				if _, err := d.Super(t).Exec(t.Context(), `INSERT INTO pandokos.pseudonymization_counter (tenant_id, scope_id, series, last)
					VALUES ($1::uuid, $2::uuid, $3, 3)`, tid.String(), id, c.series); err != nil {
					t.Fatal(err)
				}
			})
			s := New(Options{DB: b.d.Open(t, store.RoleAdmin), Keys: b.ring, Logger: slog.New(slog.NewJSONHandler(b.lines, nil))})
			got := protectFound(b, s, tid, "contact-1", c.found)
			if got == c.token {
				t.Errorf("the token %s of 0.x is issued again to another value", got)
			}
			// A text kept from 0.x, restored by 1.0.
			old := "written under 0.7: " + c.token
			restored, err := restore(b.ctx, t, s, tid, "contact-1", old)
			if err != nil {
				t.Fatal(err)
			}
			if restored != old {
				t.Errorf("1.0 restores a token of 0.x with a value stored by 1.0: the text changed (%d bytes, was %d)", len(restored), len(old))
			}
		})
	}
}
