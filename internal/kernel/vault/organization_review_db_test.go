// The tests of the review of the organization keyring and of the re-wrap: an erased organization gets no key,
// a data key is created during the rotation window, a concurrent rotation is retried.
package vault_test

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

func (k *kworld) form(t *testing.T, tid tenant.ID) int {
	t.Helper()
	var f int
	k.d.SuperQueryRow(t, `SELECT get_byte(wrapped_key, 0) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, &f, tid.String())
	return f
}

// An organization that is erased between the listing and the visit of the pass gets no key; nor does one that
// is being deleted; the database refuses it as well.
func TestNoKeyForAnErasedOrganization(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	erased := k.d.NewOrganization(t)
	k.d.EraseOrganization(t, erased)
	deleting := k.d.NewOrganization(t)
	k.d.RequestOrganizationDeletion(t, deleting)
	for name, org := range map[string]organization.ID{"deleted": erased, "deleting": deleting} {
		r := k.rewrapper()
		if err := r.VisitOrganization(ctx(t), org, k.keys[0].Version, false); err != nil {
			t.Errorf("%s: the visit failed: %v", name, err)
		}
		if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid`, org.String()); n != 0 {
			t.Errorf("%s: %d organization keys were created", name, n)
		}
		err := k.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := k.kr.CreateOrganizationKey(c, tx, org)
			return err
		})
		if err == nil {
			t.Errorf("%s: the keyring created a key", name)
		}
	}
	conn := k.d.Super(t)
	if _, err := conn.Exec(ctx(t), `INSERT INTO pandokos.organization_kek (organization_id, version, kek_version, wrapped_key)
		VALUES ($1::uuid, 1, $2, decode(repeat('ab', 40), 'hex'))`, erased.String(), k.keys[0].Version); err == nil {
		t.Error("the database accepted a key for a deleted organization")
	}
}

// A data key created after the activation of a new installation key and before the pass is written in the
// v0.4 form under the provider; the pass moves it into the organization form.
func TestDataKeyInTheRotationWindow(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	_, tid := k.newOrgTenant(t, "window")
	k.rotateInstallation(t)
	id := k.credential(t, tid, "synthetic-window-value")
	if f := k.form(t, tid); f == 3 {
		t.Fatal("the data key is in the organization form before the pass")
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-window-value"); err != nil {
		t.Fatalf("the credential does not open in the window: %v", err)
	}
	if err := k.rewrapper().Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if f := k.form(t, tid); f != 3 {
		t.Fatalf("the data key is in the form %d after the pass", f)
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-window-value"); err != nil {
		t.Fatalf("the credential does not open after the pass: %v", err)
	}
}

// rotating is a provider that rotates the organization key the first n times it unwraps one, that is, between
// the read of the key row and the insert of the data key.
type rotating struct {
	vault.KeyProvider
	rotate func()
	n      atomic.Int32
}

func (p *rotating) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if p.n.Add(-1) >= 0 {
		p.rotate()
	}
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

// A rotation of the organization key during the write of a data key is retried once with a fresh read; a
// second one ends in a retryable error.
func TestConcurrentOrganizationRotation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rotates int32
		wantErr bool
	}{{"one rotation", 1, false}, {"two rotations", 2, true}} {
		t.Run(tc.name, func(t *testing.T) {
			k := newKWorld(t)
			k.d.CompleteUpgrade(t)
			org, tid := k.newOrgTenant(t, "rotate")
			active := int32(1)
			p := &rotating{KeyProvider: k.prov}
			p.rotate = func() { active = k.rotateOrganization(t, org, active) }
			k.useProvider(t, p)
			p.n.Store(tc.rotates)
			s := k.sealer(t)
			err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
				_, _, err := s.EnsureDataKey(c, tx, tid)
				return err
			})
			if tc.wantErr {
				var se *vault.SealError
				if !errors.As(err, &se) || se.Cause != "kek_unavailable" || !errors.Is(err, vault.ErrUnavailable) {
					t.Fatalf("got %v, want a retryable SealError kek_unavailable", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if f := k.form(t, tid); f != 3 {
				t.Fatalf("the data key is in the form %d", f)
			}
		})
	}
}

// WrapDataKey wraps a key of 32 bytes only.
func TestWrapDataKeyLength(t *testing.T) {
	k := newKWorld(t)
	_, tid := k.newOrgTenant(t, "length")
	err := k.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
		_, _, err := k.kr.WrapDataKey(c, tx, tid, 1, bytes.Repeat([]byte{1}, 31))
		return err
	})
	if err == nil {
		t.Fatal("a data key of 31 bytes was wrapped")
	}
}

// The keyring calls back once, when it first sees the upgrade complete.
func TestUpgradeCompleteCallback(t *testing.T) {
	k := newKWorld(t)
	var n atomic.Int32
	kr, err := vault.NewKeyring(vault.KeyringOptions{DB: k.admin, Provider: k.prov, OnUpgradeComplete: func() { n.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	if done, err := kr.UpgradeComplete(ctx(t)); err != nil || done || n.Load() != 0 {
		t.Fatalf("before the completion: %v %v %d", done, err, n.Load())
	}
	k.d.CompleteUpgrade(t)
	for i := 0; i < 2; i++ {
		if done, err := kr.UpgradeComplete(ctx(t)); err != nil || !done {
			t.Fatalf("after the completion: %v %v", done, err)
		}
	}
	if n.Load() != 1 {
		t.Fatalf("the callback ran %d times", n.Load())
	}
}

// A pass leaves a retiring installation version alone, without visiting a tenant, once the keys and labels of an
// organization are current; the version retires when nothing wraps under it.
func TestStaleLabelsAreFound(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "labels")
	id := k.credential(t, tid, "synthetic-label-value")
	k.rotateInstallation(t)
	// The organization key is wrapped again, and the pass ended before the labels followed.
	err := k.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error { return k.kr.RewrapOrganizationKey(c, tx, org, 1) })
	if err != nil {
		t.Fatal(err)
	}
	if err := k.rewrapper().Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE kek_version = $1`, k.keys[0].Version); n != 0 {
		t.Fatalf("%d data keys keep the old label", n)
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-label-value"); err != nil {
		t.Fatal(err)
	}
}

// misreadProvider answers the second unwrap of an organization key with one byte changed: a provider that wrote
// something else than it was given.
type misreadProvider struct {
	vault.KeyProvider
	reads atomic.Int32
}

func (p *misreadProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	out, err := p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
	if err == nil && bytes.HasPrefix(aad, []byte("pandokos/okek/v1")) && p.reads.Add(1) == 2 {
		out[0] ^= 1
	}
	return out, err
}

// The re-wrap of an organization key reads the new wrap back and compares it before it replaces the old one: a
// wrap that does not give the key back is an error and the row keeps the wrap it had.
func TestRewrapOrganizationKeyComparesTheReadBack(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "compare")
	id := k.credential(t, tid, "synthetic-compare-value")
	k.rotateInstallation(t)
	k.useProvider(t, &misreadProvider{KeyProvider: k.prov})
	err := k.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error { return k.kr.RewrapOrganizationKey(c, tx, org, 1) })
	if !errors.Is(err, vault.ErrUnwrap) {
		t.Fatalf("a wrap that reads back differently: %v, want ErrUnwrap", err)
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND kek_version = $2`, org.String(), k.keys[0].Version); n != 1 {
		t.Errorf("the organization key was replaced: %d rows keep the old wrap", n)
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-compare-value"); err != nil {
		t.Errorf("after the refused re-wrap: %v", err)
	}
}
