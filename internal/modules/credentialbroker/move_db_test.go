package credentialbroker_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/perm"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

const movedRedirect = "https://broker.example.test/-/oauth/callback"

type orgSecrets struct{ keys *vault.Keyring }

func (s orgSecrets) ClientSecret(ctx context.Context, tx store.Tx, id string) (secret.Secret, error) {
	return s.keys.OpenTenantOrganizationSecret(ctx, tx, application.Purpose, id)
}

// movedCell is a cell of a move: its database and the key provider it is configured with.
type movedCell struct {
	w    *topology.World
	user string
	pw   string
}

func newMovedCell(t *testing.T) *movedCell {
	t.Helper()
	w := topology.New(t)
	c := &movedCell{w: w}
	var file string
	c.user, file = dbtest.TransferUser(t, w.DB)
	c.pw = fixture.ReadTrim(file)
	w.Inst.Canaries.Add(c.pw)
	return c
}

func (c *movedCell) target(name string) move.Target {
	return move.Target{Conn: store.ConnOptions{Host: c.w.DB.Host, Port: c.w.DB.Port, Database: c.w.DB.Name, User: c.user,
		Password: secret.New(c.pw), TLSMode: "disable"}, CellName: name}
}

func (c *movedCell) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(config.Source{File: c.w.ConfigFile(), Environ: c.w.Env(), Purpose: config.PurposeServe})
	if err != nil {
		t.Fatalf("the cell's configuration: %v", err)
	}
	return cfg
}

// keys returns the keyring and the handle of a role of the cell, with the cell's own provider.
func (c *movedCell) keys(t *testing.T, role store.Role) (*store.DB, *vault.Keyring, vault.KeyProvider) {
	t.Helper()
	provider, err := vault.NewLocalProvider(secret.New(fixture.ReadTrim(c.w.DB.KEKFile(t))))
	if err != nil {
		t.Fatal(err)
	}
	db := c.w.DB.Open(t, role)
	keyring, err := vault.NewKeyring(vault.KeyringOptions{DB: db, Provider: provider})
	if err != nil {
		t.Fatal(err)
	}
	return db, keyring, provider
}

