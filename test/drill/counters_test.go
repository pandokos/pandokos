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

			// Without the step: the restored ledger is older than the counters.
			r := w.Restore(RestoreSpec{Backup: b1, Keys: K1, Physical: form.physical})
			if status, _ := r.Call(TenantA); status != 200 && status != 429 {
				t.Fatalf("the first request of the restored installation: %d", status)
			}
			ledger := r.LedgerRows(TenantA)
			stale := w.CounterCount(TenantA)
			t.Logf("R1 (%s) without the step: the counter holds %d, the restored ledger %d (the source had counted %d)", form.name, stale, ledger, counted)
			if stale <= ledger {
				t.Errorf("without the step the counter (%d) must exceed the restored ledger (%d) until the rebase: the test did not reproduce the case", stale, ledger)
			}

			// With the step: the generation is deleted before the instances start.
			r2 := w.Restore(RestoreSpec{Backup: b1, Keys: K1, Physical: form.physical})
			_ = r2
			w.DropCounterGeneration()
			if status, _ := r2.Call(TenantA); status != 200 && status != 429 {
				t.Fatalf("the first request after the step: %d", status)
			}
			if got, want := w.CounterCount(TenantA), r2.LedgerRows(TenantA); got != want {
				t.Errorf("with the step the counter holds %d at the first request, the restored ledger %d: they must be equal", got, want)
			}
			w.Finish("R1-" + form.name)
		})
	}
}
