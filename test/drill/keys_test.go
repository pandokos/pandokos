//go:build drill

package drill

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// advancedBy is what the script for the event sequences adds when no number is given.
const advancedBy = 1_000_000_000

// recoverAndServe is steps 6.3 and 6.4 for the tenants the loss touched: the recovery script for the
// version, a new key, every touched tenant's credentials revoked with the script's reason; each tenant
// enters a credential again and is served. Every tenant of a world is touched: a backup older than the
// rotation holds no data key under a version that the case keeps. That the tenants whose data keys are
// under a version that is kept are not touched is proved by TestLostKeyRecovery (internal/kernel/vault). The
// connections of the tenants and the applications of their organizations come back the same way (F-40).
func recoverAndServe(t *testing.T, r *Restored, lost []string, affected []string) {
	t.Helper()
	removed := map[string]int{"connection credentials removed": 0, "connection tokens removed": 0, "OAuth applications disabled": 0}
	for _, version := range lost {
		out := r.RecoverLostKey(version)
		for what := range removed {
			removed[what] += scriptCount(t, out, what)
		}
		if !strings.Contains(out, "revoked") {
			t.Errorf("the recovery script for %s printed no count of the credentials it revoked:\n%s", version, out)
		}
	}
	for what, perTenant := range map[string]int{"connection credentials removed": 2, "connection tokens removed": 2, "OAuth applications disabled": 1} {
		if want := perTenant * len(affected); removed[what] != want {
			t.Errorf("the recovery script counts %d %s, want %d", removed[what], what, want)
		}
	}
	for _, name := range affected {
		if state := r.CredentialState(name); state != "revoked" {
			t.Errorf("tenant %s: the credential is %q after the recovery, want revoked (the script's reason)", name, state)
		}
		if status, _ := r.Call(name); status == 200 {
			t.Errorf("tenant %s is served with a credential that the lost key sealed", name)
		}
		fresh := r.EnterCredential(name)
		// The content of the default policy was sealed under the lost key: what it protected is not known, and nothing
		// is forwarded until it is written again.
		if status, seen := r.Call(name); status != 503 || seen != "" {
			t.Errorf("tenant %s under a policy whose content is lost: %d (credential %q), want 503 and no call to the provider", name, status, seen)
		}
		r.WritePolicyAgain(name)
		if status, seen := r.Call(name); status != 200 || seen != Fingerprint(fresh) {
			t.Errorf("tenant %s after entering a credential again: %d (credential %q), want 200 and the new one", name, status, seen)
		}
		assertBrokerRecovered(t, r, name)
	}
}

// TestKeyCasesFile is T-1140: the four cases of the key of sprint.md 5.5 with a key file, one
// subtest each; row 2 is executed in both readings of the guide (G-5); in K3 and K4 the tenants
// whose data keys were under the lost version get revoked credentials with the script's reason, enter
// a credential again and are served, and the other tenants (K3) never stopped.
func TestKeyCasesFile(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*World, *Backup, *Backup) {
		t.Helper()
		return logicalWorld(t, Options{})
	}

	t.Run("K1: the backup and its key", func(t *testing.T) {
		t.Parallel()
		w, _, b2 := setup(t)
		r := w.Restore(RestoreSpec{Backup: b2, Keys: K1})
		w.Step(Step61, func() { assertRestored(t, r, b2, "unchanged", worldTenants...) })
		w.Finish("K1")
	})

	t.Run("K2: a backup older than a rotation, the old key kept", func(t *testing.T) {
		t.Parallel()
		w, b1, b2 := setup(t)
		w.Step(Step62, func() {
			// The reading in which the current key is key_file and the old one is in unwrap_key_files:
			// serve activates the version of the key that wraps (the current one), the worker re-wraps
			// again, every credential opens (G-5).
			current := w.Restore(RestoreSpec{Backup: b1, Keys: K2, Reading: "current"})
			assertRestored(t, current, b1, "activated", worldTenants...)
			// The other reading: the old key as key_file with the backup it belongs to starts as it was.
			old := w.Restore(RestoreSpec{Backup: b1, Keys: K2, Reading: "old"})
			assertRestored(t, old, b1, "unchanged", worldTenants...)
			// The refusal the guide quotes: the old key as key_file with a backup newer than the rotation
			// names both versions.
			stale := w.Restore(RestoreSpec{Backup: b2, Keys: K2, Reading: "stale"})
			if stale.Proc != nil {
				t.Error("serve started with the old key as key_file on a backup that is newer than the rotation")
			} else if !strings.Contains(stale.ServeLog, b1.KEKVersion) || !strings.Contains(stale.ServeLog, b2.KEKVersion) || !strings.Contains(stale.ServeLog, "was replaced by") {
				t.Errorf("serve refused the old key as key_file without the message of the guide (the version %s was replaced by %s):\n%s", b1.KEKVersion, b2.KEKVersion, stale.ServeLog)
			}
		})
		w.Finish("K2")
	})

	t.Run("K3: the same backup, without the old key", func(t *testing.T) {
		t.Parallel()
		w, b1, _ := setup(t)
		affected := worldTenants
		r := w.Restore(RestoreSpec{Backup: b1, Keys: K3})
		w.Step(Step63, func() { recoverAndServe(t, r, []string{b1.KEKVersion}, affected) })
		w.Finish("K3")
	})

	t.Run("K4: the key lost entirely", func(t *testing.T) {
		t.Parallel()
		w, b1, b2 := setup(t)
		r := w.Restore(RestoreSpec{Backup: b2, Keys: K4})
		w.Step(Step64, func() {
			// The same for every version: the recovery for each, a new key, every tenant enters its
			// credentials again; nothing else is lost.
			recoverAndServe(t, r, []string{b1.KEKVersion, b2.KEKVersion}, worldTenants)
		})
		w.Finish("K4")
	})
}

