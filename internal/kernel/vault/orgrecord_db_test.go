package vault_test

// The secrets of an organization that a module owns (sprint 15.3, section 5.3): T-1813, T-1814 and T-1815.

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

const recordPurpose = "credential-broker/oauth-application"

const (
	recordA = "01890000-0000-7000-8000-00000000000a"
	recordB = "01890000-0000-7000-8000-00000000000b"
)

func (k *kworld) putRecord(t *testing.T, org organization.ID, purpose, id, value string) error {
	t.Helper()
	return k.admin.WithOrganization(ctx(t), org, func(c context.Context, tx store.Tx) error {
		return k.kr.PutOrganizationSecret(c, tx, org, purpose, id, secret.New(value))
	})
}

func (k *kworld) openRecord(t *testing.T, tid tenant.ID, purpose, id string) (string, error) {
	t.Helper()
	var out secret.Secret
	err := k.gw.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		var err error
		out, err = k.kr.OpenTenantOrganizationSecret(c, tx, purpose, id)
		return err
	})
	if err != nil {
		return "", err
	}
	return out.Reveal(), nil
}

func (k *kworld) opensRecord(t *testing.T, tid tenant.ID, id, want string) {
	t.Helper()
	if got, err := k.openRecord(t, tid, recordPurpose, id); err != nil || got != want {
		t.Errorf("the record %s: %v (the value matches: %v)", id, err, got == want)
	}
}

// T-1813: a value opens under its organization, purpose and record and no other; replacing moves set_at; without
// an active key nothing is stored.
func TestOrganizationRecord(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "record-a")
	other, otherTid := k.newOrgTenant(t, "record-b")
	if err := k.putRecord(t, org, recordPurpose, recordA, "the-first-value"); err != nil {
		t.Fatalf("put: %v", err)
	}
	k.opensRecord(t, tid, recordA, "the-first-value")
	var first, second string
	k.d.SuperQueryRow(t, `SELECT set_at::text || sealed::text FROM pandokos.organization_secret WHERE id = $1::uuid`, &first, recordA)
	if err := k.putRecord(t, org, recordPurpose, recordA, "the-second-value"); err != nil {
		t.Fatalf("replace: %v", err)
	}
	k.d.SuperQueryRow(t, `SELECT set_at::text || sealed::text FROM pandokos.organization_secret WHERE id = $1::uuid`, &second, recordA)
	if first == second || k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_secret`) != 1 {
		t.Error("replacing did not replace the row")
	}
	k.opensRecord(t, tid, recordA, "the-second-value")

	if err := k.putRecord(t, org, recordPurpose, recordB, "another-record"); err != nil {
		t.Fatal(err)
	}
	// The sealed bytes under another record, purpose or organization do not open.
	k.superExec(t, `UPDATE pandokos.organization_secret SET sealed = (SELECT sealed FROM pandokos.organization_secret WHERE id = $1::uuid) WHERE id = $2::uuid`, recordA, recordB)
	if _, err := k.openRecord(t, tid, recordPurpose, recordB); err == nil {
		t.Error("bytes moved to another record open")
	}
	k.d.SuperExecReplica(t, "another purpose", `UPDATE pandokos.organization_secret SET purpose = 'credential-broker/other' WHERE id = $1::uuid`, recordA)
	if _, err := k.openRecord(t, tid, "credential-broker/other", recordA); err == nil {
		t.Error("bytes open under another purpose")
	}
	k.d.SuperExecReplica(t, "another organization", `UPDATE pandokos.organization_secret SET purpose = $2, organization_id = $3::uuid WHERE id = $1::uuid`, recordA, recordPurpose, other.String())
	if _, err := k.openRecord(t, otherTid, recordPurpose, recordA); err == nil {
		t.Error("bytes open for another organization")
	}

	bare := k.d.NewOrganization(t)
	if err := k.putRecord(t, bare, recordPurpose, "01890000-0000-7000-8000-00000000000c", "v"); err == nil {
		t.Error("a secret was sealed for an organization without an active key")
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_secret WHERE organization_id = $1::uuid`, bare.String()); n != 0 {
		t.Error("a refused put left a row")
	}
}

