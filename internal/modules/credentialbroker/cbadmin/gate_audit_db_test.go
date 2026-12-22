package cbadmin_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/requestid"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// T-1676: createConnection is 409 upgrade_pending and writes nothing until the upgrade to this schema is declared
// complete; after it, and after a later one, it works; the other operations answer 404 meanwhile.
func TestCreationWaitsForTheUpgrade(t *testing.T) {
	t.Parallel()
	w := worldOn(t, newAPI(t))
	before := w.api.SnapshotTenant(t, w.tid)
	refused(t, "before the completion", w.do(t, "POST", w.path(), body("crm")), 409, "upgrade_pending")
	refused(t, "again", w.do(t, "POST", w.path(), body("crm")), 409, "upgrade_pending")
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused creation wrote something")
	}
	for _, op := range operations() {
		if op.name == "createConnection" || op.name == "listConnections" {
			continue
		}
		refused(t, op.name+" before the completion", w.do(t, op.method, op.path(w), op.body), 404, "not_found")
	}
	w.api.DB.CompleteUpgrade(t)
	ok(t, w.do(t, "POST", w.path(), body("crm")), 201)

	later := worldOn(t, newAPI(t))
	if _, err := later.api.Super(t).Exec(context.Background(), `INSERT INTO pandokos.upgrade_completed (schema_version) SELECT max(version) + 1 FROM pandokos.schema_migration`); err != nil {
		t.Fatal(err)
	}
	ok(t, later.do(t, "POST", later.path(), body("crm")), 201)
}

