package vault_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// T-1611 is the form 0x05: 0x05, the version of the transit key as four bytes big endian, the payload; short or
// foreign values are refused; the associated data is the digest of the installation form (ADR 0073 point 2).
func TestOrganizationTransitForm(t *testing.T) {
	s, _, p := newOrgKeyService(t)
	svc := p.OrganizationKeys()
	if svc == nil {
		t.Fatal("no service for the keys of organizations")
	}
	id, err := organization.ParseID("0a000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	name := svc.KeyName(id)
	if name != orgKeyPrefix+"0a000000-0000-4000-8000-000000000001" {
		t.Fatalf("KeyName = %q, want the prefix and the ID", name)
	}
	if created, err := svc.EnsureKey(ctx(t), name); err != nil || !created {
		t.Fatalf("EnsureKey: %v %v", created, err)
	}
	if created, err := svc.EnsureKey(ctx(t), name); err != nil || created {
		t.Fatalf("EnsureKey twice: %v %v, want no second creation", created, err)
	}
	aad, plain := []byte("pandokos/test/aad"), bytes.Repeat([]byte{0x42}, 32)
	wrapped, err := svc.WrapWith(ctx(t), name, plain, aad)
	if err != nil || len(wrapped) <= 5 || wrapped[0] != 0x05 || binary.BigEndian.Uint32(wrapped[1:5]) != 1 {
		t.Fatalf("WrapWith: %x %v, want 0x05, version 1, a payload", wrapped, err)
	}
	var sent string
	for _, r := range s.Requests() {
		if strings.Contains(r.Path, "/encrypt/"+name) {
			var in struct {
				AAD string `json:"associated_data"`
			}
			_ = json.Unmarshal(r.Body, &in)
			sent = in.AAD
		}
	}
	if sent != associatedDigest(aad) {
		t.Errorf("the associated data sent is %q, want the installation form's digest %q", sent, associatedDigest(aad))
	}
	if back, err := svc.UnwrapWith(ctx(t), name, wrapped, aad); err != nil || !bytes.Equal(back, plain) {
		t.Fatalf("UnwrapWith: %v", err)
	}
	for what, bad := range map[string][]byte{
		"empty": nil, "first byte only": {0x05}, "no payload": wrapped[:5],
		"form 0x03": append([]byte{0x03}, wrapped[1:]...), "form 0x02": append([]byte{0x02}, wrapped[1:]...),
		"version 0":                   append([]byte{0x05, 0, 0, 0, 0}, wrapped[5:]...),
		"a version the service lacks": append([]byte{0x05, 0, 0, 0, 9}, wrapped[5:]...),
	} {
		if got, err := svc.UnwrapWith(ctx(t), name, bad, aad); err == nil || got != nil {
			t.Errorf("%s: opened %x %v, want an error", what, got, err)
		}
	}
	if _, err := svc.UnwrapWith(ctx(t), name, wrapped, []byte("other")); !errors.Is(err, vault.ErrUnwrap) {
		t.Errorf("other associated data: %v, want ErrUnwrap", err)
	}
}

// T-1614: with the setting on a new organization key is 0x05 with its organization_transit_key row and audit row,
// data keys open through it, and the gateway's keyring asks the service once per organization.
func TestOrganizationTransitDatabase(t *testing.T) {
	w := newOrgKeyWorld(t)
	org, tid := w.organization(t, "tk-a")
	other, otid := w.organization(t, "tk-b")
	for _, o := range []string{org.String(), other.String()} {
		if got := w.d.Count(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, o); got != 0x05 {
			t.Errorf("the first byte of the key of %s is %#x, want 0x05", o, got)
		}
		if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid AND destroyed_at IS NULL`, o); n != 1 {
			t.Errorf("%d organization_transit_key rows for %s, want 1", n, o)
		}
		if !w.s.Namespace("").HasKey("transit", orgKeyPrefix+o) {
			t.Errorf("no key %s in the service", orgKeyPrefix+o)
		}
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'organization_kek.transit_create'`); n != 2 {
		t.Errorf("%d audit rows organization_kek.transit_create, want 2", n)
	}
	plain := bytes.Repeat([]byte{9}, 32)
	var kek string
	var wrapped []byte
	err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		kek, wrapped, err = w.kr.WrapDataKey(c, tx, tid, 1, plain)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	open := func(kr *vault.Keyring, db *store.DB, id tenant.ID) error {
		return db.WithTenant(ctx(t), id, func(c context.Context, tx store.Tx) error {
			got, err := kr.UnwrapDataKey(c, tx, id, 1, kek, wrapped)
			if err == nil && !bytes.Equal(got, plain) {
				err = errors.New("another value")
			}
			return err
		})
	}
	if err := open(w.kr, w.admin, tid); err != nil {
		t.Errorf("open through the transit key: %v", err)
	}
	if err := open(w.kr, w.admin, otid); err == nil {
		t.Error("a data key opens in another organization's tenant")
	}
	bare, err := vault.NewKeyring(vault.KeyringOptions{DB: w.admin, Provider: w.p})
	if err != nil {
		t.Fatal(err)
	}
	w.kr.Flush()
	if err := open(bare, w.admin, tid); !errors.Is(err, vault.ErrKeyVersionUnknown) {
		t.Errorf("a keyring without the service on a 0x05 row: %v, want ErrKeyVersionUnknown", err)
	}

	gateway := w.d.Open(t, store.RoleGateway)
	gk := w.keyring(t, gateway, w.p)
	w.s.Reset()
	for i := 0; i < 5; i++ {
		if err := open(gk, gateway, tid); err != nil {
			t.Fatalf("the gateway opens: %v", err)
		}
	}
	if n := w.s.Count(transittest.OpUnwrap); n != 1 {
		t.Errorf("%d decrypt requests for five opens of one organization, want 1", n)
	}
	if n := w.s.Count(transittest.OpKeyCreate) + w.s.Count(transittest.OpKeyDelete); n != 0 {
		t.Errorf("the gateway sent %d requests that create or delete a key", n)
	}
}

func pendingNot05(t *testing.T, w *orgKeyWorld) int64 {
	t.Helper()
	var n int64
	err := w.worker.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).CountOrganizationKEKsByForm(c)
		for _, r := range rows {
			if r.Form != 0x05 {
				n += r.Versions
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// T-1615: turning the setting on converts live keys to 0x05, off converts back and destroys nothing; a rotation of
// the installation key relabels 0x05 rows without sending them to the installation key.
func TestOrganizationTransitConversion(t *testing.T) {
	w := newOrgKeyWorld(t)
	off := vaultProviderWithoutOrganizationKeys(t, w)
	offKR := w.keyring(t, w.admin, off)
	orgs := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		org := w.d.NewOrganization(t)
		err := w.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := offKR.CreateOrganizationKey(c, tx, org)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		orgs = append(orgs, org.String())
	}
	if got := pendingNot05(t, w); got < 3 {
		t.Fatalf("%d keys are not 0x05 before the pass, want at least 3", got)
	}
	rw := &vault.Rewrapper{DB: w.worker, Keyring: w.keyring(t, w.worker, w.p)}
	if err := rw.Pass(ctx(t)); err != nil {
		t.Fatalf("the pass: %v", err)
	}
	for _, o := range orgs {
		if got := w.d.Count(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, o); got != 0x05 {
			t.Errorf("after the pass the key of %s starts with %#x, want 0x05", o, got)
		}
		if !w.s.Namespace("").HasKey("transit", orgKeyPrefix+o) {
			t.Errorf("no transit key for %s", o)
		}
	}
	if got := pendingNot05(t, w); got != 0 {
		t.Errorf("%d keys not in the configured form after the pass, want 0 (M83)", got)
	}
	offRW := &vault.Rewrapper{DB: w.worker, Keyring: w.keyring(t, w.worker, off)}
	if err := offRW.Pass(ctx(t)); err != nil {
		t.Fatalf("the pass with the setting off: %v", err)
	}
	for _, o := range orgs {
		if got := w.d.Count(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, o); got == 0x05 {
			t.Errorf("with the setting off the key of %s is still 0x05", o)
		}
		if !w.s.Namespace("").HasKey("transit", orgKeyPrefix+o) {
			t.Errorf("the key of %s was destroyed by the conversion back", o)
		}
	}
	if n := w.s.Count(transittest.OpKeyDelete); n != 0 {
		t.Errorf("%d delete requests", n)
	}
}

func TestOrganizationTransitInstallationRotation(t *testing.T) {
	w := newOrgKeyWorld(t)
	org, _ := w.organization(t, "rot")
	w.s.Namespace("").Rotate("transit", "pandokos")
	next := vaultProviderOn(t, w)
	if next.Info().Version == w.p.Info().Version {
		t.Fatal("the rotation changed no identifier")
	}
	if got := w.d.ActivateKEK(t, next.Info().Version); got != "activated" {
		t.Fatalf("activate: %q", got)
	}
	w.s.Reset()
	rw := &vault.Rewrapper{DB: w.worker, Keyring: w.keyring(t, w.worker, next)}
	if err := rw.Pass(ctx(t)); err != nil {
		t.Fatalf("the pass: %v", err)
	}
	if got := w.d.Count(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, org.String()); got != 0x05 {
		t.Errorf("after the rotation the key starts with %#x, want 0x05", got)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND kek_version = $2`, org.String(), next.Info().Version); n != 1 {
		t.Errorf("%d rows carry the new installation version, want 1", n)
	}
	for _, r := range w.s.Requests() {
		if strings.Contains(r.Path, "/"+"pandokos") && !strings.Contains(r.Path, "/"+orgKeyPrefix) && (strings.Contains(r.Path, "/encrypt/") || strings.Contains(r.Path, "/decrypt/")) {
			t.Errorf("request %s sent an organization key to the installation key", r.Path)
		}
	}
}

// T-1616: after organization_erase the worker destroys the key, records it and audits it; an unavailable service is
// retried; a copy of the database from before the erasure no longer opens the key.
func TestOrganizationTransitErasure(t *testing.T) {
	w := newOrgKeyWorld(t)
	org, erased := w.organization(t, "erase")
	other, _ := w.organization(t, "kept")
	var backup []byte
	if err := w.d.Super(t).QueryRow(ctx(t), `SELECT wrapped_key FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, org.String()).Scan(&backup); err != nil {
		t.Fatal(err)
	}
	name, aad := orgKeyName(org), []byte("pandokos/test/aad")
	wk := w.keyring(t, w.worker, w.p)
	if n, err := wk.DestroyOrganizationTransitKeys(ctx(t), 50); err != nil || n != 0 {
		t.Fatalf("with no organization erased: %d %v, want 0", n, err)
	}
	w.d.CompleteDeletion(t, erased) // the organization is erased once its tenants are gone
	w.d.RequestOrganizationDeletion(t, org)
	w.d.EraseOrganization(t, org)

	w.s.Status(503)
	if n, err := wk.DestroyOrganizationTransitKeys(ctx(t), 50); err == nil || n != 0 {
		t.Errorf("with the service away: %d %v, want an error and nothing destroyed", n, err)
	}
	if !w.s.Namespace("").HasKey("transit", name) {
		t.Error("the key is gone while the service was away")
	}
	w.s.Clear()
	if n, err := wk.DestroyOrganizationTransitKeys(ctx(t), 50); err != nil || n != 1 {
		t.Fatalf("the retry: %d %v, want 1", n, err)
	}
	if w.s.Namespace("").HasKey("transit", name) {
		t.Error("the key is still in the service")
	}
	if !w.s.Namespace("").HasKey("transit", orgKeyName(other)) {
		t.Error("the key of another organization was destroyed")
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_transit_key WHERE organization_id = $1::uuid AND destroyed_at IS NOT NULL`, org.String()); n != 1 {
		t.Errorf("%d rows marked destroyed, want 1", n)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = 'organization_kek.transit_destroy'`); n != 1 {
		t.Errorf("%d audit rows organization_kek.transit_destroy, want 1", n)
	}
	if n, err := wk.DestroyOrganizationTransitKeys(ctx(t), 50); err != nil || n != 0 {
		t.Errorf("a third pass: %d %v, want nothing to do", n, err)
	}
	if _, err := w.svc.UnwrapWith(ctx(t), name, backup, aad); err == nil {
		t.Error("a copy of the database from before the erasure still opens the organization key")
	}
}

// TestOrganizationTransitKeyName: a row of organization_transit_key whose name is not the one the configuration gives
// the organization (the prefix changed after keys existed) is an error with a fixed text, when a version is wrapped and
// when the names are checked, and nothing is wrapped under another name.
func TestOrganizationTransitKeyName(t *testing.T) {
	w := newOrgKeyWorld(t)
	org, _ := w.organization(t, "renamed")
	good, err := w.kr.CheckOrganizationKeyNames(ctx(t))
	if err != nil || good != 0 {
		t.Fatalf("names that agree: %d %v", good, err)
	}
	// The prefix changes after the key exists.
	moved := w.keyring(t, w.admin, vaulttest.TransitProvider(t, w.s, w.f, withOrganizationKeys("pandokos-org-new-")))
	n, err := moved.CheckOrganizationKeyNames(ctx(t))
	if n != 1 || !errors.Is(err, vault.ErrOrganizationKeyName) {
		t.Errorf("a name that differs: %d %v, want 1 and ErrOrganizationKeyName", n, err)
	}
	if err != nil && strings.Contains(err.Error(), org.String()) {
		t.Errorf("the error names the organization: %v", err)
	}
	w.s.Reset()
	err = w.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		_, err := moved.CreateOrganizationKey(c, tx, org)
		return err
	})
	if !errors.Is(err, vault.ErrOrganizationKeyName) {
		t.Errorf("a new version under a prefix that changed: %v, want ErrOrganizationKeyName", err)
	}
	if c := w.s.Count(transittest.OpKeyCreate) + w.s.Count(transittest.OpWrap); c != 0 {
		t.Errorf("%d requests that create a key or wrap before the refusal", c)
	}
}

