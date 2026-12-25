//go:build drill

package drill

import (
	"testing"
)

// TestRestoreWithCounterStore is T-1214, case R1 (sprint 8.1, section 5.21), in both forms: a restore with a
// counter store that kept its data. The restored database is older than the counters Valkey still holds. Left
// alone, the counters exceed the restored ledger (too high, the safe direction) until the hourly rebase; the
// difference is observed and recorded. With the step of the guide, the deletion of the generation key before
// the instances start, the counters equal the restored ledger at the first request.
func TestRestoreWithCounterStore(t *testing.T) {
	t.Parallel()
	for _, form := range []struct {
		name     string
		physical bool
	}{{"logical", false}, {"physical", true}} {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			w := NewWorld(t, Options{Counters: true})
			var b1 *Backup
			if form.physical {
				b1 = w.BackupPhysical(B1)
			} else {
				b1 = w.BackupLogical(B1)
			}
			// The physical form recovers to the restore point of the backup: recovering to the end of the archive
			// would lose nothing, and there would be no case.
			until := ""
			if form.physical {
				until = b1.RestorePoint
			}
			// What the source admitted after the backup is counted in the store and will be missing from the
			// restored ledger.
			const after = 7
			for range after {
				if status, _ := w.call(w.proc, TenantA); status != 200 {
					t.Fatalf("a call after the backup: %d", status)
				}
			}
			counted := w.CounterCount(TenantA)
			w.Disaster()
			w.KeepCounterGeneration()

			// Without the step: the restored ledger is older than the counters.
			r := w.Restore(RestoreSpec{Backup: b1, Keys: K1, Physical: form.physical, Until: until})
			if status, _ := r.Call(TenantA); status != 200 && status != 429 {
				t.Fatalf("the first request of the restored installation: %d", status)
			}
			ledger := r.LedgerRows(TenantA)
			stale := w.CounterCount(TenantA)
			t.Logf("R1 (%s) without the step: the counter holds %d, the restored ledger %d (the source had counted %d)", form.name, stale, ledger, counted)
			// The one request made since the restore is counted and not in the ledger as it was restored.
			if stale <= ledger+1 {
				t.Errorf("without the step the counter (%d) must exceed the restored ledger (%d) and the request made since by more than that request until the rebase: the test did not reproduce the case", stale, ledger)
			}

			// With the step: the generation is deleted between 4.4 and 4.5, before the instance starts. The instance of
			// the restore above is stopped first, so that the generation can be kept until the step runs.
			if code := r.Proc.Stop(t); code != 0 {
				t.Fatalf("serve of the restore exited with %d", code)
			}
			w.KeepCounterGeneration()
			r2 := w.Restore(RestoreSpec{Backup: b1, Keys: K1, Physical: form.physical, Until: until, CounterStep: w.DropCounterGeneration})
			if status, _ := r2.Call(TenantA); status != 200 && status != 429 {
				t.Fatalf("the first request after the step: %d", status)
			}
			// The counter is the restored ledger plus the first request itself, which the store counts and the
			// ledger, as it was restored, does not hold.
			if got, want := w.CounterCount(TenantA), r2.LedgerRows(TenantA)+1; got != want {
				t.Errorf("with the step the counter holds %d at the first request, the restored ledger %d and the request: they must be equal", got, want)
			}
			w.Finish("R1-" + form.name)
		})
	}
}