// TestKeyCasesService is T-1141: the cases S1 to S4 of sprint.md 5.5 with OpenBao: S1 restores the
// service from its snapshot into an empty server; S3 trims; S4 in its three forms; kek check reports
// no weak setting and allow_exportable_key is never set; the recovery script takes a transit-…
// identifier.
func TestKeyCasesService(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (*World, *Backup, *Backup) {
		t.Helper()
		w := NewWorld(t, Options{Service: true})
		w.ServiceSnapshot("before-rotation")
		b1 := w.BackupLogical(B1)
		w.Rotate()
		w.ServiceSnapshot("after-rotation") // after every rotation and before Pandokos is restarted (D-7)
		b2 := w.BackupLogical(B2)
		w.DeleteTenant(TenantC)
		w.Disaster()
		return w, b1, b2
	}
	notWeak := func(t *testing.T, r *Restored) {
		t.Helper()
		code, out := r.KekCheck()
		if code != 0 || strings.Contains(out, "exportable") {
			t.Errorf("kek check reports a weak setting or fails (exit %d): the key of the drill is not exportable and allow_exportable_key is never set\n%s", code, out)
		}
	}

	t.Run("S1: the service restored from its own snapshot", func(t *testing.T) {
		t.Parallel()
		w, _, b2 := setup(t)
		r := w.Restore(RestoreSpec{Backup: b2, Keys: S1})
		w.Step(Step61s, func() { assertRestored(t, r, b2, "unchanged", worldTenants...) })
		notWeak(t, r)
		w.Finish("S1")
	})

	t.Run("S2: the old version still in range", func(t *testing.T) {
		t.Parallel()
		w, b1, _ := setup(t)
		// The script for the event sequences runs before serve (step 5.f).
		r := w.Restore(RestoreSpec{Backup: b1, Keys: S2, Sequences: true})
		// A system that pulls kept, outside the database, the newest number it read before the disaster.
		cursor := w.Out.EventHead(TenantA)
		if restored := r.EventHead(TenantA) - advancedBy; restored >= cursor {
			t.Fatalf("the restored log is at %d and the cursor at %d: the case has nothing to show", restored, cursor)
		}
		w.Step(Step62s, func() { assertRestored(t, r, b1, "activated", worldTenants...) })
		id := r.EmitEvent(TenantA)
		if _, ids, seqs, _ := r.events(TenantA, cursor); !slices.Contains(ids, id) || slices.Min(seqs) <= advancedBy {
			t.Errorf("event export after the cursor %d gives the sequences %v: the new event is missing, or its number was issued before", cursor, seqs)
		}
		w.Finish("S2")
	})

	t.Run("S3: the old version trimmed", func(t *testing.T) {
		t.Parallel()
		w, b1, _ := setup(t)
		if status := w.ServiceTrimAsPandokos(2); status != 403 {
			t.Errorf("the policy of Pandokos trims a version: %d, want 403 (it cannot)", status)
		}
		w.ServiceTrim(2)
		affected := worldTenants
		r := w.Restore(RestoreSpec{Backup: b1, Keys: S3})
		w.Step(Step63s, func() {
			lost := b1.KEKVersion
			if !strings.HasPrefix(lost, "transit-") {
				t.Errorf("the identifier of a key service's version is %q, want transit-…", lost)
			}
			recoverAndServe(t, r, []string{lost}, affected)
		})
		notWeak(t, r)
		w.Finish("S3")
	})

	t.Run("S4: the key lost, in its three forms", func(t *testing.T) {
		t.Parallel()
		for _, form := range []struct {
			id, name string
			do       func(w *World)
			keys     KeyCase
		}{
			{"a", "the key deleted in the service", func(w *World) { w.ServiceDeleteKey() }, S4a},
			{"b", "the service lost with no snapshot", func(w *World) { w.ServiceLose() }, S4b},
			{"c", "a snapshot older than a rotation with a database backup taken after the re-wrap", func(*World) {}, S4c},
		} {
			t.Run(form.name, func(t *testing.T) {
				t.Parallel()
				w, b1, b2 := setup(t)
				form.do(w)
				r := w.Restore(RestoreSpec{Backup: b2, Keys: form.keys})
				w.Step(Step64s, func() { recoverAndServe(t, r, []string{b1.KEKVersion, b2.KEKVersion}, worldTenants) })
				w.Finish("S4" + form.id)
			})
		}
	})
}

