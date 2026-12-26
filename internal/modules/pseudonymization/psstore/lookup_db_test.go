package psstore

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/test/boundtest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// The applied policy of a call is read in the stage of the call: a database that never answers, or a lock on the
// table of the policies, ends it with an error, never with "no policy".
func TestAppliedPolicyIsBounded(t *testing.T) {
	t.Parallel()
	tid, err := tenant.ParseID("0192f0f0-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	const account = "0192f0f0-2222-7000-8000-000000000001"
	read := func(t *testing.T, s *Store) {
		t.Helper()
		var got Applied
		err := boundtest.Bounded(t, "the applied policy", func(ctx context.Context) (err error) {
			got, err = s.AppliedPolicy(ctx, tid, account)
			return err
		})
		if err == nil {
			t.Errorf("no error: source %q", got.Source)
		}
	}
	t.Run("a silent database", func(t *testing.T) {
		t.Parallel()
		read(t, New(Options{DB: boundtest.SilentStore(t, store.RoleGateway, 1), Lists: names.Load()}))
	})
	t.Run("a locked table", func(t *testing.T) {
		t.Parallel()
		d := dbtest.NewMigrated(t)
		s := New(Options{DB: d.Open(t, store.RoleGateway), Lists: names.Load()})
		d.Lock(t, "pseudonymization_policy")
		read(t, s)
	})
}
