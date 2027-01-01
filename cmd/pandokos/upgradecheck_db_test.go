package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psupgrade"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/instance"
)

// checkSources reserves DATE and CODE, which no release reserves for a kind yet.
func checkSources() upgradeCheckSources {
	src := upgradeCheckDefaults()
	src.renamed = map[string]string{"name": "person", "iban": "bank_account"}
	src.kindOfWord = func(w string) (string, bool) {
		k, ok := map[string]string{"CODE": "id_code", "DATE": "date"}[w]
		return k, ok
	}
	return src
}

func runCheck(t *testing.T, env []string, src upgradeCheckSources, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out, errs bytes.Buffer
	code := runUpgradeCheck(ctx, args, &out, &errs, env, src)
	return code, out.String(), errs.String()
}

// planted is an invented value that no output of the command may hold.
func planted(c *instance.Canaries) string {
	v := "Zq" + rand.Text()[:14]
	c.Add(v)
	return v
}

// T-2812, the schema of v0.7: the command runs, lists what it finds, changes nothing and prints no stored value.
func TestUpgradeCheckAtTheSchemaOfV07(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 44) // psupgrade.From, written out: the schema of v0.7
	a, b := d.SeedTenantBare(t, "check-a"), d.SeedTenantBare(t, "check-b")
	canaries := &instance.Canaries{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	super := d.Super(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := super.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	sealed := make([]byte, 64)
	_, _ = rand.Read(sealed)
	exec(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, id, name, description, kinds, ordinary_words, labels, patterns, key_version, sealed)
		VALUES ($1::uuid, pandokos.uuid_v7(), 'standard', $2, '{email,name}', 'always', 'en', 1, 1, $3)`, a.String(), planted(canaries), sealed)
	var scope string
	if err := super.QueryRow(ctx, `INSERT INTO pandokos.pseudonymization_scope (tenant_id, name, restore) VALUES ($1::uuid, $2, 'normalized') RETURNING id::text`,
		a.String(), planted(canaries)).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO pandokos.pseudonymization_person (tenant_id, scope_id, external_id, number) VALUES ($1::uuid, $2::uuid, $3, 1)`, a.String(), scope, planted(canaries))
	for i, label := range []string{"DATE", "DATE", "PROJECT"} {
		lookup := make([]byte, 16)
		_, _ = rand.Read(lookup)
		exec(`INSERT INTO pandokos.pseudonymization_entry (tenant_id, id, scope_id, kind, label, number, lookup, key_version, sealed)
			VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 'other', $3, $4, $5, 1, $6)`, a.String(), scope, label, i+1, lookup, sealed)
	}
	exec(`INSERT INTO pandokos.pseudonymization_settings (tenant_id) VALUES ($1::uuid)`, b.String())
	digests := func() map[string]string {
		out := map[string]string{}
		for _, id := range []tenant.ID{a, b} {
			for name, dg := range d.TableDigests(t, id) {
				out[id.String()+" "+name] = dg
			}
		}
		return out
	}
	before := digests()

	code, out, errs := runCheck(t, d.Env(t), checkSources())
	if code != psupgrade.ExitItems {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}
	for _, want := range []string{
		"refused recognizer_not_configured tenant=check-a tenant_id=" + a.String() + " policy=standard kind=email,person\n",
		"refused unread tenant=check-a tenant_id=" + a.String() + " policy=standard\n",
		"refused label_held tenant=check-a tenant_id=" + a.String() + " word=DATE kind=date scopes=1 values=2\n",
		"note: schema version 44\n",
		"note: policies whose kinds the upgrade renames: 1\n",
		"note: tenants that the upgrade gives Italian and Italy: 2\n",
		"note: tenants whose new tokens change from English to Italian labels: 1\n",
		"note: a call of protect that names no policy replaced names and addresses in v0.7",
		"refused: 3  less: 0\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q\n%s%s", want, out, errs)
		}
	}
	canaries.Scan(t, "upgrade check", []byte(out), []byte(errs))

	code, doc, errs := runCheck(t, d.Env(t), checkSources(), "-o", "json")
	var r psupgrade.Report
	if err := json.Unmarshal([]byte(doc), &r); err != nil || code != psupgrade.ExitItems || r.Schema != 44 || len(r.Items) != 3 {
		t.Errorf("json: exit %d, %v\n%s%s", code, err, doc, errs)
	}
	canaries.Scan(t, "upgrade check -o json", []byte(doc), []byte(errs))
	if after := digests(); !maps.Equal(before, after) {
		t.Error("the command changed a table")
	}

	// A recognizer that is not of this release: nothing is guessed.
	env := append(d.Env(t), "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=http://127.0.0.1:9")
	code, out, errs = runCheck(t, env, checkSources())
	if code != psupgrade.ExitFailed || out != "" || !strings.Contains(errs, psupgrade.ErrNoCatalogue.Error()) {
		t.Errorf("no catalogue: exit %d\n%s%s", code, out, errs)
	}
	// With a catalogue read, what a recognizer changes is said.
	src := checkSources()
	src.catalogue = func(context.Context, *config.Config) (*psupgrade.Catalogue, error) {
		return &psupgrade.Catalogue{Contract: "2.0", Digest: "sha256:0", Kinds: []string{"email"}}, nil
	}
	code, out, errs = runCheck(t, env, src)
	if code != psupgrade.ExitItems || !strings.Contains(out, "less ordinary_words_always tenant=check-a") ||
		!strings.Contains(out, "policy=standard kind=person\n") {
		t.Errorf("with a catalogue: exit %d\n%s%s", code, out, errs)
	}
}

// T-2812: below the schema of v0.7 the command says so and exits 1; on this release's schema with nothing stored
// it exits 0.
func TestUpgradeCheckOtherSchemas(t *testing.T) {
	t.Parallel()
	old := dbtest.New(t)
	old.MigrateTo(t, 43)
	code, out, errs := runCheck(t, old.Env(t), checkSources())
	if code != psupgrade.ExitFailed || out != "" || !strings.Contains(errs, psupgrade.ErrSchemaTooOld.Error()) {
		t.Errorf("schema 43: exit %d\n%s%s", code, out, errs)
	}
	d := dbtest.NewMigrated(t)
	code, out, errs = runCheck(t, d.Env(t), checkSources())
	if code != psupgrade.ExitClean || !strings.Contains(out, "refused: 0  less: 0\n") {
		t.Errorf("empty database: exit %d\n%s%s", code, out, errs)
	}
}

// T-2812: a transaction of the command cannot write.
func TestUpgradeCheckReadsOnly(t *testing.T) {
	t.Parallel()
	db := dbtest.NewMigrated(t).Open(t, store.RoleAdmin)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	err := db.Platform(ctx, readingOnly(func(ctx context.Context, tx store.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE pandokos.tenant SET name = name")
		return err
	}))
	if err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Errorf("a write in a transaction of the command: %v", err)
	}
}

func TestUpgradeCheckUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"more"}, {"-o", "xml"}, {"--unknown"}} {
		if code, _, _ := runCheck(t, nil, checkSources(), args...); code != psupgrade.ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, errs := runCheck(t, nil, checkSources()); code != psupgrade.ExitFailed || !strings.Contains(errs, "error:") {
		t.Errorf("no configuration: exit %d %s", code, errs)
	}
}