// TestOrganizationTransitKeyAdoption: a key that the service had before the organization's first wrap here is recorded
// as adopted and said once in the log, without its name; a key made by the wrap is recorded as created.
func TestOrganizationTransitKeyAdoption(t *testing.T) {
	w := newOrgKeyWorld(t)
	var logged bytes.Buffer
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: w.admin, Provider: w.p, OrganizationKeys: w.svc,
		Logger: slog.New(slog.NewJSONHandler(&logged, nil))})
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(org organization.ID) {
		t.Helper()
		if err := w.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := kr.CreateOrganizationKey(c, tx, org)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(org organization.ID, action string) int {
		t.Helper()
		return (w.d.Count(t, `SELECT count(*)::int FROM pandokos.platform_audit_event WHERE action = $1 AND resource_id = $2`, action, org.String()))
	}

	made := w.d.NewOrganization(t)
	wrap(made)
	if rows(made, "organization_kek.transit_create") != 1 || rows(made, "organization_kek.transit_adopt") != 0 {
		t.Error("a key made by the wrap is not recorded as created, and only so")
	}
	if logged.Len() != 0 {
		t.Errorf("a key made by the wrap logs %s", logged.String())
	}

	found := w.d.NewOrganization(t)
	if created, err := w.svc.EnsureKey(ctx(t), orgKeyName(found)); err != nil || !created {
		t.Fatalf("the other installation's key: %v %v", created, err)
	}
	wrap(found)
	if rows(found, "organization_kek.transit_adopt") != 1 || rows(found, "organization_kek.transit_create") != 0 {
		t.Error("a key that existed is not recorded as adopted, and only so")
	}
	line := logged.String()
	if strings.Count(line, "\n") != 1 || !strings.Contains(line, `"level":"WARN"`) || !strings.Contains(line, `"msg":"organization transit key adopted"`) {
		t.Errorf("the log says %q, want one warning", line)
	}
	if strings.Contains(line, found.String()) || strings.Contains(line, orgKeyPrefix) {
		t.Errorf("the warning names the key or the organization: %q", line)
	}

	// The record exists from now on: nothing more is said or logged.
	if err := w.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		return kr.RewrapOrganizationKey(c, tx, found, 1)
	}); err != nil {
		t.Fatal(err)
	}
	if rows(found, "organization_kek.transit_adopt") != 1 || strings.Count(logged.String(), "\n") != 1 {
		t.Error("a later wrap records or logs again")
	}
}