// TestRecoveryAndDestinations is T-1142, F-1, written to observe first: without the change, what the
// relay does with a destination after the recovery script is recorded; with it, the destination whose
// signing secret was sealed under the lost version is disabled with its cursor kept (a destination under a
// version that is kept is untouched: TestLostKeyRecovery of internal/kernel/vault proves that, no destination of a
// drill world has one), and after rotate-secret and enabling it the events kept by the retention
// arrive signed with the new secret; the script run twice changes nothing more; a version that does
// not exist changes nothing.
// The destinations of the export of protected text are T-2704: with the key, they come back active
// with their headers, which the backup holds sealed only; without it, the tenant's own is turned off
// and keeps its address, and the organization's is removed, until they are written again.
func TestRecoveryAndDestinations(t *testing.T) {
	t.Parallel()
	w, b1, _ := logicalWorld(t, Options{TextExport: true})
	affected := worldTenants
	assertExportRestored(t, w, b1)
	r := w.Restore(RestoreSpec{Backup: b1, Keys: K3})

	out := r.RecoverLostKey(b1.KEKVersion)
	assertExportPaused(t, r, out)
	if !strings.Contains(out, "destinations") {
		t.Errorf("the script prints no count of the destinations it disabled (F-1):\n%s", out)
	}
	for _, name := range affected {
		tn := w.Tenants[name]
		code, text, _ := r.CLI(name, "event-destination", "get", "--tenant", tn.ID, tn.Destination, "-o", "json")
		if code != 0 || !strings.Contains(text, `"enabled": false`) {
			t.Fatalf("the destination of tenant %s is not disabled after the script (F-1):\n%s", name, text)
		}
		before := text
		// The script run twice changes nothing more; a version that does not exist changes nothing.
		again := r.RecoverLostKey(b1.KEKVersion)
		unknown := r.RecoverLostKey("local-0000000000000000")
		if _, after, _ := r.CLI(name, "event-destination", "get", "--tenant", tn.ID, tn.Destination, "-o", "json"); after != before {
			t.Errorf("a second run of the script, or a run for an unknown version, changed the destination:\n%s\n%s\n%s%s", before, after, again, unknown)
		}
		// The owner enters a credential again, rotates the signing secret, gives it to the receiver and
		// enables the destination: the events kept arrive signed with the new secret.
		r.EnterCredential(name)
		secret := r.RotateDestinationSecret(name)
		w.Receiver.SetSecrets(secret)
		// The count is taken before the destination is enabled: the relay passes every 100 ms and may deliver
		// the events kept before the command has returned.
		got := len(w.Receiver.IDs())
		if code, text, errs := r.CLI(name, "event-destination", "update", "--tenant", tn.ID, "--enabled", tn.Destination); code != 0 {
			t.Fatalf("enabling the destination: exit %d\n%s%s", code, text, errs)
		}
		deadline := time.Now().Add(90 * time.Second)
		for len(w.Receiver.IDs()) == got && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
		if len(w.Receiver.IDs()) == got {
			t.Errorf("tenant %s: no event arrived after rotate-secret and enabling the destination", name)
		}
	}
	assertExportWrittenAgain(t, r)
	w.Finish("FD")
}

