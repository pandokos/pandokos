package vault_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// activeVersion is the version of the key-encryption key that the provider wraps with now.
func activeVersion(t *testing.T, p vault.KeyProvider) string {
	t.Helper()
	v, _, err := p.Wrap(ctx(t), make([]byte, 32), []byte("version probe"))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// unwrapDataKey reads the data key of a tenant as the admin role may (it holds SELECT on the
// table) and unwraps it with the provider, to check what the Sealer stored.
func unwrapDataKey(t *testing.T, w *vworld, tid tenant.ID, version int32) *vault.DataKey {
	t.Helper()
	var row kqueries.GetDataKeyRow
	err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		row, err = kqueries.New(tx).GetDataKey(c, version)
		return err
	})
	if err != nil {
		t.Fatalf("read the data key: %v", err)
	}
	raw, err := w.prov.Unwrap(ctx(t), row.KekVersion, row.WrappedKey, vault.DataAAD(tid, version))
	if err != nil {
		t.Fatalf("unwrap the data key: %v", err)
	}
	dk, err := vault.NewDataKey(raw, gatewayDomain(t), tid, version)
	if err != nil {
		t.Fatal(err)
	}
	return dk
}

func count(t *testing.T, w *vworld, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := w.d.Super(t).QueryRow(ctx(t), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// TestSealerDB is T-324.
func TestSealerDB(t *testing.T) {
	t.Parallel()
	w := newVWorld(t)
	version := activeVersion(t, w.prov)

	t.Run("EnsureDataKey inside Provision", func(t *testing.T) {
		w.d.AllowTenantWithoutOrganization(t) // CreateTenant writes a tenant alone
		var tid tenant.ID
		err := w.admin.Provision(ctx(t), func(c context.Context, tx store.Tx, bind func(context.Context, tenant.ID) error) error {
			tn, err := kqueries.New(tx).CreateTenant(c, kqueries.CreateTenantParams{Name: "provisioned"})
			if err != nil {
				return err
			}
			if tid, err = tenant.ParseID(tn.ID); err != nil {
				return err
			}
			if err := bind(c, tid); err != nil {
				return err
			}
			created, kek, err := w.sealer.EnsureDataKey(c, tx, tid)
			if err != nil || !created || kek != version {
				return fmt.Errorf("EnsureDataKey: created=%v kek=%q: %w", created, kek, err)
			}
			again, kek2, err := w.sealer.EnsureDataKey(c, tx, tid)
			if err != nil || again || kek2 != version {
				return fmt.Errorf("the second EnsureDataKey: created=%v kek=%q: %w", again, kek2, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid AND version = 1 AND kek_version = $2`, tid.String(), version); n != 1 {
			t.Errorf("%d data keys of version 1 for the new tenant", n)
		}
		var rows int
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.kek_version WHERE id = $1 AND provider = 'local'`, version).Scan(&rows); err != nil || rows != 1 {
			t.Errorf("the version %s is registered %d times: %v", version, rows, err)
		}
		// The key is the one the provider unwrapped, and is 32 bytes.
		_ = unwrapDataKey(t, w, tid, 1)
		// A transaction that fails takes the key with it.
		var failed tenant.ID
		err = w.admin.Provision(ctx(t), func(c context.Context, tx store.Tx, bind func(context.Context, tenant.ID) error) error {
			tn, err := kqueries.New(tx).CreateTenant(c, kqueries.CreateTenantParams{Name: "rolled-back"})
			if err != nil {
				return err
			}
			if failed, err = tenant.ParseID(tn.ID); err != nil {
				return err
			}
			if err := bind(c, failed); err != nil {
				return err
			}
			if _, _, err := w.sealer.EnsureDataKey(c, tx, failed); err != nil {
				return err
			}
			return errors.New("abort")
		})
		if err == nil {
			t.Fatal("the transaction did not fail")
		}
		if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, failed.String()); n != 0 {
			t.Errorf("a rolled-back transaction left %d data keys", n)
		}
	})

	t.Run("a tenant without a data key gets one at its first Seal", func(t *testing.T) {
		tid := w.d.SeedTenant(t, "seeded")
		if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); n != 0 {
			t.Fatalf("a seeded tenant has %d data keys", n)
		}
		credID, plaintext := "0192f0f0-1111-7000-8000-0000000000aa", fixtures.CanaryCredential
		var first, second vault.Sealed
		err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			var err error
			if first, err = w.sealer.Seal(c, tx, tid, credID, secret.New(plaintext)); err != nil {
				return err
			}
			second, err = w.sealer.Seal(c, tx, tid, credID, secret.New(plaintext))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if !first.DataKeyCreated || second.DataKeyCreated {
			t.Errorf("DataKeyCreated is %v then %v, want true then false", first.DataKeyCreated, second.DataKeyCreated)
		}
		for i, s := range []vault.Sealed{first, second} {
			if s.KeyVersion != 1 || s.KEKVersion != version || len(s.Secret) != len(plaintext)+29 || s.Secret[0] != 0x01 {
				t.Errorf("seal %d: version %d, kek %q, %d bytes", i, s.KeyVersion, s.KEKVersion, len(s.Secret))
			}
			if bytes.Contains(s.Secret, []byte(plaintext[:12])) {
				t.Errorf("seal %d holds the plaintext", i)
			}
		}
		if bytes.Equal(first.Secret, second.Secret) {
			t.Error("two seals are equal")
		}
		dk := unwrapDataKey(t, w, tid, 1)
		for i, s := range []vault.Sealed{first, second} {
			got, err := dk.Open(credID, s.Secret)
			if err != nil || string(got) != plaintext {
				t.Errorf("seal %d does not open with the stored data key: %v", i, err)
			}
			if s.Fingerprint != fingerprintOf(t, dk, []byte(plaintext)) || s.Hint != vault.Hint(plaintext) {
				t.Errorf("seal %d: fingerprint or hint differ from the ones of the data key", i)
			}
		}
		if first.Fingerprint != second.Fingerprint {
			t.Error("one secret, two fingerprints")
		}
		if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); n != 1 {
			t.Errorf("%d data keys after two seals", n)
		}
	})

	t.Run("twenty concurrent first seals leave one data key and twenty credentials that open", func(t *testing.T) {
		tid := w.d.SeedTenant(t, "concurrent")
		const n = 20
		var wg sync.WaitGroup
		ids := make([]string, n)
		errs := make([]error, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// One provider per credential: this test is about the data key, not the default.
				provider := fmt.Sprintf("provider-%02d", i)
				if _, err := w.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.provider (name, api_family) VALUES ($1, 'openai')`, provider); err != nil {
					errs[i] = err
					return
				}
				errs[i] = w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
					q := queries.New(tx)
					id, err := q.NewCredentialID(c)
					if err != nil {
						return err
					}
					sealed, err := w.sealer.Seal(c, tx, tid, id, secret.New(fmt.Sprintf("synthetic-concurrent-secret-%02d", i)))
					if err != nil {
						return err
					}
					ids[i] = id
					_, err = q.CreateCredential(c, queries.CreateCredentialParams{TenantID: tid.String(), ID: id, Provider: provider, Label: "main",
						KeyVersion: sealed.KeyVersion, Secret: sealed.Secret, Fingerprint: sealed.Fingerprint, Hint: sealed.Hint})
					return err
				})
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("seal %d: %v", i, err)
			}
		}
		if got := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); got != 1 {
			t.Errorf("%d data keys, want 1", got)
		}
		if got := count(t, w, `SELECT count(*) FROM pandokos.provider_credential WHERE tenant_id = $1::uuid`, tid.String()); got != n {
			t.Errorf("%d credentials, want %d", got, n)
		}
		dk := unwrapDataKey(t, w, tid, 1)
		for i, id := range ids {
			var sealed []byte
			if err := w.d.Super(t).QueryRow(ctx(t), `SELECT secret FROM pandokos.provider_credential WHERE id = $1::uuid`, id).Scan(&sealed); err != nil {
				t.Fatal(err)
			}
			got, err := dk.Open(id, sealed)
			if err != nil || string(got) != fmt.Sprintf("synthetic-concurrent-secret-%02d", i) {
				t.Errorf("credential %d does not open with the one data key: %v", i, err)
			}
		}
	})

	t.Run("the version of the key-encryption key is registered once", func(t *testing.T) {
		if got := count(t, w, `SELECT count(*) FROM pandokos.kek_version`); got != 1 {
			t.Errorf("%d versions are registered, want 1", got)
		}
		if got := count(t, w, `SELECT count(*) FROM pandokos.kek_version WHERE id = $1 AND provider = 'local'`, version); got != 1 {
			t.Errorf("the version %s is registered %d times", version, got)
		}
	})

	t.Run("the admin role cannot read the sealed secret, so the Sealer never asked", func(t *testing.T) {
		tid := w.d.SeedTenant(t, "no-read")
		w.createCredential(t, w.sealer, tid, "openai", "main", fixtures.CanaryCredential)
		// The control: the same role is refused the column. Everything the Sealer did above ran
		// as that role, in that session, and succeeded; no statement of it can have read `secret`.
		err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			var b []byte
			return tx.QueryRow(c, `SELECT secret FROM pandokos.provider_credential LIMIT 1`).Scan(&b)
		})
		if store.SQLState(err) != "42501" {
			t.Errorf("the admin role read the sealed secret: %v", err)
		}
	})

	t.Run("a failing provider is unavailable, not a half-written key", func(t *testing.T) {
		bad := &failingProvider{KeyProvider: w.prov}
		sealer, err := vault.NewSealer(vault.InstallationKeyring(bad), gatewayDomain(t))
		if err != nil {
			t.Fatal(err)
		}
		tid := w.d.SeedTenant(t, "failing")
		err = w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			_, err := sealer.Seal(c, tx, tid, "0192f0f0-1111-7000-8000-0000000000bb", secret.New("synthetic-secret-0001"))
			return err
		})
		if err == nil {
			t.Fatal("Seal succeeded with a provider that cannot wrap")
		}
		if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String()); n != 0 {
			t.Errorf("%d data keys after a failed wrap", n)
		}
		// Another tenant whose data key exists, with a provider that cannot unwrap it.
		tid2 := w.d.SeedTenant(t, "failing-unwrap")
		w.createCredential(t, w.sealer, tid2, "openai", "main", "synthetic-secret-0002")
		bad.unwrapFails = true
		err = w.admin.WithTenant(ctx(t), tid2, func(c context.Context, tx store.Tx) error {
			_, err := sealer.Seal(c, tx, tid2, "0192f0f0-1111-7000-8000-0000000000cc", secret.New("synthetic-secret-0003"))
			return err
		})
		if !errors.Is(err, vault.ErrUnavailable) {
			t.Errorf("a data key that does not unwrap: %v, want ErrUnavailable", err)
		}
		var se *vault.SealError
		if !errors.As(err, &se) || se.Cause != "data_key_unwrap" || se.TenantID != tid2 || se.DataKeyVersion != 1 || se.KEKVersion == "" ||
			se.CredentialID != "0192f0f0-1111-7000-8000-0000000000cc" {
			t.Errorf("a provider that fails to unwrap: %+v", se)
		}
		// A KEK version the provider does not hold is another class.
		bad.unwrapFails, bad.unwrapErr = true, vault.ErrKeyVersionUnknown
		err = w.admin.WithTenant(ctx(t), tid2, func(c context.Context, tx store.Tx) error {
			_, err := sealer.Seal(c, tx, tid2, "0192f0f0-1111-7000-8000-0000000000dd", secret.New("synthetic-secret-0004"))
			return err
		})
		if !errors.Is(err, vault.ErrUnavailable) || !errors.As(err, &se) || se.Cause != "kek_unavailable" {
			t.Errorf("a KEK version that is unknown: %v (%+v)", err, se)
		}
		if err != nil {
			testutil.AssertAbsent(t, "the error", err.Error(), testutil.SecretForms("synthetic-secret-0003")...)
		}
	})
}

// failingProvider is a provider that works through the real one until it is told to fail wrapping
// (the default) or unwrapping.
type failingProvider struct {
	vault.KeyProvider
	unwrapFails bool
	// unwrapErr, when set, is the error of Unwrap while unwrapFails; the default is ErrUnwrap.
	unwrapErr error
}

func (f *failingProvider) Wrap(c context.Context, plaintext, aad []byte) (string, []byte, error) {
	if !f.unwrapFails {
		return "", nil, errors.New("the provider is out of reach")
	}
	return f.KeyProvider.Wrap(c, plaintext, aad)
}

func (f *failingProvider) Unwrap(c context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if f.unwrapFails {
		if f.unwrapErr != nil {
			return nil, f.unwrapErr
		}
		return nil, vault.ErrUnwrap
	}
	return f.KeyProvider.Unwrap(c, version, wrapped, aad)
}

// TestCheck is T-328.
func TestCheck(t *testing.T) {
	t.Parallel()
	w := newVWorld(t)
	version := activeVersion(t, w.prov)

	t.Run("an empty database passes and names the active version", func(t *testing.T) {
		before := count(t, w, `SELECT count(*) FROM pandokos.kek_version`) // the one dbtest activated
		got, err := vault.Check(ctx(t), w.admin, w.prov)
		if err != nil || got != version {
			t.Errorf("Check = %q, %v; want %q", got, err, version)
		}
		if n := count(t, w, `SELECT count(*) FROM pandokos.kek_version`); n != before {
			t.Errorf("Check changed the versions from %d to %d: it must only read", before, n)
		}
	})

	t.Run("a registered version of this provider passes", func(t *testing.T) {
		w := newVWorld(t)
		tid := w.d.SeedTenant(t, "registered")
		w.createCredential(t, w.sealer, tid, "openai", "main", "synthetic-secret-0001")
		if got, err := vault.Check(ctx(t), w.admin, w.prov); err != nil || got != activeVersion(t, w.prov) {
			t.Errorf("Check = %q, %v", got, err)
		}
	})

	t.Run("a registered version of another key fails and names the version", func(t *testing.T) {
		w := newVWorld(t)
		key, err := vault.GenerateLocalKey()
		if err != nil {
			t.Fatal(err)
		}
		other, err := vault.NewLocalProvider(key)
		if err != nil {
			t.Fatal(err)
		}
		otherSealer, err := vault.NewSealer(vault.InstallationKeyring(other), gatewayDomain(t))
		if err != nil {
			t.Fatal(err)
		}
		otherVersion := activeVersion(t, other)
		// The database knows the other key only: the version of this provider is unknown to it (were it
		// retiring, the answer would be that it was replaced, TestActivateAtStart).
		w.d.UseKEK(t, otherVersion)
		tid := w.d.SeedTenant(t, "other-key")
		w.createCredential(t, otherSealer, tid, "openai", "main", "synthetic-secret-0001")
		_, err = vault.Check(ctx(t), w.admin, w.prov)
		if err == nil {
			t.Fatal("Check passed with a database wrapped by another key")
		}
		want := "the database holds data keys wrapped by key-encryption key version " + otherVersion +
			" which this configuration does not provide; see docs/operations/vault.md"
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error is %q\nwant it to contain %q", err.Error(), want)
		}
		// No byte of any key is in the message.
		for _, k := range [][]string{testutil.SecretForms(key.Reveal())} {
			testutil.AssertAbsent(t, "the error of Check", err.Error(), k...)
		}
	})

	t.Run("a registered version of another provider fails unless the router owns it", func(t *testing.T) {
		w := newVWorld(t)
		version := activeVersion(t, w.prov)
		if _, err := w.d.Super(t).Exec(ctx(t), `UPDATE pandokos.kek_version SET provider = 'vault-transit' WHERE id = $1`, version); err != nil {
			t.Fatal(err)
		}
		_, err := vault.Check(ctx(t), w.admin, w.prov)
		if err == nil || !strings.Contains(err.Error(), version) {
			t.Errorf("a version registered by another provider: %v", err)
		}
		// A version of the provider "transit" is not served by a key file, and is served by a router
		// that holds a provider of that name.
		const other = "transit-0123456789abcdef-v1"
		if _, err := w.d.Super(t).Exec(ctx(t), `UPDATE pandokos.kek_version SET provider = 'local' WHERE id = $1`, version); err != nil {
			t.Fatal(err)
		}
		if _, err := w.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.kek_version (id, provider) VALUES ($1, 'transit')`, other); err != nil {
			t.Fatal(err)
		}
		if _, err := vault.Check(ctx(t), w.admin, w.prov); err == nil || !strings.Contains(err.Error(), other) {
			t.Errorf("a version of another provider with no router: %v", err)
		}
		owner := &fakeProvider{name: "transit", version: other}
		if v, err := vault.Check(ctx(t), w.admin, router(t, w.prov, owner)); err != nil || v != version {
			t.Errorf("a router that owns the version: %q, %v", v, err)
		}
	})

	t.Run("the negative probe is part of the check", func(t *testing.T) {
		w := newVWorld(t)
		ignores := &fakeProvider{name: "local", version: activeVersion(t, w.prov)}
		if _, err := vault.Check(ctx(t), w.admin, ignores); !errors.Is(err, vault.ErrAADNotBound) {
			t.Errorf("a provider that unwraps under other associated data: %v, want ErrAADNotBound", err)
		}
	})

	t.Run("one bad version among good ones fails", func(t *testing.T) {
		w := newVWorld(t)
		if _, err := w.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.kek_version (id, provider) VALUES ('local-0000000000000000', 'local')`); err != nil {
			t.Fatal(err)
		}
		_, err := vault.Check(ctx(t), w.admin, w.prov)
		if err == nil || !strings.Contains(err.Error(), "local-0000000000000000") {
			t.Errorf("one version the provider cannot serve: %v", err)
		}
	})
}

var rePsqlVar = regexp.MustCompile(`(^|[^:]):('?)[A-Za-z_][A-Za-z0-9_]*('?)`)

// TestLostKeyRecovery is T-329.
func TestLostKeyRecovery(t *testing.T) {
	t.Parallel()
	w := newVWorld(t) // the provider "lost"
	lostVersion := activeVersion(t, w.prov)
	kept := vaulttest.NewKeyProvider(t)
	keptSealer, err := vault.NewSealer(vault.InstallationKeyring(kept), gatewayDomain(t))
	if err != nil {
		t.Fatal(err)
	}
	keptVersion := activeVersion(t, kept)
	if keptVersion == lostVersion {
		t.Fatal("two generated keys have one version")
	}

	// Two tenants sealed under the lost version (one with an active and one with a disabled
	// credential), one under the version that is kept.
	lost1, lost2, ok1 := w.d.SeedTenant(t, "lost-one"), w.d.SeedTenant(t, "lost-two"), w.d.SeedTenant(t, "kept-one")
	cLost1 := w.createCredential(t, w.sealer, lost1, "openai", "main", "synthetic-secret-lost-1")
	cLost2 := w.createCredential(t, w.sealer, lost2, "openai", "main", "synthetic-secret-lost-2")
	w.setState(t, lost2, cLost2, "disabled")
	orgLost := dbtest.NewOrganization(t, w.d)
	w.d.SeedOrganizationKEK(t, orgLost) // wrapped under the lost version
	w.d.ActivateKEK(t, keptVersion)     // the kept key is now the active one; the lost version retires
	orgKept := dbtest.NewOrganization(t, w.d)
	w.d.SeedOrganizationKEK(t, orgKept) // wrapped under the version that is kept
	// Data keys in the organization form, rows only (the guards judge a wrap in flight, so they are off for the
	// insert): one under the organization key that the lost version wraps, and one under an organization key
	// already wrapped again by the kept version whose label the re-wrap pass has not changed yet.
	tOrgLost, tOrgMoved := w.d.SeedOrganizationTenant(t, orgLost, "org-lost"), w.d.SeedOrganizationTenant(t, orgKept, "org-moved")
	for _, id := range []tenant.ID{tOrgLost, tOrgMoved} {
		if _, err := w.d.Super(t).Exec(ctx(t), `BEGIN; SET LOCAL session_replication_role = replica;
			INSERT INTO pandokos.tenant_data_key (tenant_id, version, kek_version, wrapped_key)
			VALUES ('`+id.String()+`', 1, '`+lostVersion+`', '\x0300000001'::bytea || decode(repeat('cd', 40), 'hex')); COMMIT`); err != nil {
			t.Fatalf("seed an organization-form data key: %v", err)
		}
	}
	cKept := w.createCredential(t, keptSealer, ok1, "openai", "main", "synthetic-secret-kept-1")
	if n := count(t, w, `SELECT count(*) FROM pandokos.kek_version`); n != 2 {
		t.Fatalf("%d versions registered before the recovery, want 2", n)
	}

	// Sprint 12.3 (F-1, the test is changed): the signing secret of an event destination is sealed under
	// the same data keys. A destination of a tenant sealed under the lost version, with a previous secret
	// still in force, and one of the tenant sealed under the kept version.
	seedDestination := func(sealer *vault.Sealer, id tenant.ID, name string) string {
		t.Helper()
		destID := testutil.RandomUUID()
		err := w.admin.WithTenant(ctx(t), id, func(c context.Context, tx store.Tx) error {
			sealed, err := sealer.SealNamed(c, tx, id, vault.KindWebhookSecret, destID, secret.New(dbtest.NewWebhookSecret(t)))
			if err != nil {
				return err
			}
			_, err = kqueries.New(tx).CreateEventDestination(c, kqueries.CreateEventDestinationParams{ID: destID, Name: name, Url: "https://hooks.example.test/" + name,
				EventTypes: []string{}, Enabled: true, Secret: sealed.Secret, SecretKeyVersion: sealed.KeyVersion})
			return err
		})
		if err != nil {
			t.Fatalf("seed a destination: %v", err)
		}
		return destID
	}
	dLost, dKept := seedDestination(w.sealer, lost1, "hook-lost"), seedDestination(keptSealer, ok1, "hook-kept")
	for _, id := range []string{dLost, dKept} {
		if _, err := w.d.Super(t).Exec(ctx(t), `UPDATE pandokos.event_destination SET cursor_seq = 7,
			previous_secret = secret, previous_secret_key_version = secret_key_version, previous_secret_expires_at = now() + interval '1 hour' WHERE id = $1::uuid`, id); err != nil {
			t.Fatal(err)
		}
	}
	type destRow struct {
		enabled        bool
		cursor         int64
		previous       bool
		keyVersion     int32
		previousExpiry bool
	}
	destState := func(id string) destRow {
		var r destRow
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT enabled, cursor_seq, previous_secret IS NOT NULL, secret_key_version, previous_secret_expires_at IS NOT NULL
			FROM pandokos.event_destination WHERE id = $1::uuid`, id).Scan(&r.enabled, &r.cursor, &r.previous, &r.keyVersion, &r.previousExpiry); err != nil {
			t.Fatal(err)
		}
		return r
	}
	keptBefore := destState(dKept)

	// Sprint 13.3: the webhook of an organization is sealed under the organization's key. One whose key the lost
	// version wraps, with a previous secret in force, and one of the organization whose key is kept.
	webhookState := func(org string) (enabled, previous bool) {
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT enabled, previous_secret IS NOT NULL FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, org).
			Scan(&enabled, &previous); err != nil {
			t.Fatal(err)
		}
		return enabled, previous
	}
	for _, org := range []string{orgLost.String(), orgKept.String()} {
		if _, err := w.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version)
			VALUES ($1::uuid, 'https://hooks.example.test/organization', decode(repeat('ef', 40), 'hex'), 1)`, org); err != nil {
			t.Fatalf("seed an organization webhook: %v", err)
		}
		if _, err := w.d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization_event_webhook SET previous_secret = secret, previous_secret_key_version = 1,
			previous_secret_expires_at = now() + interval '1 hour' WHERE organization_id = $1::uuid`, org); err != nil {
			t.Fatalf("seed the previous secret of an organization webhook: %v", err)
		}
	}

	// Sprint 13.4: the client secret of an organization's sign-in provider is sealed under the organization's key
	// too. One whose key the lost version wraps and one of the organization whose key is kept.
	providerEnabled := func(org string) (enabled bool) {
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT enabled FROM pandokos.organization_signin_provider WHERE organization_id = $1::uuid`, org).Scan(&enabled); err != nil {
			t.Fatal(err)
		}
		return enabled
	}
	for _, org := range []string{orgLost.String(), orgKept.String()} {
		if _, err := w.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.organization_signin_provider (organization_id, issuer, client_id, client_secret, client_secret_key_version)
			VALUES ($1::uuid, 'https://idp.example.test/realm', 'pandokos', decode(repeat('ab', 40), 'hex'), 1)`, org); err != nil {
			t.Fatalf("seed a sign-in provider: %v", err)
		}
	}

	// F-40: the credential broker seals under both keys: what a connection holds under the tenant's data key, the
	// client secret of an OAuth application under the organization's. One set of an organization and a tenant whose
	// keys are lost, one of an organization and a tenant whose keys stay. Rows only, with the guards off: the sealed
	// bytes are nobody's. The call that works again after the recovery is instance.TestBrokerLostKeyRecovery.
	for _, s := range []struct {
		org    string
		tenant tenant.ID
	}{{orgLost.String(), tOrgLost}, {orgKept.String(), tOrgMoved}} {
		if _, err := w.d.Super(t).Exec(ctx(t), strings.NewReplacer("{org}", s.org, "{tenant}", s.tenant.String()).Replace(`BEGIN;
			SET LOCAL session_replication_role = replica;
			INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
			SELECT '{org}', pandokos.uuid_v7(), 'credential-broker/oauth-application', decode(repeat('ab', 40), 'hex'), 1;
			INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id)
			SELECT organization_id, id, 'crm-app', 'https://api.example.test', 'https://auth.example.test/authorize', 'https://auth.example.test/token', 'pandokos'
			  FROM pandokos.organization_secret WHERE organization_id = '{org}';
			INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme) VALUES
				('{tenant}', 'static', 'https://api.example.test', 'bearer'), ('{tenant}', 'stopped', 'https://api.example.test', 'bearer');
			UPDATE pandokos.connection SET enabled = false WHERE tenant_id = '{tenant}' AND name = 'stopped';
			INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, token_url, client_id, client_auth) VALUES
				('{tenant}', 'machine', 'https://api.example.test', 'oauth2_client_credentials', 'https://auth.example.test/token', 'machine', 'basic');
			INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id)
			SELECT '{tenant}', n, 'oauth2_authorization_code', a.id
			  FROM pandokos.organization_oauth_application a, unnest(ARRAY['person', 'started', 'refused']) n WHERE a.organization_id = '{org}';
			INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
			SELECT tenant_id, pandokos.uuid_v7(), id, 1, decode(repeat('ab', 40), 'hex'), repeat('0', 32)
			  FROM pandokos.connection WHERE tenant_id = '{tenant}' AND application_id IS NULL;
			INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at)
			SELECT tenant_id, id, 1, 1, pandokos.uuid_v7(), decode(repeat('ab', 40), 'hex'), now()
			  FROM pandokos.connection WHERE tenant_id = '{tenant}' AND name IN ('machine', 'person');
			INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, failure, failed_at)
			SELECT tenant_id, id, 1, 'invalid_grant', now() FROM pandokos.connection WHERE tenant_id = '{tenant}' AND name = 'refused';
			INSERT INTO pandokos.connection_consent (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version, verifier_sealed, redirect_uri, expires_at)
			SELECT tenant_id, id, pandokos.uuid_v7(), 1, 1, sha256(id::text::bytea), 1, decode(repeat('ab', 40), 'hex'), 'https://broker.example.test/-/oauth/callback', now() + interval '10 minutes'
			  FROM pandokos.connection WHERE tenant_id = '{tenant}' AND name = 'started';
			INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version, key_version, token_id, token_sealed, refresh)
			SELECT tenant_id, pandokos.uuid_v7(), id, name, application_id, 1, 1, pandokos.uuid_v7(), decode(repeat('ab', 40), 'hex'), true
			  FROM pandokos.connection WHERE tenant_id = '{tenant}' AND name = 'refused';
			COMMIT`)); err != nil {
			t.Fatalf("seed the rows of the credential broker: %v", err)
		}
	}
	// brokerState is what is left of a set: connections, credentials, grants, those with a token, started consents,
	// queued revocations and enabled applications.
	brokerState := func(org string, id tenant.ID) (s [7]int) {
		t.Helper()
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT (SELECT count(*) FROM pandokos.connection WHERE tenant_id = $1::uuid),
			(SELECT count(*) FROM pandokos.connection_credential WHERE tenant_id = $1::uuid),
			(SELECT count(*) FROM pandokos.connection_grant WHERE tenant_id = $1::uuid),
			(SELECT count(*) FROM pandokos.connection_grant WHERE tenant_id = $1::uuid AND key_version IS NOT NULL),
			(SELECT count(*) FROM pandokos.connection_consent WHERE tenant_id = $1::uuid),
			(SELECT count(*) FROM pandokos.connection_revocation WHERE tenant_id = $1::uuid),
			(SELECT count(*) FROM pandokos.organization_oauth_application WHERE organization_id = $2::uuid AND enabled)`, id.String(), org).
			Scan(&s[0], &s[1], &s[2], &s[3], &s[4], &s[5], &s[6]); err != nil {
			t.Fatal(err)
		}
		return s
	}
	brokerWhole := [7]int{6, 3, 3, 2, 1, 1, 1}
	for _, s := range [][7]int{brokerState(orgLost.String(), tOrgLost), brokerState(orgKept.String(), tOrgMoved)} {
		if s != brokerWhole {
			t.Fatalf("the seeded rows of the credential broker: %v, want %v", s, brokerWhole)
		}
	}
	// recoverVersion runs the script for a version and returns its report.
	recoverVersion := func(src, version string) (map[string]string, error) {
		t.Helper()
		results, err := w.d.Super(t).PgConn().Exec(ctx(t), strings.ReplaceAll(src, ":'kek_version'", "'"+version+"'")).ReadAll()
		if err != nil {
			return nil, err
		}
		report := map[string]string{}
		for _, row := range results[len(results)-1].Rows {
			report[string(row[0])] = string(row[1])
		}
		return report, nil
	}

	// The script, with its one variable replaced by a quoted literal.
	script, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "deploy", "postgres", "recover-lost-kek.sql"))
	if err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	src := string(script)
	if !strings.Contains(src, ":'kek_version'") {
		t.Fatal("the script does not use the variable :'kek_version'")
	}
	for _, m := range rePsqlVar.FindAllStringSubmatch(strings.ReplaceAll(src, ":'kek_version'", "''"), -1) {
		t.Errorf("the script uses a psql variable besides kek_version: %q", m[0])
	}
	// A version that does not exist changes nothing.
	lostBefore := destState(dLost)
	if _, err := w.d.Super(t).Exec(ctx(t), strings.ReplaceAll(src, ":'kek_version'", "'local-ffffffffffffffff'")); err != nil {
		t.Fatalf("the script for an unknown version failed: %v", err)
	}
	if got := destState(dLost); got != lostBefore || destState(dKept) != keptBefore {
		t.Errorf("a run for a version that does not exist changed a destination: %+v then %+v", lostBefore, got)
	}
	if got := brokerState(orgLost.String(), tOrgLost); got != brokerWhole {
		t.Errorf("a run for a version that does not exist changed the rows of the credential broker: %v", got)
	}
	report, err := recoverVersion(src, lostVersion)
	if err != nil {
		t.Fatalf("the script failed: %v", err)
	}
	// F-40: nothing that the lost key sealed is left to be opened, the connections stay, a grant that holds only a
	// failure stays, the application is stopped, and each number is reported; the other set is untouched.
	if got, want := brokerState(orgLost.String(), tOrgLost), ([7]int{6, 0, 1, 0, 0, 0, 0}); got != want {
		t.Errorf("the credential broker of the lost keys after the script (connections, credentials, grants, with a token, started consents, queued revocations, enabled applications): %v, want %v", got, want)
	}
	if got := brokerState(orgKept.String(), tOrgMoved); got != brokerWhole {
		t.Errorf("the credential broker of the kept keys was touched: %v, want %v", got, brokerWhole)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.organization_oauth_application WHERE organization_id = $1::uuid`, orgLost.String()); n != 1 {
		t.Error("the application was deleted: its addresses, client and scopes are configuration the organization keeps")
	}
	for what, want := range map[string]string{"connection credentials removed": "3", "connection tokens removed": "2", "started consents removed": "1",
		"queued revocations removed": "1", "OAuth applications disabled": "1", "credentials revoked": "2"} {
		if report[what] != want {
			t.Errorf("the script reports %q %q, want %s: %v", what, report[what], want, report)
		}
	}
	// F-1: the destination whose secret the lost key sealed is disabled, its cursor and configuration
	// kept, its previous secret dropped; the other destination is untouched.
	if got := destState(dLost); got.enabled || got.cursor != 7 || got.previous || got.previousExpiry {
		t.Errorf("the destination sealed under the lost version after the script: %+v, want disabled, cursor 7 kept and no previous secret", got)
	}
	if got := destState(dKept); got != keptBefore {
		t.Errorf("the destination of the other version was touched: %+v then %+v", keptBefore, got)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.event_destination WHERE id = $1::uuid`, dLost); n != 1 {
		t.Error("the destination was deleted: its URL, types and cursor are configuration the owner keeps")
	}
	// The webhook sealed under the organization key that the lost version wrapped is disabled with its previous
	// secret dropped and its row kept; the other one is untouched.
	if enabled, previous := webhookState(orgLost.String()); enabled || previous {
		t.Errorf("the webhook of the organization whose key was lost: enabled %v, previous secret %v, want disabled and none", enabled, previous)
	}
	if enabled, previous := webhookState(orgKept.String()); !enabled || !previous {
		t.Errorf("the webhook of the organization whose key is kept: enabled %v, previous secret %v, want it untouched", enabled, previous)
	}
	// The sign-in provider whose client secret is sealed under the organization key that the lost version wrapped is
	// disabled and its row kept (the issuer, the client and the rules are configuration); the other one is untouched.
	if providerEnabled(orgLost.String()) {
		t.Error("the sign-in provider of the organization whose key was lost is still enabled: its client secret cannot be opened")
	}
	if !providerEnabled(orgKept.String()) {
		t.Error("the sign-in provider of the organization whose key is kept was disabled")
	}
	// The script run twice changes nothing more.
	afterOnce := destState(dLost)
	again, err := recoverVersion(src, lostVersion)
	if err != nil {
		t.Fatalf("the second run of the script failed: %v", err)
	}
	for what, n := range again {
		if n != "0" {
			t.Errorf("a second run of the script reports %s %s, want 0", n, what)
		}
	}
	if destState(dLost) != afterOnce || destState(dKept) != keptBefore {
		t.Error("a second run of the script changed a destination")
	}

	type credRow struct {
		state, by, reason string
		secretNull        bool
	}
	read := func(id string) credRow {
		var r credRow
		if err := w.d.Super(t).QueryRow(ctx(t), `SELECT state, state_changed_by, state_reason, secret IS NULL FROM pandokos.provider_credential WHERE id = $1::uuid`, id).
			Scan(&r.state, &r.by, &r.reason, &r.secretNull); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for name, id := range map[string]string{"an active credential": cLost1, "a disabled credential": cLost2} {
		r := read(id)
		if r.state != "revoked" || r.by != "platform" || r.reason == "" || !r.secretNull {
			t.Errorf("%s sealed under the lost version: %+v, want revoked by the platform with a reason and no secret", name, r)
		}
	}
	if r := read(cKept); r.state != "active" || r.secretNull {
		t.Errorf("the credential of the other version was touched: %+v", r)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE kek_version = $1`, lostVersion); n != 0 {
		t.Errorf("%d data keys of the lost version remain", n)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.kek_version WHERE id = $1`, lostVersion); n != 0 {
		t.Error("the lost version is still registered")
	}
	// The organization key the lost version wrapped is retired with its key destroyed; the other one is untouched.
	if n := count(t, w, `SELECT count(*) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'retired'
		AND wrapped_key IS NULL AND kek_version IS NULL`, orgLost.String()); n != 1 {
		t.Errorf("%d retired organization keys after the recovery, want 1", n)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'active' AND kek_version = $2`,
		orgKept.String(), keptVersion); n != 1 {
		t.Error("the organization key of the kept version was touched")
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tOrgLost.String()); n != 0 {
		t.Errorf("%d data keys remain under the organization key that the lost version wrapped", n)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid AND kek_version = $2`, tOrgMoved.String(), keptVersion); n != 1 {
		t.Error("a data key whose organization key was wrapped again was removed or kept its old label")
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE kek_version = $1`, keptVersion); n != 2 {
		t.Errorf("%d data keys of the kept version, want 2", n)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.kek_version WHERE id = $1`, keptVersion); n != 1 {
		t.Error("the kept version is not registered")
	}

	// The tenants of the other version still open their credentials.
	logs := &testutil.LogBuffer{}
	opener := w.opener(t, logs, kept, 30*time.Second, 5*time.Minute, nil)
	got, err := open(t, opener, principalFor(ok1, ""), "openai")
	if err != nil || got.Secret.Reveal() != "synthetic-secret-kept-1" || got.ID != cKept {
		t.Errorf("the tenant of the other version: %+v, %v", got, err)
	}
	// An affected tenant cannot open the revoked one, and can register a credential again: the
	// revoked row is deleted, the new key-encryption key wraps a new data key.
	if _, err := open(t, opener, principalFor(lost1, ""), "openai"); err == nil {
		t.Error("a revoked credential opened")
	} else {
		var nu *credentials.NotUsableError
		if !errors.As(err, &nu) || nu.State != "revoked" {
			t.Errorf("the revoked credential: %v, want NotUsableError{revoked}", err)
		}
	}
	err = w.admin.WithTenant(ctx(t), lost1, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).DeleteCredential(c, cLost1)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	cNew := w.createCredential(t, keptSealer, lost1, "openai", "main", "synthetic-secret-new-1")
	opener.Flush()
	got, err = open(t, opener, principalFor(lost1, ""), "openai")
	if err != nil || got.Secret.Reveal() != "synthetic-secret-new-1" || got.ID != cNew {
		t.Errorf("the affected tenant after registering again: %+v, %v", got, err)
	}
	if n := count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid AND kek_version = $2`, lost1.String(), keptVersion); n != 1 {
		t.Errorf("the affected tenant has %d data keys under the new version, want 1", n)
	}
	// A start-up check now passes for the key that is left.
	if v, err := vault.Check(ctx(t), w.admin, kept); err != nil || v != keptVersion {
		t.Errorf("Check after the recovery: %q, %v", v, err)
	}

	// When the lost version was the active one, the script leaves no version active, and the next
	// activation of the new key makes it the active one (the header of the script says so).
	w2 := newVWorld(t)
	only := activeVersion(t, w2.prov)
	tid2 := w2.d.SeedTenant(t, "lost-active")
	w2.createCredential(t, w2.sealer, tid2, "openai", "main", "synthetic-secret-lost-3")
	if _, err := w2.d.Super(t).Exec(ctx(t), strings.ReplaceAll(src, ":'kek_version'", "'"+only+"'")); err != nil {
		t.Fatalf("the script failed on the active version: %v", err)
	}
	if n := count(t, w2, `SELECT count(*) FROM pandokos.kek_version WHERE state = 'active'`); n != 0 {
		t.Errorf("%d versions are active after the recovery of the active version, want none", n)
	}
	if got := w2.d.ActivateKEK(t, keptVersion); got != "activated" {
		t.Errorf("the activation of the new key after the recovery answered %q, want activated", got)
	}
}
