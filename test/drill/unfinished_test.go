//go:build drill

package drill

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// TestRestoreThatCannotGoOn is what an operator meets when a restore cannot be completed: an archive
// that was cut, and a key service that is away while serve starts.
func TestRestoreThatCannotGoOn(t *testing.T) {
	t.Parallel()
	w := NewWorld(t, Options{Service: true})
	b := w.BackupLogical(B1)
	w.Disaster()

	t.Run("an archive that was cut", func(t *testing.T) {
		defer w.Use(t)()
		w.P.Up(w.T, nil, Source) // the tools of the backup's server make the cut copies
		size := "$(stat -c %s " + b.Logical + ")"
		early, late := *b, *b
		early.Logical, late.Logical = "/backup/dumps/cut-60.dump", "/backup/dumps/cut-end.dump"
		w.run(Source, "head -c $(("+size+" * 6 / 10)) "+b.Logical+" > "+early.Logical+"\nhead -c $(("+size+" - 16)) "+b.Logical+" > "+late.Logical)
		w.shareBackup()
		w.P.Remove(w.T, Source)

		// The check of step 4.2: pg_restore ends with an error.
		restoreCut := func(cut *Backup) *Restored {
			r, said, err := w.TryRestore(RestoreSpec{Backup: cut, Keys: S2})
			if err == nil || !strings.Contains(said, "pg_restore: error") {
				w.T.Fatalf("pg_restore of %s: %v, want its own error\n%s", cut.Logical, err, w.redact(tail(said)))
			}
			return r
		}
		migrateStatus := func(r *Restored) int {
			code, _, _ := w.installation(w.env(r.addr, keyConf{transit: w.service.conf()})).Run(w.T, nil, "migrate", "status")
			return code
		}
		t.Logf("cut at 60%% of its length: migrate status exits %d", migrateStatus(restoreCut(&early)))

		// Cut in the last data, as a large archive cut late is: the schema's checks do not see it, so the
		// guide says that only the end of pg_restore tells.
		r := restoreCut(&late)
		if code := migrateStatus(r); code != 0 {
			t.Errorf("migrate status of an archive cut near its end: exit %d, want 0 (the guide says it may not see the cut)", code)
		}
		if n := w.count(r.service, w.db, `SELECT count(*) FROM pg_policies WHERE schemaname = 'pandokos'`); n != 0 {
			t.Errorf("%d policies exist: the guide says that a partly restored database lacks them", n)
		}
		p, _, _ := w.startServe(w.env(r.addr, keyConf{transit: w.service.conf()}))
		if p != nil {
			p.Stop(w.T)
			t.Error("serve started on a partly restored database")
		}
	})

	t.Run("the key service away while serve starts", func(t *testing.T) {
		defer w.Use(t)()
		r := w.Restore(RestoreSpec{Backup: b, Keys: S2, HoldServe: true})
		data := func() string {
			return w.run(r.service, "pg_dump -U postgres -d "+w.db+" --data-only | sed -e '/^\\\\restrict /d' -e '/^\\\\unrestrict /d' | sha256sum")
		}
		before := data()
		away := func(verb string) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if out, err := w.P.compose(ctx, "--profile", OpenBao, verb, OpenBao); err != nil {
				w.T.Fatalf("docker compose %s: %v\n%s", verb, err, tail(out))
			}
		}
		away("pause") // silent: the service keeps what it holds, and answers nothing
		paused := true
		defer func() {
			if paused {
				away("unpause")
			}
		}()
		p := w.Bin.Serve(w.T, r.env)
		testutil.Eventually(t, time.Minute, "serve to say that the key service does not answer", func() bool {
			return len(logLines(p.Stdout.String(), "key provider unavailable")) > 0
		})
		time.Sleep(10 * time.Second) // it goes on waiting
		select {
		case <-p.Exited():
			t.Fatalf("serve ended (exit %d) while the key service was away:\n%s", p.Code(), w.redact(tail(p.Stdout.String())))
		default:
		}
		if n := len(logLines(p.Stdout.String(), "listening")); n != 0 {
			t.Errorf("serve opened %d listeners while the key service was away", n)
		}
		if got := data(); got != before {
			t.Error("the data of the restored database changed while serve was waiting for the key service")
		}
		away("unpause")
		paused = false
		w.Step(Step45, func() { r.Proc, r.ServeCode, r.ServeLog = w.awaitServe(p) })
		if r.Proc == nil {
			t.Fatalf("serve did not start when the key service was back (exit %d):\n%s", r.ServeCode, w.redact(startupError(r.ServeLog)))
		}
		if status, seen := r.Call(TenantA); status != 200 || seen != Fingerprint(w.Tenants[TenantA].Credential) {
			t.Errorf("tenant a after the start: %d, credential %q", status, seen)
		}
	})
	w.Finish("R")
}
