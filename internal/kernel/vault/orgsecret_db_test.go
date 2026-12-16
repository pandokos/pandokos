package vault_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
)

func randomSecret(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "whsec_" + base64.StdEncoding.EncodeToString(b)
}

// TestOrganizationSecret seals a secret under the key of an organization: the sealed form is the documented one and holds
// no plaintext, it opens only for its organization, purpose and version, another organization's session finds no key, and
// EnsureOrganizationKey makes the first key once.
func TestOrganizationSecret(t *testing.T) {
	k := newKWorld(t)
	org := dbtest.NewOrganization(t, k.d)
	other := dbtest.NewOrganization(t, k.d)
	canary := randomSecret(t)

	if err := k.kr.EnsureOrganizationKey(ctx(t), org); err != nil {
		t.Fatal(err)
	}
	if err := k.kr.EnsureOrganizationKey(ctx(t), org); err != nil {
		t.Fatalf("a second call: %v", err)
	}
	if err := k.kr.EnsureOrganizationKey(ctx(t), other); err != nil {
		t.Fatal(err)
	}

	var sealed []byte
	var version int32
	err := k.admin.WithOrganization(ctx(t), org, func(c context.Context, tx store.Tx) error {
		var err error
		sealed, version, err = k.kr.SealOrganizationSecret(c, tx, org, "event-webhook", secret.New(canary))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if version != 1 || len(sealed) < 30 || sealed[0] != 0x04 || sealed[4] != byte(version) || bytes.Contains(sealed, []byte(canary)) {
		t.Fatalf("the sealed form: version %d, % x", version, sealed[:5])
	}

	open := func(o organization.ID, purpose string, v int32, b []byte) (secret.Secret, error) {
		var s secret.Secret
		err := k.admin.WithOrganization(ctx(t), o, func(c context.Context, tx store.Tx) error {
			var err error
			s, err = k.kr.OpenOrganizationSecret(c, tx, o, purpose, v, b)
			return err
		})
		return s, err
	}
	got, err := open(org, "event-webhook", version, sealed)
	if err != nil || !got.Equal(canary) {
		t.Fatalf("open: %v", err)
	}
	if _, err := open(org, "other-purpose", version, sealed); !errors.Is(err, vault.ErrUnwrap) {
		t.Errorf("another purpose: %v", err)
	}
	if _, err := open(other, "event-webhook", version, sealed); err == nil {
		t.Error("another organization opened the secret")
	}
	if _, err := open(org, "event-webhook", version+1, sealed); err == nil {
		t.Error("another version opened the secret")
	}
	flipped := bytes.Clone(sealed)
	flipped[len(flipped)-1] ^= 1
	if _, err := open(org, "event-webhook", version, flipped); err == nil {
		t.Error("a changed secret opened")
	}

	bare := dbtest.NewOrganization(t, k.d)
	err = k.admin.WithOrganization(ctx(t), bare, func(c context.Context, tx store.Tx) error {
		_, _, err := k.kr.SealOrganizationSecret(c, tx, bare, "event-webhook", secret.New(canary))
		return err
	})
	if !errors.Is(err, vault.ErrKeyVersionUnknown) || bytes.Contains([]byte(err.Error()), []byte(canary)) {
		t.Errorf("an organization without a key: %v", err)
	}
}

// A webhook secret that cannot be sealed again is reported, and the data keys of the organization's tenants still move
// under the active version; the old version is not retired while a secret is sealed under it.
func TestRewrapMovesTenantsWhenTheWebhookCannotBeResealed(t *testing.T) {
	k := newKWorld(t)
	k.d.CompleteUpgrade(t)
	org, tid := k.newOrgTenant(t, "reseal-fail")
	id := k.credential(t, tid, "synthetic-reseal-value")
	saved := k.dataKey(t, tid)
	if _, err := k.d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version) VALUES ($1::uuid, 'https://events.example.test/in', decode(repeat('ab', 40), 'hex'), 1)`, org.String()); err != nil {
		t.Fatal(err)
	}
	k.rotateOrganization(t, org, 1)
	rw := k.rewrapper()
	if err := rw.Pass(ctx(t)); err == nil && rw.Stats().Failed == 0 {
		t.Error("a webhook secret that cannot be resealed is not reported")
	}
	if bytes.Equal(k.dataKey(t, tid), saved) {
		t.Error("the data key of the tenant did not move: the failed reseal stopped the organization")
	}
	if err := k.opens(t, k.kr, tid, id, "synthetic-reseal-value"); err != nil {
		t.Errorf("after the pass: %v", err)
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1 AND state = 'retiring'`, org.String()); n != 1 {
		t.Errorf("the version that seals the secret is not still retiring")
	}
}

// Workers that find an organization without a key at the same time end with one active version and no error.
func TestEnsureOrganizationKeyRace(t *testing.T) {
	k := newKWorld(t)
	org := dbtest.NewOrganization(t, k.d)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- k.kr.EnsureOrganizationKey(ctx(t), org)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("EnsureOrganizationKey: %v", err)
		}
	}
	if n := k.d.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'active'`, org.String()); n != 1 {
		t.Errorf("%d active versions, want 1", n)
	}
}