// T-1677: each change writes exactly one audit row with the action and detail of section 5.8, the actor and the
// request; the first sealed value of a tenant also writes data_key.create; reads and refused requests write none.
func TestAudit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serviceAccount(t, "agent")
	value, second := "value-of-the-audited-api-Zz01", "value-of-the-audited-api-Zz02"
	n := 0
	// The provisioning of the tenant made its data key: without it, the first sealed value makes one.
	if _, err := w.api.Super(t).Exec(context.Background(), `DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, w.tid); err != nil {
		t.Fatal(err)
	}
	n = len(w.audit(t))
	step := func(what string, r *apitest.Response, want ...string) []auditRow {
		t.Helper()
		if r.Status >= 300 {
			t.Fatalf("%s: %d %s", what, r.Status, r.Body)
		}
		rows := w.audit(t)[n:]
		n += len(rows)
		got := actions(rows)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%s wrote %v, want %v", what, got, want)
		}
		return rows
	}
	only := func(rows []auditRow, action string) auditRow {
		for _, r := range rows {
			if r.Action == action {
				return r
			}
		}
		return auditRow{}
	}
	check := func(a auditRow, id string, r *apitest.Response, detail ...string) {
		t.Helper()
		if a.ResourceType != "connection" || a.ResourceID != id || a.ActorType == "" || a.Outcome == "" {
			t.Errorf("%s: resource %s %s, actor %q, outcome %q", a.Action, a.ResourceType, a.ResourceID, a.ActorType, a.Outcome)
		}
		if a.RequestID == "" || a.RequestID != r.Header.Get(requestid.Header) {
			t.Errorf("%s: request %q, the answer says %q", a.Action, a.RequestID, r.Header.Get(requestid.Header))
		}
		for _, k := range detail {
			if _, has := a.Detail[k]; !has {
				t.Errorf("%s: the detail has no %s: %v", a.Action, k, a.Detail)
			}
		}
		if text := fmt.Sprint(a.Detail); strings.Contains(text, value) || strings.Contains(text, second) {
			t.Errorf("%s: the detail holds the secret", a.Action)
		}
	}

	r := w.do(t, "POST", w.path(), body("crm"))
	c := ok(t, r, 201)
	row := only(step("create", r, "connection.create"), "connection.create")
	check(row, c.ID, r, "name", "base_url", "private", "enabled", "scheme", "access")

	r = w.do(t, "PATCH", w.path("crm"), obj{"description": "new words", "enabled": false})
	row = only(step("update", r, "connection.update"), "connection.update")
	check(row, c.ID, r, "name", "description", "enabled")
	if want := map[string]any{"from": true, "to": false}; !reflect.DeepEqual(row.Detail["enabled"], want) {
		t.Errorf("enabled: %v, want %v", row.Detail["enabled"], want)
	}
	for _, absent := range []string{"base_url", "scheme", "credential_discarded"} {
		if _, has := row.Detail[absent]; has {
			t.Errorf("the detail of an update holds %s, which did not change: %v", absent, row.Detail)
		}
	}

	r = w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": value})
	written := ok(t, r, 200)
	row = only(step("the first credential", r, "connection_credential.write", "data_key.create"), "connection_credential.write")
	check(row, c.ID, r, "name", "fingerprint", "hint", "key_version", "replaced")
	if row.Detail["replaced"] != false || row.Detail["fingerprint"] != written.Credential.Fingerprint {
		t.Errorf("the write: %v", row.Detail)
	}
	r = w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": second})
	row = only(step("the replacement", r, "connection_credential.write"), "connection_credential.write")
	if row.Detail["replaced"] != true {
		t.Errorf("the replacement: %v", row.Detail)
	}
	replaced := ok(t, r, 200)

	for _, path := range []string{w.path(), w.path("crm")} {
		step("a read", w.do(t, "GET", path, nil))
	}
	w.do(t, "POST", w.path(), body("crm"))
	w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": "a value\nof two lines"})
	w.do(t, "PATCH", w.path("crm"), obj{"base_url": "ftp://x"})
	if rows := w.audit(t)[n:]; len(rows) != 0 {
		t.Errorf("refused requests wrote %v", actions(rows))
	}

	r = w.do(t, "DELETE", w.path("crm", "credential"), nil)
	row = only(step("revoke", r, "connection_credential.revoke"), "connection_credential.revoke")
	check(row, c.ID, r, "name", "fingerprint")
	if row.Detail["fingerprint"] != replaced.Credential.Fingerprint {
		t.Errorf("revoke: %v", row.Detail)
	}
	r = w.do(t, "DELETE", w.path("crm"), nil)
	row = only(step("delete", r, "connection.delete"), "connection.delete")
	check(row, c.ID, r, "name", "base_url")
	if len(row.Detail) < 3 {
		t.Errorf("delete does not say whether a credential was stored: %v", row.Detail)
	}
}

// failingProvider is a key provider that cannot be used while down is set.
type failingProvider struct {
	vault.KeyProvider
	down *atomic.Bool
}

const providerDown = "the test provider is down"

func (p failingProvider) Wrap(ctx context.Context, plaintext, aad []byte) (string, []byte, error) {
	if p.down.Load() {
		return "", nil, fmt.Errorf("%w: %s", vault.ErrProviderUnavailable, providerDown)
	}
	return p.KeyProvider.Wrap(ctx, plaintext, aad)
}

func (p failingProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if p.down.Load() {
		return nil, fmt.Errorf("%w: %s", vault.ErrProviderUnavailable, providerDown)
	}
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

// failingSealer is a sealer of the module's domain over d that has opened no key yet, through a provider that the
// switch takes down.
func failingSealer(t *testing.T, d *dbtest.Database, down *atomic.Bool) *vault.Sealer {
	t.Helper()
	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: failingProvider{vaulttest.ProviderFor(t, d), down}, DB: d.Open(t, store.RoleAdmin)})
	if err != nil {
		t.Fatal(err)
	}
	domain, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := vault.NewSealer(keys, domain)
	if err != nil {
		t.Fatal(err)
	}
	return sealer
}

// failingWorld is a world whose broker seals through a provider that the returned switch takes down.
func failingWorld(t *testing.T, mutate ...func(*admin.Options)) (*world, *atomic.Bool) {
	t.Helper()
	d := dbtest.NewMigrated(t)
	down := &atomic.Bool{}
	api := apitest.NewOn(t, d, append(mutate, apitest.WithBrokerSealer(failingSealer(t, d, down)))...)
	d.CompleteUpgrade(t)
	return worldOn(t, api), down
}

// T-1678: a key-encryption key that cannot be used answers 503 unavailable, stores nothing, and the log says why.
func TestKeyUnavailable(t *testing.T) {
	t.Parallel()
	w, down := failingWorld(t)
	w.create(t, body("crm"))
	down.Store(true)
	before := w.api.SnapshotTenant(t, w.tid)
	r := w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": "value-that-cannot-be-sealed-01"})
	refused(t, "a key that cannot be used", r, 503, "unavailable")
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused write stored something")
	}
	// The log names the class of the failure and no text of the provider, which can carry paths.
	if logs := w.api.Logs.String(); !strings.Contains(logs, "credential cannot be sealed") || !strings.Contains(logs, "kek_provider_unavailable") {
		t.Error("the log does not say why")
	}
	down.Store(false)
	ok(t, w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": "value-that-can-be-sealed-0001"}), 200)
}