func movedParts() (parts []move.Part) {
	for _, m := range composition.Declared() {
		if part := m.Lifecycle().Move; part.Owner != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// tamper changes the last digit of the last sealed value of a table of the tenant in the bundle and makes the
// manifest agree with the file.
func tamper(t *testing.T, dir, tenantID, table string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(tenantID, table)))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\t")
	at := -1
	for i, f := range fields {
		if strings.HasPrefix(f, `\\x`) {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no sealed value in %s", path)
	}
	last := "0"
	if strings.HasSuffix(fields[at], "0") {
		last = "1"
	}
	fields[at] = fields[at][:len(fields[at])-1] + last
	rewriteTable(t, dir, tenantID, table, strings.Join(fields, "\t")+"\n")
}

// digestOf is the digest of the bundle's manifest as it is now: what the command before printed.
func digestOf(t *testing.T, dir string) string {
	t.Helper()
	_, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

// rewriteTable replaces the file of a tenant's table and makes the manifest agree with it: what whoever can write the
// bundle can do.
func rewriteTable(t *testing.T, dir, tenantID, table, changed string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(move.TenantTablePath(tenantID, table)))
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for i := range m.Tenants {
		for j := range m.Tenants[i].Files {
			if m.Tenants[i].TenantID == tenantID && m.Tenants[i].Files[j].Table == table {
				sum := sha256.Sum256([]byte(changed))
				m.Tenants[i].Files[j].SHA256, found = hex.EncodeToString(sum[:]), true
			}
		}
	}
	if !found {
		t.Fatalf("the manifest has no file of %s", table)
	}
	if _, err := move.WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

// T-1843: a cell whose columns of a sealed table are not those the part reads refuses the export and the import.
func TestMoveColumnsOfSealedTables(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	src, dst := newMovedCell(t), newMovedCell(t)
	src.w.DB.CompleteUpgrade(t)
	dst.w.DB.CompleteUpgrade(t)
	admin := src.w.Start("admin")
	tn := src.w.AddTenant("moved-columns")
	src.w.CLI(src.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	src.w.CLI(src.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", tn.Organization)
	src.w.Stop(admin)
	var id string
	src.w.DB.QueryRow(t, `SELECT id::text FROM pandokos.organization WHERE name = $1`, &id, tn.Organization)
	org, err := organization.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	_, keys, _ := src.keys(t, store.RoleAdmin)
	if err := keys.EnsureOrganizationKey(ctx, org); err != nil {
		t.Fatal(err)
	}
	export := func(dir string) error {
		_, err := move.Export(ctx, move.ExportOptions{Parts: movedParts(), Target: src.target("source"), Organization: org, OutDir: dir, Version: "test"})
		return err
	}
	columns := movedParts()
	found := map[string]bool{}
	for _, p := range columns {
		if p.Owner == "credential-broker" {
			for table := range p.Columns {
				found[table] = true
			}
		}
	}
	if !found["connection_credential"] || !found["connection_grant"] {
		t.Fatalf("the part names the columns of %v", found)
	}

	dir := filepath.Join(t.TempDir(), "bundle")
	if err := export(dir); err != nil {
		t.Fatalf("export: %v", err)
	}
	if _, err := move.Rewrap(ctx, move.RewrapOptions{Parts: movedParts(), From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir, ManifestSHA256: digestOf(t, dir)}); err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	// A column that the part reads by position has another name. A column appended after the listed ones is accepted,
	// as the move accepts it of every table.
	for table, column := range map[string]string{"connection_credential": "hint", "connection_grant": "consented_at"} {
		for _, cell := range []*movedCell{src, dst} {
			if _, err := cell.w.DB.Super(t).Exec(ctx, "ALTER TABLE pandokos."+table+" RENAME COLUMN "+column+" TO test_column"); err != nil {
				t.Fatal(err)
			}
		}
		if err := export(filepath.Join(t.TempDir(), "refused")); err == nil || !strings.Contains(err.Error(), table) {
			t.Errorf("the export with another column of %s: %v", table, err)
		}
		if _, err := move.Import(ctx, move.ImportOptions{Parts: movedParts(), Target: dst.target("destination"), BundleDir: dir, ManifestSHA256: digestOf(t, dir), Version: "test"}); err == nil || !strings.Contains(err.Error(), table) {
			t.Errorf("the import with another column of %s: %v", table, err)
		}
		for _, cell := range []*movedCell{src, dst} {
			if _, err := cell.w.DB.Super(t).Exec(ctx, "ALTER TABLE pandokos."+table+" RENAME COLUMN test_column TO "+column); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// signedIn is the refresh token a person's consent gives at the provider.
func signedIn(ctx context.Context, t *testing.T, idp *fakeidp.Server) string {
	t.Helper()
	idp.RegisterRedirectURI(movedRedirect)
	verifier := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(verifier))
	query, _ := idp.Authorize(idp.AuthorizeURL() + "?" + url.Values{"response_type": {"code"}, "client_id": {idp.ClientID()}, "redirect_uri": {movedRedirect},
		"scope": {"read"}, "state": {"s"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}.Encode())
	form := url.Values{"grant_type": {"authorization_code"}, "code": {query.Get("code")}, "redirect_uri": {movedRedirect}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, idp.TokenURL(), strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(idp.ClientID()), url.QueryEscape(idp.ClientSecret()))
	resp, err := (&http.Client{Transport: idp.Transport()}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Refresh string `json:"refresh_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil || out.Refresh == "" {
		t.Fatalf("the provider answered %d: %v", resp.StatusCode, err)
	}
	return out.Refresh
}

// TestMoveOfAConsentedConnection is the rest of T-1817: an organization with an application and a consented
// connection moves to another cell. A damaged client secret is refused by the check of the re-wrap; at the
// destination the secret opens and the connection renews with the grant that travelled; after the release the
// source holds nothing of either.
func TestMoveOfAConsentedConnection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	idp := fakeidp.Start(t, fakeidp.Options{})
	src, dst := newMovedCell(t), newMovedCell(t)

	src.w.DB.CompleteUpgrade(t)
	dst.w.DB.CompleteUpgrade(t)
	admin := src.w.Start("admin")
	tn := src.w.AddTenant("moved-broker")
	src.w.CLI(src.w.Inst.PlatformKey, "tenant", "suspend", "--reason", "move", tn.ID)
	src.w.CLI(src.w.Inst.PlatformKey, "organization", "suspend", "--reason", "move", tn.Organization)
	src.w.Stop(admin)
	var id string
	src.w.DB.QueryRow(t, `SELECT id::text FROM pandokos.organization WHERE name = $1`, &id, tn.Organization)
	org, err := organization.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}

	// The application with its client secret, a connection of it and the grant of a consent, sealed as the
	// product seals them.
	db, keys, _ := src.keys(t, store.RoleAdmin)
	if err := keys.EnsureOrganizationKey(ctx, org); err != nil {
		t.Fatal(err)
	}
	sealer, err := vault.NewSealer(keys, connection.CredentialDomain())
	if err != nil {
		t.Fatal(err)
	}
	var app, conn, record string
	src.w.DB.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &app)
	if err := db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		return keys.PutOrganizationSecret(ctx, tx, org, application.Purpose, app, secret.New(idp.ClientSecret()))
	}); err != nil {
		t.Fatalf("the application's secret: %v", err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := src.w.DB.Super(t).Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	exec(`INSERT INTO pandokos.organization_oauth_application (organization_id, id, name, base_url, authorization_url, token_url, client_id, scopes)
		VALUES ($1::uuid, $2::uuid, 'crm-app', 'https://api.example.test/v1', $3, $4, $5, '{read}')`, org.String(), app, idp.AuthorizeURL(), idp.TokenURL(), idp.ClientID())
	src.w.DB.SuperQueryRow(t, `INSERT INTO pandokos.connection (tenant_id, name, scheme, application_id, use_all)
		VALUES ($1::uuid, 'crm', 'oauth2_authorization_code', $2::uuid, true) RETURNING id::text`, &conn, tn.ID, app)
	src.w.DB.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &record)
	var sealed vault.Sealed
	if err := db.WithTenant(ctx, tn.UUID, func(ctx context.Context, tx store.Tx) (err error) {
		sealed, err = sealer.Seal(ctx, tx, tn.UUID, record, secret.New(signedIn(ctx, t, idp)))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version, refresh_id, refresh_sealed, consented_at)
		SELECT c.tenant_id, c.id, c.settings_version, a.version, $3, $4::uuid, $5, now()
		FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id WHERE c.id = $2::uuid AND c.tenant_id = $1::uuid`,
		tn.ID, conn, sealed.KeyVersion, record, sealed.Secret)

	// A static connection with its sealed value, which the re-wrap opens too.
	var static, staticRecord string
	src.w.DB.SuperQueryRow(t, `INSERT INTO pandokos.connection (tenant_id, name, base_url, scheme, use_all)
		VALUES ($1::uuid, 'billing', 'https://api.example.test', 'bearer', true) RETURNING id::text`, &static, tn.ID)
	src.w.DB.SuperQueryRow(t, `SELECT pandokos.uuid_v7()::text`, &staticRecord)
	var stored vault.Sealed
	if err := db.WithTenant(ctx, tn.UUID, func(ctx context.Context, tx store.Tx) (err error) {
		stored, err = sealer.Seal(ctx, tx, tn.UUID, staticRecord, secret.New(rand.Text()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO pandokos.connection_credential (tenant_id, id, connection_id, key_version, sealed, fingerprint)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)`, tn.ID, staticRecord, static, stored.KeyVersion, stored.Secret, stored.Fingerprint)

	export := func() string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "bundle")
		if _, err := move.Export(ctx, move.ExportOptions{Parts: movedParts(), Target: src.target("source"), Organization: org, OutDir: dir, Version: "test"}); err != nil {
			t.Fatalf("export: %v", err)
		}
		return dir
	}
	rewrap := func(dir string) error {
		_, err := move.Rewrap(ctx, move.RewrapOptions{Parts: movedParts(), From: src.config(t), To: dst.config(t),
			FromCell: "source", ToCell: "destination", BundleDir: dir, ManifestSHA256: digestOf(t, dir)})
		return err
	}

	// A damaged client secret, with a manifest that agrees with the file, is refused by opening it.
	damaged := export()
	path := filepath.Join(damaged, "organization", "tables", "organization_secret.copy")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\t")
	at := -1
	for i, f := range fields {
		if strings.HasPrefix(f, `\\x`) {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("no sealed value in %s", path)
	}
	last := "0"
	if strings.HasSuffix(fields[at], "0") {
		last = "1"
	}
	fields[at] = fields[at][:len(fields[at])-1] + last
	tampered := strings.Join(fields, "\t") + "\n"
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _, err := move.ReadManifest(damaged)
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Organization.Files {
		if m.Organization.Files[i].Table == "organization_secret" {
			sum := sha256.Sum256([]byte(tampered))
			m.Organization.Files[i].SHA256 = hex.EncodeToString(sum[:])
		}
	}
	if _, err := move.WriteManifest(damaged, m); err != nil {
		t.Fatal(err)
	}
	if err := rewrap(damaged); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("the re-wrap of a damaged client secret: %v, want a refusal that names the secret", err)
	} else {
		t.Logf("refused: %v", err)
	}

	// A grant whose sealed token was changed in the bundle is refused by opening it.
	damaged = export()
	tamper(t, damaged, tn.ID, "connection_grant")
	if err := rewrap(damaged); err == nil || !strings.Contains(err.Error(), "a sealed token of a connection") {
		t.Errorf("the re-wrap of a damaged grant: %v", err)
	}

	// An address changed in the bundle, with a manifest that agrees with the file, opens every value and would send the
	// credential elsewhere (F-42): the digest that the export printed is what refuses it.
	damaged = export()
	exported := digestOf(t, damaged)
	raw, err = os.ReadFile(filepath.Join(damaged, filepath.FromSlash(move.TenantTablePath(tn.ID, "connection"))))
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := strings.Replace(string(raw), "https://api.example.test", "https://elsewhere.example.test", 1)
	if elsewhere == string(raw) {
		t.Fatal("the bundle does not hold the address of the connection")
	}
	rewriteTable(t, damaged, tn.ID, "connection", elsewhere)
	var refusal *move.Refusal
	if _, err := move.Rewrap(ctx, move.RewrapOptions{Parts: movedParts(), From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: damaged, ManifestSHA256: exported}); !errors.As(err, &refusal) {
		t.Errorf("the re-wrap of a bundle with another address: %v, want a refusal", err)
	}

	dir := export()
	rep, err := move.Rewrap(ctx, move.RewrapOptions{Parts: movedParts(), From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: dir, ManifestSHA256: digestOf(t, dir)})
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	// The same bundle without the module's check opens the kernel's secrets alone: the module's add the stored
	// value and the renewal token.
	others := movedParts()
	for i := range others {
		if others[i].Owner == "credential-broker" {
			others[i].CheckSecrets = nil
		}
	}
	second := export()
	kernels, err := move.Rewrap(ctx, move.RewrapOptions{Parts: others, From: src.config(t), To: dst.config(t),
		FromCell: "source", ToCell: "destination", BundleDir: second, ManifestSHA256: digestOf(t, second)})
	if err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	if rep.SecretsChecked != kernels.SecretsChecked+2 {
		t.Errorf("the re-wrap opened %d secrets, %d without the module's check: want two more", rep.SecretsChecked, kernels.SecretsChecked)
	}
	imported, err := move.Import(ctx, move.ImportOptions{Parts: movedParts(), Target: dst.target("destination"), BundleDir: dir, ManifestSHA256: digestOf(t, dir), Version: "test"})
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	admin = dst.w.Start("admin")
	dst.w.CLI(dst.w.Inst.PlatformKey, "organization", "reactivate", "--reason", "move", tn.Organization)
	dst.w.CLI(dst.w.Inst.PlatformKey, "tenant", "reactivate", "--reason", "move", tn.ID)
	dst.w.Stop(admin)

	// The connection renews at the destination: the grant that travelled, the client secret that travelled.
	gw, gwKeys, _ := dst.keys(t, store.RoleGateway)
	_, adminKeys, _ := dst.keys(t, store.RoleAdmin)
	dstSealer, err := vault.NewSealer(adminKeys, connection.CredentialDomain())
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	ca, err := os.ReadFile(idp.CAFile())
	if err != nil || !pool.AppendCertsFromPEM(ca) {
		t.Fatalf("the authority of the provider: %v", err)
	}
	proxy, _ := testutil.ConnectProxy(t)
	guard := testutil.TestGuard(t, func(e *egress.Options) { e.RootCAs, e.Proxy = pool, proxy })
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	observe := func(context.Context, string, string, int, time.Duration) oauth.Report { return nil }
	resolver, err := call.NewResolver(call.ResolverOptions{DB: gw, Keyring: gwKeys, Sealer: dstSealer, Applications: orgSecrets{gwKeys},
		OAuth:        oauth.NewClient(guard.Transport(false), guard.Within(loopback), 5*time.Second, observe),
		TokenTimeout: 5 * time.Second, CredentialTTL: time.Second, DataKeyTTL: time.Minute, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolver.Resolve(ctx, authz.Principal{Kind: authz.KindServiceAccount, ID: tn.SA, Name: "caller", KeyID: "moved",
		TenantID: tn.UUID, TenantName: tn.Name, TenantState: "active", Roles: []string{perm.RoleUser}}, strings.Repeat("a", 32), "crm")
	if err != nil || got.Secret.Reveal() == "" {
		t.Fatalf("the connection does not renew at the destination: %v", err)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.connection_grant WHERE connection_id = $1::uuid AND access_id IS NOT NULL AND failed_at IS NULL`, conn); n != 1 {
		t.Errorf("%d grants with an access token at the destination, want 1", n)
	}

	if _, err := move.Release(ctx, move.ReleaseOptions{Parts: movedParts(), Target: src.target("source"), BundleDir: dir,
		ReceiptSHA256: imported.ReceiptSHA256, Confirm: tn.Organization, DiscardPlatformEvents: true}); err != nil {
		t.Fatalf("release: %v", err)
	}
	for _, table := range []string{"organization_oauth_application", "organization_secret"} {
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE organization_id = $1::uuid`, org.String()); n != 0 {
			t.Errorf("the source still holds %d rows of %s", n, table)
		}
	}
	for _, table := range []string{"connection", "connection_grant", "connection_consent", "connection_revocation"} {
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
			t.Errorf("the source still holds %d rows of %s", n, table)
		}
	}
}
