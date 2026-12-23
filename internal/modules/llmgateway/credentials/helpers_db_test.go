package credentials_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

func ctx(t testing.TB) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return c
}

// vworld is a migrated database with the admin and gateway pools and a sealer on one local
// provider.
type vworld struct {
	d      *dbtest.Database
	admin  *store.DB
	gw     *store.DB
	prov   vault.KeyProvider
	sealer *vault.Sealer
}

func newVWorld(t *testing.T) *vworld {
	t.Helper()
	return newVWorldOn(t, dbtest.NewMigrated(t))
}

func newVWorldOn(t *testing.T, d *dbtest.Database) *vworld {
	t.Helper()
	w := &vworld{d: d, admin: d.Open(t, store.RoleAdmin), gw: d.Open(t, store.RoleGateway), prov: vaulttest.ProviderFor(t, d)}
	var err error
	if w.sealer, err = vault.NewSealer(vault.InstallationKeyring(w.prov), testDomain(t)); err != nil {
		t.Fatal(err)
	}
	return w
}

// createCredential seals plaintext and inserts the credential as the admin role would, in the
// session of the tenant; the first credential of a provider becomes its default (the statement
// decides). It returns the ID.
func (w *vworld) createCredential(t *testing.T, sealer *vault.Sealer, tid tenant.ID, provider, label, plaintext string) string {
	t.Helper()
	var id string
	err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if id, err = q.NewCredentialID(c); err != nil {
			return err
		}
		sealed, err := sealer.Seal(c, tx, tid, id, secret.New(plaintext))
		if err != nil {
			return err
		}
		_, err = q.CreateCredential(c, queries.CreateCredentialParams{
			TenantID: tid.String(), ID: id, Provider: provider, Label: label, KeyVersion: sealed.KeyVersion,
			Secret: sealed.Secret, Fingerprint: sealed.Fingerprint, Hint: sealed.Hint,
		})
		return err
	})
	if err != nil {
		t.Fatalf("create the credential %s: %v", label, err)
	}
	return id
}

// setState changes the state of a credential as the admin role does.
func (w *vworld) setState(t *testing.T, tid tenant.ID, id, state string) {
	t.Helper()
	err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).SetCredentialState(c, queries.SetCredentialStateParams{State: state, ChangedBy: "tenant", ID: id})
		return err
	})
	if err != nil {
		t.Fatalf("set the state of %s to %s: %v", id, state, err)
	}
}

// opener returns an Opener on the gateway pool with a debug log in logs.
func (w *vworld) opener(t *testing.T, logs *testutil.LogBuffer, prov vault.KeyProvider, credTTL, dekTTL time.Duration, now func() time.Time) *credentials.Opener {
	t.Helper()
	o, err := credentials.NewOpener(credentials.OpenerOptions{
		DB: w.gw, Keyring: vault.InstallationKeyring(prov), Logger: newLogger(logs), Now: now, CredentialTTL: credTTL, DataKeyTTL: dekTTL,
	})
	if err != nil {
		t.Fatalf("NewOpener: %v", err)
	}
	return o
}

func newLogger(logs *testutil.LogBuffer) *slog.Logger { return telemetry.NewLogger(logs, "debug") }

// principalFor is an inference service account of the tenant, with its key pinned to pin when
// that is not empty.
func principalFor(tid tenant.ID, pin string) authz.Principal {
	return authz.Principal{Kind: authz.KindServiceAccount, ID: "0192f0f0-2222-7000-8000-000000000001", Name: "caller", KeyID: "tabcdefghijklmnop",
		TenantID: tid, TenantName: "t", TenantState: tenant.StateActive, Roles: []string{perm.RoleInference}, CredentialID: pin}
}

func open(t *testing.T, o *credentials.Opener, p authz.Principal, provider string) (credentials.Opened, error) {
	t.Helper()
	return o.Open(ctx(t), credentials.Use{Principal: p, RequestID: "req-db-0001", Provider: provider})
}

// byteForms returns what a leak of b would look like in an output: the bytes as they come out of
// a careless fmt verb or encoder.
func byteForms(b []byte) []string {
	return []string{
		string(b),
		hex.EncodeToString(b),
		strings.ToUpper(hex.EncodeToString(b)),
		base64.StdEncoding.EncodeToString(b),
		base64.URLEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b),
		base64.RawURLEncoding.EncodeToString(b),
		decimalList(b),                     // [1 2 3]
		fmt.Sprintf("%x", b),               // hexadecimal
		fmt.Sprintf("%#v", b),              // []byte{0x1, 0x2}
		strings.Trim(decimalList(b), "[]"), // 1 2 3
	}
}

func decimalList(b []byte) string {
	parts := make([]string, len(b))
	for i, c := range b {
		parts[i] = strconv.Itoa(int(c))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// testDomain is the key domain of the sealers these tests build: provider credentials, as in v0.4.
func testDomain(t testing.TB) vault.Domain {
	t.Helper()
	d, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		t.Fatal(err)
	}
	return d
}
