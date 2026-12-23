package credentialbroker_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

func domainOf(t *testing.T, module, purpose string) vault.Domain {
	t.Helper()
	d, err := vault.NewDomain(module, purpose)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// T-1662 (the labels are held by internal/kernel/vault/broker_domain_test.go): a value sealed in the broker's domain opens in it and not in llm-gateway's domain nor the kernel's webhook
// domain, theirs do not open in it, nor under another tenant, record or key version.
func TestConnectionCredentialDomain(t *testing.T) {
	t.Parallel()
	broker := domainOf(t, "credential-broker", "connection-credentials")
	if broker.String() != "credential-broker/connection-credentials" || broker.Module() != "credential-broker" {
		t.Errorf("the domain is %s", broker)
	}
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 7)
	}
	var tid tenant.ID
	tid[0], tid[6], tid[8] = 1, 0x70, 0x80
	const record, record2 = "0192f0f0-0000-7000-8000-000000000001", "0192f0f0-0000-7000-8000-000000000002"
	plain := []byte("a value of the golden labels")

	t.Run("a value opens in its domain and in no other", func(t *testing.T) {
		others := map[string]vault.Domain{"gateway": domainOf(t, "llm-gateway", "provider-credentials"), "webhook": domainOf(t, "kernel", "webhook-secret")}
		mine, err := vault.NewDataKey(raw, broker, tid, 1)
		if err != nil {
			t.Fatal(err)
		}
		ours, err := mine.Seal(record, plain)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := mine.Open(record, ours); err != nil || string(got) != string(plain) {
			t.Fatalf("a value does not open in its own domain: %v", err)
		}
		for name, dom := range others {
			dk, err := vault.NewDataKey(raw, dom, tid, 1)
			if err != nil {
				t.Fatal(err)
			}
			theirs, err := dk.Seal(record, plain)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := dk.Open(record, ours); err == nil {
				t.Errorf("a value of the broker opens in the domain of %s", name)
			}
			if _, err := mine.Open(record, theirs); err == nil {
				t.Errorf("a value of %s opens in the broker's domain", name)
			}
		}
	})

	d := dbtest.NewMigrated(t)
	prov := vaulttest.ProviderFor(t, d)
	admin, gw := d.Open(t, store.RoleAdmin), d.Open(t, store.RoleGateway)
	a, b := d.SeedTenant(t, "domain-a"), d.SeedTenant(t, "domain-b")
	unsealer := func(dom vault.Domain) *vault.Unsealer {
		t.Helper()
		u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: gw, Keyring: vault.InstallationKeyring(prov), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DataKeyTTL: time.Minute, Domain: dom})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	sealer, err := vault.NewSealer(vault.InstallationKeyring(prov), broker)
	if err != nil {
		t.Fatal(err)
	}
	sealed := map[string]vault.Sealed{}
	for _, id := range []tenant.ID{a, b} {
		if err := admin.WithTenant(testCtx(t), id, func(c context.Context, tx store.Tx) error {
			s, err := sealer.Seal(c, tx, id, record, secret.New("value-of-broker"))
			if id == a {
				sealed["broker"] = s
			}
			return err
		}); err != nil {
			t.Fatalf("seal: %v", err)
		}
	}
	if got, err := unsealer(broker).Unseal(testCtx(t), a, record, sealed["broker"].KeyVersion, sealed["broker"].Secret); err != nil || got.Reveal() != "value-of-broker" {
		t.Fatalf("a sealed value does not open in its domain: %v", err)
	}
	if _, err := unsealer(domainOf(t, "llm-gateway", "provider-credentials")).Unseal(testCtx(t), a, record, sealed["broker"].KeyVersion, sealed["broker"].Secret); err == nil {
		t.Error("the gateway's unsealer opens a value of the broker")
	}
	s := sealed["broker"]
	u := unsealer(broker)
	for what, err := range map[string]error{
		"another tenant":      second(u.Unseal(testCtx(t), b, record, s.KeyVersion, s.Secret)),
		"another record":      second(u.Unseal(testCtx(t), a, record2, s.KeyVersion, s.Secret)),
		"another key version": second(u.Unseal(testCtx(t), a, record, s.KeyVersion+1, s.Secret)),
	} {
		if err == nil {
			t.Errorf("the value opens under %s", what)
		}
	}
}

func second(_ secret.Secret, err error) error { return err }
