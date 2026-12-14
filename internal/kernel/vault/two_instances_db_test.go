package vault_test

import (
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// TestRewrapTwoInstances is T-1198: two re-wrappers on one database, passes run together, re-wrap every data
// key once and only once, retire the old version, and every credential still opens.
func TestRewrapTwoInstances(t *testing.T) {
	t.Parallel()
	const n = 30
	w := newRotWorld(t, n)
	before := w.dataKeys(t)
	if got := w.d.ActivateKEK(t, w.k[1].Version); got != "activated" {
		t.Fatal(got)
	}
	logs := &testutil.LogBuffer{}
	a := &vault.Rewrapper{DB: w.d.Open(t, store.RoleWorker), Keyring: vault.InstallationKeyring(vaulttest.Provider(t, w.k[1], w.k[0])), Logger: newLogger(logs)}
	b := &vault.Rewrapper{DB: w.d.Open(t, store.RoleWorker), Keyring: vault.InstallationKeyring(vaulttest.Provider(t, w.k[1], w.k[0])), Logger: newLogger(logs)}
	errs := testutil.Concurrently(t, 20, func(int) error { return a.Pass(ctx(t)) }, func(int) error { return b.Pass(ctx(t)) })
	if len(errs) != 0 {
		t.Errorf("%d passes failed, the first: %v", len(errs), errs[0])
	}
	if total := a.Stats().OK + b.Stats().OK; total != n {
		t.Errorf("the two re-wrappers wrapped %d data keys in all (%d and %d), want exactly %d: a key is re-wrapped once", total, a.Stats().OK, b.Stats().OK, n)
	}
	if n1, n2 := w.d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE kek_version = $1`, w.k[0].Version),
		w.d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE kek_version = $1`, w.k[1].Version); n1 != 0 || n2 != n {
		t.Errorf("data keys under version 1: %d, under version 2: %d; want 0 and %d", n1, n2, n)
	}
	for tid, was := range before {
		if now := w.dataKeys(t)[tid]; now[0] != was[0] || now[1] != was[1] {
			t.Errorf("the id or the version of a data key changed: %v -> %v", was, now)
		}
	}
	if got := w.digest(t, `SELECT state FROM pandokos.kek_version WHERE id = $1`, w.k[0].Version); got != "retired" {
		t.Errorf("version 1 is %s, want retired", got)
	}
	if c := w.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'kek.retire' AND resource_id = $1`, w.k[0].Version); c != 1 {
		t.Errorf("%d kek.retire rows, want 1", c)
	}
	only2 := w.opener(t, logs, vaulttest.Provider(t, w.k[1]), 5*time.Second, time.Minute, nil)
	for _, tid := range w.tenants {
		got, err := open(t, only2, principalFor(tid, ""), "openai")
		if err != nil || got.Secret.Reveal() != w.plain[tid] {
			t.Errorf("the credential of %s after two re-wrappers: %v", tid, err)
		}
	}
}
