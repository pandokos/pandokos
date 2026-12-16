package vault_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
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
