package credentialbroker_test

// The deletion and the move of a tenant's connections (sprint 15.1, section 5.10): T-1684 and T-1685.

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/lifecycle"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// seeded is a tenant with two connections, an access list and a credential sealed in the module's domain.
type seeded struct {
	id            tenant.ID
	conn, record  string
	sealed        vault.Sealed
	value         string
	access, token string // the access token of the first connection and its record
}

func seedBroker(t *testing.T, d *dbtest.Database, admin *store.DB, prov vault.KeyProvider, name string) seeded {
	t.Helper()
	s := seeded{id: d.SeedTenant(t, name), value: "value-of-" + name}
	w := &world{d: d, tid: s.id}
	s.conn = w.newConnection(t, s.id, "crm")
	second := w.newConnection(t, s.id, "billing")
	account := d.SeedServiceAccount(t, s.id, "caller")
	w.must(t, admittedSQL, s.id.String(), s.conn, account)
	w.must(t, admittedSQL, s.id.String(), second, account)
	sealer, err := vault.NewSealer(vault.InstallationKeyring(prov), domainOf(t, "credential-broker", "connection-credentials"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Super(t).QueryRow(testCtx(t), `SELECT pandokos.uuid_v7()::text`).Scan(&s.record); err != nil {
		t.Fatal(err)
	}
	if err := admin.WithTenant(testCtx(t), s.id, func(c context.Context, tx store.Tx) error {
		var err error
		s.sealed, err = sealer.Seal(c, tx, s.id, s.record, secret.New(s.value))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.must(t, `INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)`, s.id.String(), s.record, s.conn, s.sealed.KeyVersion, s.sealed.Secret, s.sealed.Fingerprint)
	// What the broker obtained for the first connection, sealed in the tenant's domain under its own record.
	s.token = "token-of-" + name
	if err := d.Super(t).QueryRow(testCtx(t), `SELECT pandokos.uuid_v7()::text`).Scan(&s.access); err != nil {
		t.Fatal(err)
	}
	var sealedToken vault.Sealed
	if err := admin.WithTenant(testCtx(t), s.id, func(c context.Context, tx store.Tx) (err error) {
		sealedToken, err = sealer.Seal(c, tx, s.id, s.access, secret.New(s.token))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.must(t, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at)
		VALUES ($1::uuid, $2::uuid, 1, $3, $4::uuid, $5, now())`, s.id.String(), s.conn, sealedToken.KeyVersion, s.access, sealedToken.Secret)
	seedCalls(t, d, s.id, 3)
	return s
}

func brokerRows(t *testing.T, d *dbtest.Database, id tenant.ID) (out []int) {
	t.Helper()
	for _, tbl := range carriedTables {
		out = append(out, d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE tenant_id = $1::uuid`, id.String()))
	}
	return out
}

// seedCalls writes n records of calls of the tenant.
func seedCalls(t *testing.T, d *dbtest.Database, id tenant.ID, n int) {
	t.Helper()
	(&world{d: d, tid: id}).must(t, `INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
		SELECT $1::uuid, md5(random()::text), pandokos.uuid_v7(), 'crm', 'account', 'caller', 'key', 'GET' FROM generate_series(1, $2::int)`, id.String(), n)
}

// T-1736: the eraser removes the records of a tenant's calls in batches and reports what is left; the records of
// another tenant stay.
func TestEraserBatches(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	gone, kept := d.SeedTenant(t, "batch-gone"), d.SeedTenant(t, "batch-kept")
	seedCalls(t, d, gone, 5)
	seedCalls(t, d, kept, 3)
	calls := func(id tenant.ID) int {
		return d.Count(t, `SELECT count(*)::int FROM pandokos.connection_call WHERE tenant_id = $1::uuid`, id.String())
	}
	erase := broker(t).Lifecycle().Erase
	for step, want := range []int{3, 1, 0} {
		var left int64
		if err := worker.WithTenant(testCtx(t), gone, func(ctx context.Context, tx store.Tx) (err error) {
			left, err = erase(ctx, tx, 2)
			return err
		}); err != nil {
			t.Fatalf("step %d: %v", step+1, err)
		}
		if got := calls(gone); got != want {
			t.Fatalf("step %d: %d records left, want %d", step+1, got, want)
		}
		if (left > 0) != (want > 0) {
			t.Errorf("step %d: the eraser reports %d left with %d records", step+1, left, want)
		}
	}
	if got := calls(kept); got != 3 {
		t.Errorf("%d records of the other tenant, want 3", got)
	}
}

// T-1684 and T-1808: a tenant with connections, credentials and access lists is deleted by the deleter with the binary's
// erasers; the five tables hold nothing of it after the first step past the grace period, another tenant's rows
// stay, and nothing is erased while the deletion is only scheduled.
func TestDeletionErasesConnections(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	prov := vaulttest.ProviderFor(t, d)
	admin, worker := d.Open(t, store.RoleAdmin), d.Open(t, store.RoleWorker)
	gone, kept, later := seedBroker(t, d, admin, prov, "gone"), seedBroker(t, d, admin, prov, "kept"), seedBroker(t, d, admin, prov, "later")
	full := []int{2, 3, 1, 1, 2}

	var erasers []lifecycle.Eraser
	for _, m := range slices.Backward(composition.Declared()) {
		if erase := m.Lifecycle().Erase; erase != nil {
			erasers = append(erasers, lifecycle.Eraser{Owner: m.Name(), Erase: erase})
		}
	}
	if !slices.ContainsFunc(erasers, func(e lifecycle.Eraser) bool { return e.Owner == "credential-broker" }) {
		t.Fatal("the credential broker has no eraser")
	}
	job := &lifecycle.Deleter{DB: worker, Interval: time.Minute, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Erasers: erasers}

	d.RequestDeletion(t, gone.id, time.Now().Add(-time.Minute))
	d.RequestDeletion(t, later.id, time.Now().Add(24*time.Hour))
	if err := job.Pass(testCtx(t)); err != nil {
		t.Fatalf("the first pass: %v", err)
	}
	if got := brokerRows(t, d, gone.id); !slices.Equal(got, []int{0, 0, 0, 0, 0}) {
		t.Errorf("rows of the deleted tenant after the first step: %v, want none", got)
	}
	for name, s := range map[string]seeded{"the other tenant": kept, "the tenant whose deletion is scheduled": later} {
		if got := brokerRows(t, d, s.id); !slices.Equal(got, full) {
			t.Errorf("rows of %s: %v, want %v", name, got, full)
		}
	}
	d.CompleteDeletion(t, gone.id)
}

// A tenant with far more records of calls than the steps of its deletion remove, one batch each, is deleted all the
// same: at the end the deleter erases what is left, batch by batch.
func TestDeletionErasesManyRecords(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	id := d.SeedTenant(t, "many-records")
	seedCalls(t, d, id, 12*lifecycle.Batch)

	var erasers []lifecycle.Eraser
	for _, m := range slices.Backward(composition.Declared()) {
		if erase := m.Lifecycle().Erase; erase != nil {
			erasers = append(erasers, lifecycle.Eraser{Owner: m.Name(), Erase: erase})
		}
	}
	job := &lifecycle.Deleter{DB: worker, Interval: time.Minute, Logger: slog.New(slog.DiscardHandler), Erasers: erasers}
	d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
	if err := job.Pass(testCtx(t)); err != nil {
		t.Fatalf("the first pass: %v", err)
	}
	d.AgeDeletion(t, id)
	if err := job.Pass(testCtx(t)); err != nil {
		t.Fatalf("the last pass: %v", err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid AND state = 'completed'`, id.String()); n != 1 {
		t.Error("the deletion is not completed")
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.connection_call WHERE tenant_id = $1::uuid`, id.String()); n != 0 {
		t.Errorf("%d records are left", n)
	}
}

// T-1685 and T-1808: the module's part of the move has the five tables as records with orders 62, 64, 66, 67 and 68 and constant
// statements; its export and import statements carry the rows of one tenant between two databases unchanged, and
// the carried credential opens.
func TestMoveCarriesConnections(t *testing.T) {
	t.Parallel()
	var parts []move.Part
	for _, m := range composition.Declared() {
		if p := m.Lifecycle().Move; p.Owner != "" {
			parts = append(parts, p)
		}
	}
	var tables []move.Table
	for _, tb := range move.Inventory(parts) {
		if slices.Contains(carriedTables, tb.Name) {
			tables = append(tables, tb)
		}
	}
	if len(tables) != 5 {
		t.Fatalf("the inventory holds %d of the five tables", len(tables))
	}
	moveOrder := []string{"connection", "connection_credential", "connection_service_account", "connection_grant", "connection_call"}
	for i, want := range []int{62, 64, 66, 67, 68} {
		tb := tables[i]
		if tb.Name != moveOrder[i] || tb.Order != want || tb.Class != move.ClassRecord {
			t.Errorf("table %d is %s with order %d and class %q, want %s, %d, record", i, tb.Name, tb.Order, tb.Class, moveOrder[i], want)
		}
		for what, sql := range map[string]string{"export": tb.Export, "delete": tb.Delete, "count": tb.Count} {
			if !strings.Contains(sql, "pandokos."+tb.Name) || !strings.Contains(sql, move.ByTenant) {
				t.Errorf("%s of %s is %q: it names another table or filters no tenant", what, tb.Name, sql)
			}
		}
		if !strings.HasPrefix(tb.Export, "COPY (SELECT") || !strings.HasSuffix(tb.Export, "TO STDOUT") || !strings.HasPrefix(tb.Import, "COPY pandokos."+tb.Name+" ") {
			t.Errorf("%s: export %q, import %q", tb.Name, tb.Export, tb.Import)
		}
	}

	d := dbtest.NewMigrated(t)
	prov := vaulttest.ProviderFor(t, d)
	admin := d.Open(t, store.RoleAdmin)
	moved, stays := seedBroker(t, d, admin, prov, "moved"), seedBroker(t, d, admin, prov, "stays")
	dst := d.Copy(t)
	(&world{d: dst}).must(t, `DELETE FROM pandokos.connection`)
	// The records of calls outlive their connection, so they are emptied on their own.
	(&world{d: dst}).must(t, `DELETE FROM pandokos.connection_call`)

	ctx := testCtx(t)
	// Each statement runs in a transaction in the tenant's context: the export on the source, the import on the copy.
	for _, tb := range tables {
		var buf bytes.Buffer
		for i, db := range []*dbtest.Database{d, dst} {
			tx, err := db.Super(t).Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, moved.id.String()); err != nil {
				t.Fatal(err)
			}
			// The move imports with the triggers off, so that a row keeps its timestamps.
			if i == 1 {
				if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
					t.Fatal(err)
				}
			}
			if i == 0 {
				_, err = tx.Conn().PgConn().CopyTo(ctx, &buf, tb.Export)
			} else {
				_, err = tx.Conn().PgConn().CopyFrom(ctx, &buf, tb.Import)
			}
			if err != nil {
				t.Fatalf("copy %s: %v", tb.Name, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := brokerRows(t, dst, stays.id); !slices.Equal(got, []int{0, 0, 0, 0, 0}) {
		t.Errorf("the other tenant's rows were carried: %v", got)
	}
	src, got := d.TableDigests(t, moved.id), dst.TableDigests(t, moved.id)
	for _, tbl := range carriedTables {
		if src[tbl] == "" || src[tbl] != got[tbl] {
			t.Errorf("the rows of %s differ after the move", tbl)
		}
	}
	u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: dst.Open(t, store.RoleGateway), Keyring: vault.InstallationKeyring(prov),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DataKeyTTL: time.Minute, Domain: domainOf(t, "credential-broker", "connection-credentials")})
	if err != nil {
		t.Fatal(err)
	}
	var sealed []byte
	var version int32
	if err := dst.Super(t).QueryRow(ctx, `SELECT sealed, key_version FROM pandokos.connection_credential WHERE id = $1::uuid`, moved.record).Scan(&sealed, &version); err != nil {
		t.Fatalf("the carried credential: %v", err)
	}
	if v, err := u.Unseal(ctx, moved.id, moved.record, version, sealed); err != nil || v.Reveal() != moved.value {
		t.Errorf("the carried credential does not open: %v", err)
	}
	if err := dst.Super(t).QueryRow(ctx, `SELECT access_sealed, key_version FROM pandokos.connection_grant WHERE access_id = $1::uuid`, moved.access).Scan(&sealed, &version); err != nil {
		t.Fatalf("the carried grant: %v", err)
	}
	if v, err := u.Unseal(ctx, moved.id, moved.access, version, sealed); err != nil || v.Reveal() != moved.token {
		t.Errorf("the carried token does not open: %v", err)
	}
}

// T-1808, second half: the deleter of a tenant removes its started consents and queued revocations, sending
// nothing, and changes no application of its organization.
func TestDeletionErasesConsents(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	worker := d.Open(t, store.RoleWorker)
	org := dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	id := d.SeedOrganizationTenant(t, org, "with-consents")
	w := &world{d: d, tid: id}
	var app, conn string
	d.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &app)
	w.must(t, `INSERT INTO pandokos.organization_secret (organization_id, id, purpose, sealed, key_version)
		VALUES ($1::uuid, $2::uuid, 'credential-broker/oauth-application', decode(repeat('00', 40), 'hex'), 1)`, org.String(), app)
	w.must(t, `INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id)
		VALUES ($1::uuid, $2::uuid, 'crm-app', 'https://api.example.test', 'https://auth.example.test/authorize', 'https://auth.example.test/token', 'c')`, org.String(), app)
	d.SuperQueryRow(t, `INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id) VALUES ($1::uuid, 'crm', 'oauth2_authorization_code', $2::uuid) RETURNING id::text`, &conn, id.String(), app)
	w.must(t, `INSERT INTO pandokos.connection_consent (tenant_id, connection_id, id, settings_version, application_version, state_hash, key_version,
		verifier_sealed, redirect_uri, return_url, expires_at) VALUES ($1::uuid, $2::uuid, pandokos.uuid_v7(), 1, 1, sha256('s'), 1, '\x01',
		'https://broker.example.test/-/oauth/callback', 'https://app.example.test/back', now() + interval '10 minutes')`, id.String(), conn)
	w.must(t, `INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version,
		key_version, token_id, token_sealed, refresh) VALUES ($1::uuid, pandokos.uuid_v7(), $2::uuid, 'crm', $3::uuid, 1, 1, pandokos.uuid_v7(), '\x02', true)`, id.String(), conn, app)

	var erasers []lifecycle.Eraser
	for _, m := range slices.Backward(composition.Declared()) {
		if erase := m.Lifecycle().Erase; erase != nil {
			erasers = append(erasers, lifecycle.Eraser{Owner: m.Name(), Erase: erase})
		}
	}
	job := &lifecycle.Deleter{DB: worker, Interval: time.Minute, Logger: slog.New(slog.DiscardHandler), Erasers: erasers}
	d.RequestDeletion(t, id, time.Now().Add(-time.Minute))
	if err := job.Pass(testCtx(t)); err != nil {
		t.Fatalf("the pass: %v", err)
	}
	for _, table := range []string{"connection", "connection_consent", "connection_revocation"} {
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, id.String()); n != 0 {
			t.Errorf("%d rows of %s are left", n, table)
		}
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_oauth_application WHERE id = $1::uuid AND version = 1`, app); n != 1 {
		t.Error("the deletion changed the application")
	}
}

// T-1817, in part: in an organization's move its secrets (order 765) and its applications (840) are records keyed
// by the organization, and their statements carry the rows unchanged; the consents and the revocations of a tenant
// are not carried. That the check opens the secrets, that the destination renews with the grant that travelled and
// that release leaves nothing are TestMoveOfAConsentedConnection.
func TestMoveCarriesApplications(t *testing.T) {
	t.Parallel()
	var parts []move.Part
	for _, m := range composition.Declared() {
		if p := m.Lifecycle().Move; p.Owner != "" {
			parts = append(parts, p)
		}
	}
	want := map[string]int{"organization_secret": 765, "organization_oauth_application": 840}
	var found []move.Table
	for _, tb := range move.OrganizationInventory(parts) {
		if order, ok := want[tb.Name]; ok {
			found = append(found, tb)
			if tb.Order != order || tb.Class != move.ClassRecord || !strings.Contains(tb.Export, move.ByOrganization) ||
				!strings.Contains(tb.Delete, move.ByOrganization) || !strings.Contains(tb.Count, move.ByOrganization) {
				t.Errorf("%s: order %d, class %q, export %q", tb.Name, tb.Order, tb.Class, tb.Export)
			}
		}
	}
	if len(found) != 2 || found[0].Name != "organization_secret" {
		t.Fatalf("the organization's inventory holds %d of the two tables", len(found))
	}
	for _, tb := range move.Inventory(parts) {
		if (tb.Name == "connection_consent" || tb.Name == "connection_revocation") && tb.Class != move.ClassExcluded {
			t.Errorf("%s has the class %q, want excluded", tb.Name, tb.Class)
		}
	}
}