// T-1814: a record opens in the session of a tenant of its organization, with its purpose, for the gateway role
// only; nothing else gives a value.
func TestOpenTenantOrganizationSecret(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "open-a")
	_, otherTid := k.newOrgTenant(t, "open-b")
	if err := k.putRecord(t, org, recordPurpose, recordA, "the-value"); err != nil {
		t.Fatalf("put: %v", err)
	}
	k.opensRecord(t, tid, recordA, "the-value")
	for what, c := range map[string]struct {
		tid         tenant.ID
		purpose, id string
	}{
		"another organization": {otherTid, recordPurpose, recordA},
		"another purpose":      {tid, "credential-broker/other", recordA},
		"an unknown record":    {tid, recordPurpose, recordB},
	} {
		if got, err := k.openRecord(t, c.tid, c.purpose, c.id); err == nil || got != "" {
			t.Errorf("%s: a value was given", what)
		}
	}
	for what, db := range map[string]*store.DB{"the administration": k.admin, "the worker": k.worker} {
		err := db.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			_, err := k.kr.OpenTenantOrganizationSecret(c, tx, recordPurpose, recordA)
			return err
		})
		if err == nil {
			t.Errorf("%s opened the record", what)
		}
	}
	err := k.gw.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		_, err := k.kr.OpenTenantOrganizationSecret(c, tx, recordPurpose, recordA)
		return err
	})
	if err == nil {
		t.Error("the record opens outside a tenant's session")
	}
}

// T-1815: the worker's pass seals the records again under the active version, with the organization's audit row,
// and retires the old version only when none is left under it.
func TestOrganizationRecordRotation(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "rotation")
	for id, value := range map[string]string{recordA: "value-a", recordB: "value-b"} {
		if err := k.putRecord(t, org, recordPurpose, id, value); err != nil {
			t.Fatalf("put: %v", err)
		}
	}
	old := func() int {
		return k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_secret WHERE organization_id = $1::uuid AND key_version = 1`, org.String())
	}
	retired := func() int {
		return k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'retired'`, org.String())
	}
	audits := func() int {
		return k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid`, org.String())
	}
	k.rotateOrganization(t, org, 1)
	before := audits()
	if err := k.rewrapper().Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if old() != 0 || retired() != 1 {
		t.Errorf("after the pass: %d records under the old version, %d versions retired", old(), retired())
	}
	if audits() <= before {
		t.Error("the pass wrote no audit row of the organization")
	}
	k.opensRecord(t, tid, recordA, "value-a")
	k.opensRecord(t, tid, recordB, "value-b")
}

func (k *kworld) superExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := k.d.Super(t).Exec(ctx(t), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// T-1814, with a key per organization in the key service: a record opens through the organization's transit key,
// in the gateway role, for a tenant of that organization only.
func TestOpenTenantOrganizationSecretTransit(t *testing.T) {
	w := newOrgKeyWorld(t)
	org, tid := w.organization(t, "record-tk-a")
	_, otherTid := w.organization(t, "record-tk-b")
	err := w.admin.WithOrganization(ctx(t), org, func(c context.Context, tx store.Tx) error {
		return w.kr.PutOrganizationSecret(c, tx, org, recordPurpose, recordA, secret.New("the-value"))
	})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	gateway := w.d.Open(t, store.RoleGateway)
	gk := w.keyring(t, gateway, w.p)
	open := func(id tenant.ID) (string, error) {
		var out secret.Secret
		err := gateway.WithTenant(ctx(t), id, func(c context.Context, tx store.Tx) error {
			var err error
			out, err = gk.OpenTenantOrganizationSecret(c, tx, recordPurpose, recordA)
			return err
		})
		if err != nil {
			return "", err
		}
		return out.Reveal(), nil
	}
	if got, err := open(tid); err != nil || got != "the-value" {
		t.Errorf("open through the transit key: %v (the value matches: %v)", err, got == "the-value")
	}
	if got, err := open(otherTid); err == nil || got != "" {
		t.Error("another organization's tenant was given a value")
	}
}
