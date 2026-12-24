//go:build drill

package drill

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/personal"
)

// tenantSurvivor is the tenant of TestRestoreWithAVault whose key version is not the one destroyed.
const tenantSurvivor = "e"

// TestRestoreWithAVault is T-2085: what a restore gives back of a vault. After a restore the vault serves as before
// (the ninth point of assertRestored, which every restore of the drill asserts). A person erased after the backup is
// restored with it: the database does not even say that there was an erasure. The values of a tenant deleted after
// the backup open from it until the version of the key-encryption key of that time is destroyed, and not after.
func TestRestoreWithAVault(t *testing.T) {
	t.Parallel()
	w := NewWorld(t, Options{Service: true})
	a, c := w.vaults[TenantA], w.vaults[TenantC]
	erasures := func(service string) int64 {
		return w.count(service, w.db, fmt.Sprintf(`SELECT count(*) FROM pandokos.audit_event
			WHERE tenant_id = '%s'::uuid AND action LIKE 'pseudonymization%%erase%%'`, a.TenantID))
	}
	b1 := w.BackupLogical(B1)
	before := erasures(Source)
	if before == 0 {
		t.Fatal("the audit log holds no erasure of the vault: the count below would say nothing")
	}

	a.Call(nil, map[string]any{"scope": a.scope, "people": []string{a.person}}, "erase")
	name := []personal.Value{personal.For(a.TenantID, "drill").Value(personal.Name)}
	if got := a.Restore(a.text.Scope, a.text.Protected); len(personal.Search([]byte(got), name)) > 0 {
		t.Error("a person erased from the running database is still restored")
	}
	if got := erasures(Source); got != before+1 {
		t.Errorf("%d erasures in the audit log, want %d", got, before+1)
	}
	// A tenant made after the key version changes, and before the worker re-wraps the keys of the others: a backup of
	// this moment holds keys of both versions.
	old := w.activeVersion(w.proc)
	w.service.rotate()
	w.roles = "admin"
	w.restartSource(w.conf)
	w.refreshVersions()
	w.addTenant(tenantSurvivor)
	w.addVault(tenantSurvivor)
	survivor := w.vaults[tenantSurvivor]
	b2 := w.dump(B2)
	w.roles = ""
	w.restartSource(w.conf)
	w.waitRotation(old)
	w.DeleteTenant(TenantC)
	w.Disaster()

	// The version of the backup is still in the key service: the backup opens, with the erased person and the deleted
	// tenant in it. assertRestored holds the tokens of every tenant, the erased person's among them.
	r := w.Restore(RestoreSpec{Backup: b1, Keys: S2})
	w.Step(Step62s, func() { assertRestored(t, r, b1, "activated", worldTenants...) })
	if got := erasures(r.service); got != before {
		t.Errorf("the restored audit log holds %d erasures, want the %d of the backup: the later one is restored away", got, before)
	}

	// The version is destroyed. serve does not start on the backup any more; the only way on is the recovery of a lost
	// key, after which the same request on the same backup gives no value.
	w.ServiceTrim(2)
	r = w.Restore(RestoreSpec{Backup: b1, Keys: S3})
	if r.Proc != nil || !strings.Contains(r.ServeLog, b1.KEKVersion) {
		t.Fatalf("serve starts on the backup after the key version of its time is destroyed (or does not name it): exit %d", r.ServeCode)
	}
	w.Step(Step63s, func() { r.RecoverLostKey(b1.KEKVersion) })
	request := w.requestFile(map[string]any{"scope": c.text.Scope, "texts": []string{c.text.Protected}})
	code, out, errs := r.CLI(TenantC, "pseudonymization", "restore", "--tenant", c.TenantID, "--file", request, "-o", "json")
	t.Logf("restore of a deleted tenant's tokens after the key version is destroyed: exit %d %s", code, w.redact(firstLine(errs)))
	// The refusal is an answer that restores nothing: every text comes back as it was sent, and its tokens are unknown.
	// A command that fails for another reason does not count.
	var answer struct {
		Texts    []string `json:"texts"`
		Restored *int     `json:"restored"`
		Unknown  []string `json:"unknown"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &answer) != nil || answer.Restored == nil || *answer.Restored != 0 ||
		!slices.Equal(answer.Texts, []string{c.text.Protected}) || len(answer.Unknown) == 0 {
		t.Errorf("restore on the backup after the key version of its time is destroyed: exit %d, want an answer that restores nothing", code)
	}
	if len(personal.Search([]byte(out+errs+r.Proc.Stdout.String()), c.planted())) > 0 {
		t.Error("the values of a deleted tenant open from the backup after the key version of its time is destroyed")
	}

	// The backup that holds keys of both versions: the recovery removes the entries under the lost one, those of the
	// deleted tenant among them, and a tenant whose key version survives still restores.
	r = w.Restore(RestoreSpec{Backup: b2, Keys: S3})
	if r.Proc != nil || !strings.Contains(r.ServeLog, b1.KEKVersion) {
		t.Fatalf("serve starts on the backup that holds keys of the destroyed version: exit %d", r.ServeCode)
	}
	entries := func(tenant string) int64 {
		return w.count(r.service, w.db, fmt.Sprintf(`SELECT count(*) FROM pandokos.pseudonymization_entry WHERE tenant_id = '%s'::uuid`, tenant))
	}
	lost, kept := entries(c.TenantID), entries(survivor.TenantID)
	if lost == 0 || kept == 0 {
		t.Fatalf("the restored database holds %d entries of the deleted tenant and %d of the one that survives: nothing would be shown", lost, kept)
	}
	w.Step(Step63s, func() { r.RecoverLostKey(b1.KEKVersion) })
	if got := entries(c.TenantID); got != 0 {
		t.Errorf("%d entries of the deleted tenant are left of %d after the recovery of the lost key", got, lost)
	}
	if got := entries(survivor.TenantID); got != kept {
		t.Errorf("%d entries of the tenant whose key version survives are left of %d", got, kept)
	}
	if r.Proc == nil {
		t.Fatal("serve does not start after the recovery")
	}
	if got := r.vaultOf(t, tenantSurvivor).Restore(survivor.text.Scope, survivor.text.Protected); got != survivor.text.Plain {
		t.Error("the tokens of the tenant whose key version survives do not restore to their values")
	}
	w.Finish("V1")
}

// TestBackupsHoldNoPersonalValue is T-2091: the logical dump, the physical backup and its write-ahead log, and what
// the server logs and counts of its statements, hold no personal value in clear. The name of a scope and the
// identifier of a person, which the product keeps in clear, are in their two columns and in no other.
func TestBackupsHoldNoPersonalValue(t *testing.T) {
	t.Parallel()
	w := NewWorld(t, Options{LogStatements: true})
	var planted, names, ids []personal.Value
	for _, name := range worldTenants {
		d := w.vaults[name]
		planted = append(planted, d.planted()...)
		names = append(names, personal.Value{Kind: personal.Labeled, Text: d.scope})
		ids = append(ids, personal.Value{Kind: personal.Labeled, Text: d.person})
	}
	// A description is free text that the product keeps in clear: one with the shape of a personal value, with its
	// accent and its apostrophe, is the leak.
	tn := w.Tenants[TenantA]
	leak := personal.For(tn.ID, "leak").Value(personal.Address)
	w.mustCLI(tn.AdminKeyFile, "service-account", "update", "--tenant", tn.ID, "--description", leak.Text, tn.serviceAccount)
	b1 := w.BackupLogical(B1)
	b2 := w.BackupPhysical(B2)

	// Each output holds a control, which the product writes, and the leak. A search that does not find both fails.
	canary := func() *personal.Canary {
		c := personal.NewCanary()
		c.Plant(planted...)
		return c
	}
	// The rows are named where Verify is called: the test of the tables reads them there.
	judge := func(source string, problems []string) {
		t.Helper()
		for _, problem := range problems {
			t.Errorf("%s: %s", source, problem)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dump, err := w.sh(ctx, Source, "pg_restore -f - "+b1.Logical)
	if err != nil {
		t.Fatalf("pg_restore of the dump: %v", err)
	}
	dumped := canary()
	dumped.Collect(personal.OutDumps, "the dump read through pg_restore", []byte(dump))
	dumped.Control(personal.OutDumps, "pseudonymization_entry")
	dumped.Leak(personal.OutDumps, leak)
	judge("the dump", dumped.Verify(personal.OutDumps))

	logs, err := w.P.compose(ctx, "--profile", Source, "logs", "--no-color", Source)
	if err != nil {
		t.Fatalf("the log of the source: %v", err)
	}
	logged := canary()
	logged.Collect(personal.OutStatements, "the log of the server", []byte(logs))
	logged.Control(personal.OutStatements, "INSERT INTO pandokos.pseudonymization_entry")
	logged.Leak(personal.OutStatements, leak)
	judge("the log of the server", logged.Verify(personal.OutStatements))
	counted := w.sql(Source, "postgres", `SELECT query FROM pg_stat_statements`)
	// The statements are counted without their parameters: the test writes the leak itself.
	statements := canary()
	statements.Collect(personal.OutStatements, "pg_stat_statements", []byte(counted))
	statements.Control(personal.OutStatements, "pseudonymization_entry")
	statements.WriteLeak(personal.OutStatements, leak, []byte(leak.Text))
	judge("pg_stat_statements", statements.Verify(personal.OutStatements))

	for _, restore := range []struct {
		source string
		spec   RestoreSpec
	}{
		{"the columns of the restored dump", RestoreSpec{Backup: b1, Keys: K1}},
		{"the columns of the restored base backup and write-ahead log", RestoreSpec{Backup: b2, Physical: true, Until: b2.RestorePoint, Keys: K1}},
	} {
		r := w.Restore(restore.spec)
		columns := w.columns(r.service)
		var all strings.Builder
		var nameIn, idIn []string
		for column, values := range columns {
			all.WriteString(values)
			if len(personal.Search([]byte(values), names)) > 0 {
				nameIn = append(nameIn, column)
			}
			if len(personal.Search([]byte(values), ids)) > 0 {
				idIn = append(idIn, column)
			}
		}
		restored := canary()
		restored.Collect(personal.OutDumps, restore.source, []byte(all.String()))
		restored.Control(personal.OutDumps, "pseudonymization.register") // the action of an audit row
		restored.Leak(personal.OutDumps, leak)
		judge(restore.source, restored.Verify(personal.OutDumps))
		slices.Sort(nameIn)
		slices.Sort(idIn)
		if want := []string{"pseudonymization_scope.name"}; !slices.Equal(nameIn, want) {
			t.Errorf("%s: the names of the scopes are in %v, want %v", restore.source, nameIn, want)
		}
		if want := []string{"pseudonymization_person.external_id"}; !slices.Equal(idIn, want) {
			t.Errorf("%s: the identifiers of the people are in %v, want %v", restore.source, idIn, want)
		}
	}
	w.Finish("V2")
}
