package pseudonymization_test

// The deletion, the move and the retention over a vault that the store itself sealed, without the API: what T-1956
// and T-1957 prove through it, proved through psstore.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

func adminStore(t testing.TB, d *dbtest.Database) *psstore.Store {
	t.Helper()
	db := d.Open(t, store.RoleAdmin)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	return psstore.New(psstore.Options{DB: db, Keys: ring, Lists: names.Load()})
}

func asPlatform(t testing.TB) context.Context {
	return authz.WithPrincipal(ctxFor(t), authz.Principal{Kind: authz.KindPlatform, ID: "test", Name: "test"})
}

// declare writes a person with a name of two words and a telephone number in a scope, through the store.
func declare(t testing.TB, s *psstore.Store, id tenant.ID, name string) {
	t.Helper()
	ctx := asPlatform(t)
	_, meta, err := s.Read(ctx, id, name)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Write(ctx, id, name, meta, true, func(state *scope.State, _ psstore.Meta) (scope.Plan, error) {
		p, _, err := state.Register([]scope.Person{{ID: "person-1", Names: []scope.Name{{Text: "Mario Rossi"}},
			Phones: []string{"333 000 1122"}}})
		return p, err
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
}

// restoredName is what the tokens of the two name words restore to: the person takes the number 1 before them.
func restoredName(t testing.TB, s *psstore.Store, id tenant.ID, name string) string {
	t.Helper()
	view, err := jsontext.Decode("<NAME_2> <SURNAME_3>", true)
	if err != nil {
		t.Fatal(err)
	}
	views := []jsontext.View{view}
	none := func(string) bool { return false }
	refs, _ := scope.Refs(views, none)
	_, shown, err := s.Restore(asPlatform(t), id, name, refs, func(_ psstore.Meta, held map[scope.Ref]scope.Shown) (used []scope.Ref, _ func(context.Context, store.Tx) error) {
		// Only the values of what the answer uses are opened.
		for ref := range held {
			used = append(used, ref)
		}
		return used, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	repl, _ := scope.Restore(views, shown, none)
	out, err := view.Rewrite(repl[0])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Every table of the move names its columns as the catalogue has them: a column that a later migration adds must be
// added here, or the move would leave it behind.
func TestMoveNamesEveryColumn(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	d := newDB(t)
	moved := 0
	for _, tb := range part.Tables {
		if tb.Class == move.ClassExcluded {
			continue
		}
		moved++
		// A statement quotes a column whose name is a reserved word; the catalogue does not.
		export, load := strings.ReplaceAll(tb.Export, `"`, ""), strings.ReplaceAll(tb.Import, `"`, "")
		var list string
		if err := d.Super(t).QueryRow(ctxFor(t), `SELECT string_agg(column_name::text, ', ' ORDER BY ordinal_position)
			FROM information_schema.columns WHERE table_schema = 'pandokos' AND table_name = $1`, tb.Name).Scan(&list); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(export, "COPY (SELECT "+list+" FROM ") || load != "COPY pandokos."+tb.Name+" ("+list+") FROM STDIN" ||
			strings.Join(part.Columns[tb.Name], ", ") != list {
			t.Errorf("%s: the statements and the columns are not those of the catalogue: %s", tb.Name, list)
		}
	}
	if moved != len(movedTableNames) {
		t.Errorf("%d tables", moved)
	}
}

func TestMoveOfASealedVault(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	d := newDB(t)
	id := d.SeedTenant(t, "moved")
	declare(t, adminStore(t, d), id, "contact-1")
	dst := d.Copy(t)
	for _, tbl := range slices.Backward(vaultTables) {
		dst.SuperExecReplica(t, "empty "+tbl, `DELETE FROM pandokos.`+tbl)
	}
	ctx := ctxFor(t)
	for _, tb := range part.Tables {
		if tb.Class == move.ClassExcluded {
			continue // no statement: a copy of an empty one may wait for ever
		}
		var buf bytes.Buffer
		for i, db := range []*dbtest.Database{d, dst} {
			tx, err := db.Super(t).Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`SELECT pg_catalog.set_config('app.tenant_id', '` + id.String() + `', true)`, `SET LOCAL session_replication_role = replica`} {
				if _, err := tx.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if i == 0 {
				_, err = tx.Conn().PgConn().CopyTo(ctx, &buf, tb.Export)
			} else {
				_, err = tx.Conn().PgConn().CopyFrom(ctx, &buf, tb.Import)
			}
			if err != nil {
				t.Fatalf("copy %s: %v", tb.Name, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	src, got := d.TableDigests(t, id), dst.TableDigests(t, id)
	for _, tbl := range vaultTables {
		if src[tbl] != got[tbl] {
			t.Errorf("the rows of %s differ after the move", tbl)
		}
	}
	if restoredName(t, adminStore(t, dst), id, "contact-1") != "Mario Rossi" {
		t.Error("the tokens do not restore at the destination")
	}
}

// A suspended tenant keeps its retention: the old entries go, and what stays still opens.
func TestRetentionOfASuspendedTenant(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	id := d.SeedTenant(t, "idle")
	s := adminStore(t, d)
	declare(t, s, id, "contact-1")
	d.SuperExecReplica(t, "age", `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100 WHERE tenant_id = $1::uuid AND kind = 'phone'`, id.String())
	d.SuperExecReplica(t, "setting", `UPDATE pandokos.pseudonymization_settings SET unused_retention_days = 30 WHERE tenant_id = $1::uuid`, id.String())
	d.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, id.String())
	log := &testutil.LogBuffer{}
	start(t, retentionJob(t, d, log))
	eventually(t, 30*time.Second, "the line", func() bool { return len(log.Find(t, "pseudonymization retention applied")) > 0 })
	if got := rows(t, d, id.String()); got["pseudonymization_entry"] != 2 || got["pseudonymization_person_entry"] != 2 {
		t.Errorf("want the two name words: %v", got)
	}
	if line := log.Find(t, "pseudonymization retention applied")[0]; line["entries"] != float64(1) {
		t.Errorf("the line counts %v entries", line["entries"])
	}
	if restoredName(t, s, id, "contact-1") != "Mario Rossi" {
		t.Error("what stays does not restore")
	}
	if len(log.Find(t, "pseudonymization retention failing")) > 0 {
		t.Error("the retention failed")
	}
	// The number whole, as given and as kept: three digits of it alone are found in the times of the lines.
	for _, value := range []string{"Mario", "Rossi", "contact-1", "person-1", "333 000 1122", "3330001122"} {
		if strings.Contains(log.String(), value) {
			t.Errorf("a line of the job holds the value or the name %q:\n%s", value, log.String())
		}
	}
}

// The recovery when only some entries of a scope were sealed under the lost key: a declared name that loses a word
// stops being one, its other word becomes a value of the person at the next free position, and once only when two
// such names held it, and the word taken for a lost one goes even though its own key is not lost.
func TestRecoveryKeepsWhatIsNotLost(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	tid := d.SeedTenant(t, "partly").String()
	d.SeedDataKey(t, tid)
	seed := seedVault(t, d, tid)
	// A second declared name of the person: another given name with the same family name.
	var second string
	if err := d.Super(t).QueryRow(ctxFor(t), `INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, number, role, lookup, key_version, sealed)
		VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 'name', 5, 'given', decode(md5('5'), 'hex'), 1, decode(repeat('00', 61), 'hex'))
		RETURNING id::text`, tid, seed.scope).Scan(&second); err != nil {
		t.Fatal(err)
	}
	d.SuperExecReplica(t, "its count", `UPDATE pandokos.pseudonymization_scope SET entries = entries + 1 WHERE id = $1::uuid`, seed.scope)
	d.SuperExecReplica(t, "the second name", `INSERT INTO pandokos.pseudonymization_person_entry (tenant_id, person_id, form, position, entry_id)
		VALUES ($1::uuid, $2::uuid, 2, 0, $3::uuid), ($1::uuid, $2::uuid, 2, 1, $4::uuid)`, tid, seed.who, second, seed.family)
	// Only the two given names are left under the lost data key, version 1.
	d.SuperExecReplica(t, "another key", `UPDATE pandokos.pseudonymization_entry SET key_version = 2 WHERE tenant_id = $1::uuid AND id NOT IN ($2::uuid, $3::uuid)`, tid, seed.given, second)
	script, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "deploy", "postgres", "recover-lost-kek.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Super(t).PgConn().Exec(ctxFor(t), strings.ReplaceAll(string(script), ":'kek_version'", "'"+d.KEKVersion(t)+"'")).ReadAll(); err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND id IN ($2::uuid, $3::uuid)`, tid, seed.family, seed.phone); n != 2 || rows(t, d, tid)["pseudonymization_entry"] != 2 {
		t.Errorf("want the family name and the telephone alone: %v", rows(t, d, tid))
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_person_entry WHERE tenant_id = $1::uuid AND form = 0
		AND (entry_id, position) IN (($2::uuid, 0), ($3::uuid, 1))`, tid, seed.phone, seed.family); n != 2 || rows(t, d, tid)["pseudonymization_person_entry"] != 2 {
		t.Error("the word that stays is not a value of the person after the telephone")
	}
	if n := d.Count(t, `SELECT entries FROM pandokos.pseudonymization_scope WHERE id = $1::uuid`, seed.scope); n != 2 {
		t.Errorf("the scope counts %d entries", n)
	}
}