// The snapshots of the key service of TestRestoreWithOrganizationKeys: one taken before the third organization
// exists, and one of the moment of the dump.
const (
	beforeThird = "before-the-third-organization"
	atTheDump   = "at-the-dump"
)

// tenantLate is the tenant of the organization that is created after the older snapshot of the key service.
const tenantLate = "e"

// TestRestoreWithOrganizationKeys is T-2700 to T-2703: a key for each organization, the gateway with a token that
// only decrypts. One installation and one backup of the database serve the four cases. A third organization is made
// after a snapshot of the key service and before the dump, which is the order that a real backup can have.
func TestRestoreWithOrganizationKeys(t *testing.T) {
	t.Parallel()
	w := NewWorld(t, Options{OrganizationKeys: true, Tenants: []string{TenantA, TenantB}})
	w.awaitOrganizationKeys()
	w.ServiceSnapshot(beforeThird)
	w.addTenant(tenantLate)
	w.names = append(w.names, tenantLate)
	w.addConnections(tenantLate)
	w.addVault(tenantLate)
	w.addDestination(tenantLate)
	for range 3 {
		w.call(w.proc, tenantLate)
	}
	w.awaitOrganizationKeys()
	w.ServiceSnapshot(atTheDump)
	b := w.BackupLogical(B1)
	w.Disaster()
	tenants := slices.Clone(w.names)

	t.Run("O1: the database and the key service restored from their backups", func(t *testing.T) {
		defer w.Use(t)()
		r := w.Restore(RestoreSpec{Backup: b, Keys: S1, Snapshot: atTheDump, CounterStep: w.dropCounterGenerationIfAny})
		w.Step(Step61s, func() { assertRestored(t, r, b, "unchanged", tenants...) })
		w.Finish("O1")
	})

	t.Run("O2: the installation's key lost, the organizations' kept", func(t *testing.T) {
		defer w.Use(t)()
		w.service.deleteKey()
		r := w.Restore(RestoreSpec{Backup: b, Keys: S4a, CounterStep: w.dropCounterGenerationIfAny})
		if r.Proc != nil || !strings.Contains(r.ServeLog, "does not exist") {
			t.Fatalf("serve starts without the installation's key, or does not say that it is missing: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
		}
		w.Step(Step64s, func() {
			out := r.RecoverLostKey(b.KEKVersion)
			if got := scriptCount(t, out, "organization keys kept, under a transit key of their own"); got != len(tenants) {
				t.Errorf("the script kept %d organization keys, want %d", got, len(tenants))
			}
			// Nothing of the organizations is lost, and nothing in this installation was sealed for the platform.
			for _, what := range []string{"organization keys destroyed", "credentials revoked", "destinations disabled",
				"connection credentials removed", "connection tokens removed", "OAuth applications disabled", "pseudonymization entries removed",
				"pseudonymization policies without their content"} {
				if got := scriptCount(t, out, what); got != 0 {
					t.Errorf("the script reports %d %s, want 0", got, what)
				}
			}
			if r.Proc == nil {
				t.Fatalf("serve does not start after the script and a new key: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
			}
			assertServed(t, r, b, tenants...)
			// The worker writes the new version's name on what was kept.
			testutil.Eventually(t, 3*time.Minute, "the worker to give the kept keys the new version's name", func() bool {
				return w.count(r.service, w.db, fmt.Sprintf(`SELECT count(*) FROM pandokos.organization_kek WHERE kek_version = '%s'`, b.KEKVersion)) == 0
			})
		})
		w.Finish("O2")
	})

	t.Run("O4: a snapshot older than the key of one organization", func(t *testing.T) {
		defer w.Use(t)()
		r := w.Restore(RestoreSpec{Backup: b, Keys: S1, Snapshot: beforeThird, CounterStep: w.dropCounterGenerationIfAny})
		if r.Proc == nil {
			t.Fatalf("serve does not start: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
		}
		late := w.organizationID(r.service, tenantLate)
		if r.svc.hasOrganizationKey(late) {
			t.Fatal("the restored service has the key of the organization made after its snapshot: the case has nothing to show")
		}
		kept := []string{TenantA, TenantB}
		w.Step(Step61s, func() {
			// The organization without its key: the call is answered 503 and reaches nobody.
			status, code, seen := w.callCode(r.mustProc(), tenantLate)
			if status != http.StatusServiceUnavailable || code != "unavailable" || seen != "" {
				t.Errorf("a call of the organization whose key is missing: %d %q (credential %q), want 503 unavailable and nothing sent", status, code, seen)
			}
			if status, code, seen := w.connectionCall(r.mustProc(), tenantLate, connStatic); status != http.StatusServiceUnavailable || seen != "" {
				t.Errorf("a brokered call of the organization whose key is missing: %d %q (credential %q), want 503 and nothing sent", status, code, seen)
			}
			if !strings.Contains(w.gatewayLog(r.Proc), "credential cannot be opened") {
				t.Error("the gateway does not log that the credential cannot be opened")
			}
			assertServed(t, r, b, kept...)
		})
		w.Step(Step64s, func() { recoverOneOrganization(t, r, b, tenantLate, kept) })
		w.Finish("O4")
	})

	// Last: everything it recovers is entered again, so the world no longer matches the backup after it.
	t.Run("O3: the key service lost with no snapshot", func(t *testing.T) {
		defer w.Use(t)()
		r := w.Restore(RestoreSpec{Backup: b, Keys: S4b, CounterStep: w.dropCounterGenerationIfAny})
		if r.Proc != nil {
			t.Fatal("serve starts on a key service that holds nothing of the installation")
		}
		w.Step(Step64s, func() {
			r.organizationKeysLost = true
			out := r.RecoverLostKey(b.KEKVersion)
			if r.Proc == nil {
				t.Fatalf("serve does not start after the script: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
			}
			for what, want := range map[string]int{"organization keys kept, under a transit key of their own": 0,
				"organization keys destroyed": len(tenants), "credentials revoked": len(tenants),
				"connection credentials removed": 2 * len(tenants), "connection tokens removed": 2 * len(tenants),
				"OAuth applications disabled": len(tenants)} {
				if got := scriptCount(t, out, what); got != want {
					t.Errorf("the script reports %d %s, want %d", got, what, want)
				}
			}
			// The rest serves: the chains, against the heads kept at the backup.
			if code, out := r.AuditVerify("", b.Heads.Platform); code != 0 {
				t.Errorf("the platform's chain: exit %d\n%s", code, out)
			}
			for _, name := range tenants {
				if code, out := r.AuditVerify(name, b.Heads.Tenants[name]); code != 0 {
					t.Errorf("the chain of tenant %s: exit %d\n%s", name, code, out)
				}
			}
			for _, name := range tenants {
				assertNothingOpens(t, r, name)
				recoverOrganization(t, r, name)
			}
		})
		w.Finish("O3")
	})
}

// assertServed holds that each tenant is served as it was: the call reaches the provider with its own credential,
// the connections, the vault and the destination work.
func assertServed(t *testing.T, r *Restored, b *Backup, tenants ...string) {
	t.Helper()
	w := r.W
	w.Receiver.SetSecrets(secretsOf(w, tenants)...)
	for _, name := range tenants {
		if status, seen := r.Call(name); status != 200 || seen != Fingerprint(w.Tenants[name].Credential) {
			t.Errorf("tenant %s: a call gives %d with credential %q, want 200 and its own", name, status, seen)
		}
		id := r.EmitEvent(name)
		testutil.Eventually(t, 60*time.Second, "the destination of tenant "+name+" to receive a new event", func() bool {
			return slices.Contains(w.Receiver.IDs(), id)
		})
	}
	assertBrokered(t, r, b, tenants...)
	assertPersonal(t, r, tenants...)
}

// assertNothingOpens holds that nothing sealed for the tenant opens: no call reaches the provider or the external API.
func assertNothingOpens(t *testing.T, r *Restored, name string) {
	t.Helper()
	if state := r.CredentialState(name); state != "revoked" {
		t.Errorf("tenant %s: the credential is %q after the script, want revoked", name, state)
	}
	if status, seen := r.Call(name); status == 200 || seen != "" {
		t.Errorf("tenant %s is served (%d) with a credential that a lost key sealed", name, status)
	}
	if status, code, seen := r.W.connectionCall(r.mustProc(), name, connStatic); status == 200 || seen != "" {
		t.Errorf("tenant %s: a brokered call gives %d %q with a credential that a lost key sealed", name, status, code)
	}
}

// recoverOrganization is what a tenant and its organization do after the script, and that new credentials work: the
// credential and the default policy again, the connections, the destination's signing secret.
func recoverOrganization(t *testing.T, r *Restored, name string) {
	t.Helper()
	w, tn := r.W, r.W.Tenants[name]
	fresh := r.EnterCredential(name)
	r.WritePolicyAgain(name)
	testutil.Eventually(t, 30*time.Second, "tenant "+name+" to be served with the credential entered again", func() bool {
		status, seen := r.Call(name)
		return status == 200 && seen == Fingerprint(fresh)
	})
	assertBrokerRecovered(t, r, name)
	secret := r.RotateDestinationSecret(name)
	w.Receiver.SetSecrets(secret)
	if code, out, errs := r.CLI(name, "event-destination", "update", "--tenant", tn.ID, "--enabled", tn.Destination); code != 0 {
		t.Fatalf("enabling the destination of tenant %s: exit %d\n%s%s", name, code, w.redact(out), w.redact(errs))
	}
	id := r.EmitEvent(name)
	testutil.Eventually(t, 90*time.Second, "the destination of tenant "+name+" to receive a new event", func() bool {
		return slices.Contains(w.Receiver.IDs(), id)
	})
}

// recoverOneOrganization is the row "some lost" of the external key guide's "lost organization keys", step by step: the
// script for the version the database names, a start, which needs a rotation of the installation's key because a
// version that a kept key names never becomes active again, a pass of the worker that says what does not open, and
// the script once more with organization_keys_lost=yes. Then the organization enters its secrets again.
func recoverOneOrganization(t *testing.T, r *Restored, b *Backup, lost string, kept []string) {
	t.Helper()
	w := r.W
	lostID := w.organizationID(r.service, lost)
	out := r.RecoverLostKey(b.KEKVersion)
	if got := scriptCount(t, out, "organization keys destroyed"); got != 0 {
		t.Fatalf("the first run of the script destroyed %d organization keys, want 0", got)
	}
	if code := w.stopServe(r.Proc); code != 0 {
		t.Fatalf("serve exited with %d", code)
	}
	r.Proc, r.ServeCode, r.ServeLog = w.startServe(r.env)
	if r.Proc != nil || !strings.Contains(r.ServeLog, "was replaced") {
		t.Fatalf("serve starts on a version that the script retired, or does not say it was replaced: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
	}
	r.svc.rotate()
	r.Proc, r.ServeCode, r.ServeLog = w.startServe(r.env)
	if r.Proc == nil {
		t.Fatalf("serve does not start after the rotation of the installation's key: exit %d\n%s", r.ServeCode, w.redact(tail(r.ServeLog)))
	}
	// The pass counts what did not open, and gives the rest the new version's name.
	underOld := fmt.Sprintf(`SELECT count(*) FROM pandokos.organization_kek WHERE kek_version = '%s'`, b.KEKVersion)
	testutil.Eventually(t, 3*time.Minute, "a pass of the worker to leave only the key that does not open under the old version", func() bool {
		return w.count(r.service, w.db, underOld) == 1 && strings.Contains(w.metrics(r.Proc, "pandokos_vault_rewraps_total"), `pandokos_result="failed"`)
	})
	if got := w.count(r.service, w.db, underOld+fmt.Sprintf(` AND organization_id = '%s'::uuid`, lostID)); got != 1 {
		t.Fatal("the key left under the old version is not the one of the organization whose transit key is missing")
	}
	r.organizationKeysLost = true
	out = r.RecoverLostKey(b.KEKVersion)
	for what, want := range map[string]int{"organization keys destroyed": 1, "credentials revoked": 1, "connection credentials removed": 2, "OAuth applications disabled": 1} {
		if got := scriptCount(t, out, what); got != want {
			t.Errorf("the second run of the script reports %d %s, want %d", got, what, want)
		}
	}
	assertNothingOpens(t, r, lost)
	recoverOrganization(t, r, lost)
	for _, name := range kept {
		if status, seen := r.Call(name); status != 200 || seen != Fingerprint(w.Tenants[name].Credential) {
			t.Errorf("tenant %s, after the recovery of the other: a call gives %d with credential %q, want 200 and its own", name, status, seen)
		}
	}
}

// assertExportRestored is a restore with the key: both destinations of the text export are active, their headers open
// and reach the collectors, and the dump holds neither header.
func assertExportRestored(t *testing.T, w *World, b *Backup) {
	t.Helper()
	x := w.textExports
	r := w.Restore(RestoreSpec{Backup: b, Keys: K1})
	if enabled, headers, endpoint := r.exportSettings(TenantA); !enabled || !headers || endpoint != localhost(x.tenant) {
		t.Errorf("the export of tenant a after the restore: enabled %v, headers %v, to %q: want it as it was", enabled, headers, endpoint)
	}
	if enabled, _, _ := r.exportSettings(TenantB); !enabled {
		t.Error("the export of tenant b, to the destination of its organization, is not on after the restore")
	}
	w.awaitExport(r.mustProc(), TenantA, x.tenant, x.tenantHeader)
	w.awaitExport(r.mustProc(), TenantB, x.organization, x.organizationHeader)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	dump, err := w.sh(ctx, r.service, "pg_restore -f - "+b.Logical)
	if err != nil {
		t.Fatalf("pg_restore of the dump to plain text: %v", err)
	}
	if !strings.Contains(dump, localhost(x.tenant)) || !strings.Contains(dump, localhost(x.organization)) {
		t.Fatal("the dump does not hold the addresses of the destinations: the search for their headers would prove nothing")
	}
	for i, header := range []string{x.tenantHeader, x.organizationHeader} {
		for _, form := range testutil.SecretForms(header) {
			if strings.Contains(dump, form) {
				t.Errorf("the header of destination %d is in the dump", i)
			}
		}
	}
}

// assertExportPaused is what the recovery script leaves of the destinations (the vault guide's "what its loss means").
func assertExportPaused(t *testing.T, r *Restored, out string) {
	t.Helper()
	for _, what := range []string{"pseudonymization export destinations of organizations removed"} {
		if got := scriptCount(t, out, what); got != 1 {
			t.Errorf("the script reports %d %s, want 1", got, what)
		}
	}
	if got := scriptCount(t, out, "pseudonymization exports turned off"); got < 1 {
		t.Errorf("the script reports %d exports turned off, want tenant a's at least", got)
	}
	x := r.W.textExports
	if enabled, headers, endpoint := r.exportSettings(TenantA); enabled || headers || endpoint != localhost(x.tenant) {
		t.Errorf("the export of tenant a after the script: enabled %v, headers %v, to %q: want off, no headers, the address kept", enabled, headers, endpoint)
	}
	code, text, errs := r.mustProc().CLI(r.W.T, r.W.Tenants[TenantB].OrgKeyFile, "organization", "pseudonymization-export", "get", "-o", "json")
	if code == 0 {
		t.Errorf("the destination of the organization is still there after the script:\n%s%s", text, errs)
	}
}

// assertExportWrittenAgain writes both destinations again and holds that they deliver.
func assertExportWrittenAgain(t *testing.T, r *Restored) {
	t.Helper()
	w, x, b := r.W, r.W.textExports, r.W.Tenants[TenantB]
	before := [2]int{len(x.tenant.Requests()), len(x.organization.Requests())}
	// The content of the default policy was sealed under the lost key: nothing is forwarded until it is written again.
	r.WritePolicyAgain(TenantA)
	r.WritePolicyAgain(TenantB)
	for _, name := range []string{TenantA, TenantB} {
		if status, _ := r.Call(name); status != 200 {
			t.Fatalf("tenant %s: a call gives %d", name, status)
		}
	}
	time.Sleep(3 * time.Second) // nothing is to arrive: the export is off and the organization has no destination
	if a, o := len(x.tenant.Requests()), len(x.organization.Requests()); a != before[0] || o != before[1] {
		t.Errorf("text was exported before the destinations were written again: %d and %d exports", a-before[0], o-before[1])
	}
	w.writeTenantExport(r.mustProc())
	w.mustCLIOn(r.mustProc(), b.OrgKeyFile, "organization", "pseudonymization-export", "set", "--file", w.requestFile(map[string]any{
		"endpoint": localhost(x.organization), "headers": map[string]string{"X-Drill": x.organizationHeader}}))
	w.awaitExport(r.mustProc(), TenantA, x.tenant, x.tenantHeader)
	w.awaitExport(r.mustProc(), TenantB, x.organization, x.organizationHeader)
}
