package vault

// Sprint 14.3, part B: the tests of key domains (T-1378, T-1379, T-1382). They fail to build until
// part C2 adds Domain, NewDomain, the domain argument of NewDataKey and NewSealer, UnsealerOptions.Domain
// and Unsealer.Fingerprint, and then fail or pass on what those do. Part C2 removes the build tag.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The labels of the two domains of v0.4, as literals of the test (the table of §5.3 of the design).
const (
	litCredentialEncryption  = "pandokos/vault/v1/credential-encryption"
	litCredentialFingerprint = "pandokos/vault/v1/credential-fingerprint"
	litCredentialAAD         = "pandokos/credential/v1"
	litWebhookAAD            = "pandokos/webhook-secret/v1"
)

func mustDomain(t testing.TB, module, purpose string) Domain {
	t.Helper()
	d, err := NewDomain(module, purpose)
	if err != nil {
		t.Fatalf("NewDomain(%q, %q): %v", module, purpose, err)
	}
	return d
}

// referenceOpen opens a value as a value sealed in a domain must be, written with the standard library only: the
// format byte, a 12-byte nonce, AES-256-GCM under the encryption subkey, and the associated data of the
// design. enc is the whole HKDF info of the encryption subkey, aadLabel the first part of the data.
func referenceOpen(t *testing.T, raw []byte, enc, aadLabel string, id tenant.ID, record string, version int32, sealed []byte) ([]byte, error) {
	t.Helper()
	key, err := hkdf.Key(sha256.New, raw, nil, enc, 32)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := tenant.ParseID(record)
	if err != nil {
		t.Fatal(err)
	}
	aad := append([]byte(aadLabel), 0)
	aad = append(aad, id[:]...)
	aad = append(aad, rid[:]...)
	aad = binary.BigEndian.AppendUint32(aad, uint32(version))
	if len(sealed) < 1+gcm.NonceSize() || sealed[0] != 0x01 {
		t.Fatalf("a sealed value is %d bytes starting with %#x, want 0x01 and a nonce", len(sealed), sealed[:1])
	}
	nonce := sealed[1 : 1+gcm.NonceSize()]
	return gcm.Open(nil, nonce, sealed[1+gcm.NonceSize():], aad)
}

func referenceFingerprint(t *testing.T, raw []byte, info string, plain []byte) string {
	t.Helper()
	key, err := hkdf.Key(sha256.New, raw, nil, info, 32)
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, key)
	m.Write(plain)
	return hex.EncodeToString(m.Sum(nil)[:16])
}

// TestKeyDomains is T-1378: the labels of a domain, the names it refuses, the separation of two domains
// of one tenant, record and key version, and the zero domain.
func TestKeyDomains(t *testing.T) {
	t.Parallel()
	raw := goldenSeq(0x20, 32)
	tid := ukTenant(1)
	record := ukCred(1)
	const version int32 = 3
	plain := []byte("synthetic-domain-canary-0001")

	gateway := mustDomain(t, "llm-gateway", "provider-credentials")
	webhook := mustDomain(t, "kernel", "webhook-secret")
	alpha := mustDomain(t, "orbit", "ledger-notes")
	beta := mustDomain(t, "orbit", "ledger-tags")
	other := mustDomain(t, "harbor", "ledger-notes")

	t.Run("the labels of a new domain", func(t *testing.T) {
		dk, err := NewDataKey(raw, alpha, tid, version)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := dk.Seal(record, plain)
		if err != nil {
			t.Fatal(err)
		}
		got, err := referenceOpen(t, raw, "pandokos/orbit/v1/ledger-notes/encryption", "pandokos/orbit/v1/ledger-notes", tid, record, version, sealed)
		if err != nil || string(got) != string(plain) {
			t.Fatalf("a value sealed in orbit/ledger-notes does not open with the subkey and the label of the design: %v", err)
		}
		fp, err := dk.Fingerprint(plain)
		if err != nil {
			t.Fatal(err)
		}
		if want := referenceFingerprint(t, raw, "pandokos/orbit/v1/ledger-notes/fingerprint", plain); fp != want {
			t.Errorf("fingerprint %s, want %s (HMAC under the subkey of the design)", fp, want)
		}
	})

	t.Run("the labels of the domains of v0.4", func(t *testing.T) {
		dk, err := NewDataKey(raw, gateway, tid, version)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := dk.Seal(record, plain)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := referenceOpen(t, raw, litCredentialEncryption, litCredentialAAD, tid, record, version, sealed); err != nil || string(got) != string(plain) {
			t.Fatalf("a credential does not open with the subkey and the label of v0.4: %v", err)
		}
		fp, err := dk.Fingerprint(plain)
		if err != nil {
			t.Fatal(err)
		}
		if want := referenceFingerprint(t, raw, litCredentialFingerprint, plain); fp != want {
			t.Errorf("fingerprint %s, want %s (the subkey of v0.4)", fp, want)
		}

		wk, err := NewDataKey(raw, webhook, tid, version)
		if err != nil {
			t.Fatal(err)
		}
		// The webhook secret is sealed with the encryption subkey of the credentials and its own label.
		sealed, err = wk.Seal(record, plain)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := referenceOpen(t, raw, litCredentialEncryption, litWebhookAAD, tid, record, version, sealed); err != nil || string(got) != string(plain) {
			t.Fatalf("a value of the kernel's webhook domain does not open with the subkey and the label of v0.4: %v", err)
		}
		if got, err := wk.OpenSecret(KindWebhookSecret, record, sealed); err != nil || string(got) != string(plain) {
			t.Errorf("OpenSecret does not open a value of the webhook domain: %v", err)
		}
		if _, err := wk.Fingerprint(plain); err == nil {
			t.Error("the webhook domain has no fingerprint subkey and Fingerprint answered")
		}
	})

	t.Run("the names", func(t *testing.T) {
		for _, c := range []struct{ module, purpose string }{
			{"", "notes"}, {"orbit", ""}, {"Orbit", "notes"}, {"orbit", "Notes"}, {"or_bit", "notes"}, {"orbit", "no_tes"},
			{"-orbit", "notes"}, {"orbit-", "notes"}, {"or--bit", "notes"}, {"orbit", "notes-"}, {"1orbit", "notes"}, {"orbit", "-notes"},
			{"or bit", "notes"}, {"orbit", "no/tes"}, {"orbit/x", "notes"}, {"orbit", "notes\x00"},
			{"vault", "notes"}, {"credential", "notes"}, {"webhook-secret", "notes"}, {"dek", "notes"},
		} {
			if d, err := NewDomain(c.module, c.purpose); err == nil {
				t.Errorf("NewDomain(%q, %q) = %v, want an error", c.module, c.purpose, d)
			}
		}
		for _, c := range []struct{ module, purpose, want string }{
			{"orbit", "notes", "orbit/notes"}, {"a", "b", "a/b"}, {"llm-gateway", "provider-credentials", "llm-gateway/provider-credentials"},
			{"kernel", "webhook-secret", "kernel/webhook-secret"}, {"a1", "b2-c3", "a1/b2-c3"},
		} {
			d, err := NewDomain(c.module, c.purpose)
			if err != nil {
				t.Errorf("NewDomain(%q, %q): %v", c.module, c.purpose, err)
				continue
			}
			if d.String() != c.want {
				t.Errorf("String() = %q, want %q", d.String(), c.want)
			}
		}
	})

	t.Run("a value opens in its domain and in no other", func(t *testing.T) {
		domains := map[string]Domain{"gateway": gateway, "webhook": webhook, "alpha": alpha, "beta": beta, "other": other}
		w := newUKWorld(t)
		w.deks[tid] = raw
		w.addTenantWithKey(tid, raw)
		for an, a := range domains {
			dk, err := NewDataKey(raw, a, tid, 1)
			if err != nil {
				t.Fatal(err)
			}
			sealed, err := dk.Seal(record, plain)
			if err != nil {
				t.Fatal(err)
			}
			for bn, b := range domains {
				u := newDomainUnsealer(t, w, b)
				got, err := u.Unseal(context.Background(), tid, record, 1, sealed)
				if an == bn {
					if err != nil || got.Reveal() != string(plain) {
						t.Errorf("%s: a value does not open in its own domain: %v", an, err)
					}
					continue
				}
				var ue *UnsealError
				if !errors.Is(err, ErrUndecryptable) || !errors.As(err, &ue) || ue.Cause != "authentication" {
					t.Errorf("sealed in %s, opened in %s: %v, want ErrUndecryptable with cause authentication", an, bn, err)
				}
			}
		}
	})

	t.Run("the fingerprints of one value differ between domains", func(t *testing.T) {
		seen := map[string]string{}
		for name, d := range map[string]Domain{"gateway": gateway, "alpha": alpha, "beta": beta, "other": other} {
			dk, err := NewDataKey(raw, d, tid, version)
			if err != nil {
				t.Fatal(err)
			}
			fp, err := dk.Fingerprint(plain)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if prev, dup := seen[fp]; dup {
				t.Errorf("%s and %s give the same fingerprint of one value", name, prev)
			}
			seen[fp] = name
		}
	})

	t.Run("the unsealer: fingerprint in a domain without one is an error", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenantWithKey(tid, raw)
		if _, err := newDomainUnsealer(t, w, webhook).Fingerprint(context.Background(), tid, 1, secret.New(string(plain))); err == nil {
			t.Error("Fingerprint answered in the webhook domain")
		}
		got, err := newDomainUnsealer(t, w, alpha).Fingerprint(context.Background(), tid, 1, secret.New(string(plain)))
		if err != nil {
			t.Fatal(err)
		}
		dk, err := NewDataKey(raw, alpha, tid, 1)
		if err != nil {
			t.Fatal(err)
		}
		if want, _ := dk.Fingerprint(plain); got != want {
			t.Errorf("the unsealer's fingerprint %s, the data key's %s", got, want)
		}
	})

	t.Run("a zero domain is refused", func(t *testing.T) {
		if _, err := NewDataKey(raw, Domain{}, tid, 1); err == nil {
			t.Error("NewDataKey accepted the zero domain")
		}
		local, err := NewLocalProvider(mustLocalKey(t))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := NewSealer(InstallationKeyring(local), Domain{}); err == nil {
			t.Error("NewSealer accepted the zero domain")
		}
		w := newUKWorld(t)
		if _, err := NewUnsealer(UnsealerOptions{Source: w.src, Keyring: InstallationKeyring(w.prov), Logger: slog.New(slog.DiscardHandler), DataKeyTTL: ukTTL}); err == nil {
			t.Error("NewUnsealer accepted the zero domain")
		}
	})
}

func mustLocalKey(t testing.TB) secret.Secret {
	t.Helper()
	k, err := GenerateLocalKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// newDomainUnsealer is an unsealer of the domain over the source, the provider and the clock of the world.
func newDomainUnsealer(t testing.TB, w *ukWorld, d Domain) *Unsealer {
	t.Helper()
	u, err := NewUnsealer(UnsealerOptions{Source: w.src, Keyring: InstallationKeyring(w.prov), Logger: slog.New(slog.DiscardHandler), Now: w.clk.now, DataKeyTTL: ukTTL, Domain: d})
	if err != nil {
		t.Fatalf("NewUnsealer(%v): %v", d, err)
	}
	return u
}

// addTenantWithKey is addTenant with the data key given: the row is wrapped under the provider of the world.
func (w *ukWorld) addTenantWithKey(tid tenant.ID, raw []byte) {
	w.t.Helper()
	version, wrapped, err := w.prov.Wrap(context.Background(), raw, DataAAD(tid, 1))
	if err != nil {
		w.t.Fatal(err)
	}
	w.deks[tid] = raw
	w.src.rows[tid.String()+"/1"] = DataKeyRow{Version: 1, KEKVersion: version, Wrapped: wrapped}
}

// TestV04LabelsThroughTheDomain is T-1379: the values of v0.4 open through the domains that name their labels,
// and through no other.
func TestV04LabelsThroughTheDomain(t *testing.T) {
	t.Parallel()
	g := readGolden(t, goldenPath(t))
	tid, err := tenant.ParseID(g.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	prov, err := NewLocalProvider(secret.New(g.KEKFile))
	if err != nil {
		t.Fatal(err)
	}
	wrapped := mustGoldenHex(t, "the wrapped data key", g.WrappedDataKey)
	src := goldenSource{row: DataKeyRow{Version: g.DataKeyVersion, KEKVersion: g.KEKVersion, Wrapped: wrapped}}
	gateway := mustDomain(t, "llm-gateway", "provider-credentials")
	webhook := mustDomain(t, "kernel", "webhook-secret")
	newU := func(d Domain) *Unsealer {
		t.Helper()
		u, err := NewUnsealer(UnsealerOptions{Source: src, Keyring: InstallationKeyring(prov), Logger: slog.New(slog.DiscardHandler), DataKeyTTL: ukTTL, Domain: d})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	named := g.Named[0]

	for _, c := range g.Credentials {
		t.Run("credential "+c.Label, func(t *testing.T) {
			sealed := mustGoldenHex(t, "the sealed value", c.Sealed)
			got, err := newU(gateway).Unseal(t.Context(), tid, c.ID, g.DataKeyVersion, sealed)
			if err != nil || got.Reveal() != c.Plaintext {
				t.Fatalf("does not open through llm-gateway/provider-credentials: %v", err)
			}
			fp, err := newU(gateway).Fingerprint(t.Context(), tid, g.DataKeyVersion, secret.New(c.Plaintext))
			if err != nil || fp != c.Fingerprint {
				t.Errorf("fingerprint %s (%v), the fixture says %s", fp, err, c.Fingerprint)
			}
			for _, d := range []Domain{webhook, mustDomain(t, "orbit", "ledger-notes"), mustDomain(t, "llm-gateway", "other-purpose")} {
				if _, err := newU(d).Unseal(t.Context(), tid, c.ID, g.DataKeyVersion, sealed); !errors.Is(err, ErrUndecryptable) {
					t.Errorf("opens through %v: %v", d, err)
				}
			}
		})
	}

	t.Run("the webhook secret", func(t *testing.T) {
		sealed := mustGoldenHex(t, "the sealed value", named.Sealed)
		raw, err := prov.Unwrap(t.Context(), g.KEKVersion, wrapped, DataAAD(tid, g.DataKeyVersion))
		if err != nil {
			t.Fatal(err)
		}
		wk, err := NewDataKey(raw, webhook, tid, g.DataKeyVersion)
		if err != nil {
			t.Fatal(err)
		}
		got, err := wk.OpenSecret(SecretKind(named.Kind), named.Object, sealed)
		if err != nil || string(got) != named.Plaintext {
			t.Fatalf("does not open through OpenSecret of kernel/webhook-secret: %v", err)
		}
		gk, err := NewDataKey(raw, gateway, tid, g.DataKeyVersion)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := gk.OpenSecret(SecretKind(named.Kind), named.Object, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("OpenSecret on a key of another domain: %v, want ErrUndecryptable", err)
		}
		if _, err := newU(gateway).Unseal(t.Context(), tid, named.Object, g.DataKeyVersion, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("a webhook secret opens as a credential: %v", err)
		}
	})
}

// TestUnsealerPerDomain is T-1382: two unsealers of two domains over one provider unwrap once each per
// tenant and lifetime, an invalidation of one leaves the other, and the behaviours of T-1375 hold for a
// new domain as for the gateway's.
func TestUnsealerPerDomain(t *testing.T) {
	t.Parallel()
	tid := ukTenant(1)
	gateway := mustDomain(t, "llm-gateway", "provider-credentials")
	alpha := mustDomain(t, "orbit", "ledger-notes")
	plain := "plaintext-domain-0001"

	t.Run("one unwrap per domain, tenant and lifetime", func(t *testing.T) {
		w := newUKWorld(t)
		w.addTenant(tid)
		ug, ua := newDomainUnsealer(t, w, gateway), newDomainUnsealer(t, w, alpha)
		sealedG := sealIn(t, w, gateway, tid, plain)
		sealedA := sealIn(t, w, alpha, tid, plain)
		for i := 0; i < 3; i++ {
			mustOpen(t, ug, tid, sealedG, plain)
			mustOpen(t, ua, tid, sealedA, plain)
		}
		if n := w.prov.unwraps.Load(); n != 2 {
			t.Errorf("%d unwraps for two domains of one tenant, want 2", n)
		}
		if n := w.src.count(tid); n != 2 {
			t.Errorf("%d reads of the row, want 2", n)
		}
		ug.Invalidate(tid)
		mustOpen(t, ua, tid, sealedA, plain)
		if n := w.prov.unwraps.Load(); n != 2 {
			t.Errorf("an invalidation of the gateway's unsealer emptied the other: %d unwraps, want 2", n)
		}
		mustOpen(t, ug, tid, sealedG, plain)
		if n := w.prov.unwraps.Load(); n != 3 {
			t.Errorf("%d unwraps after the invalidation, want 3", n)
		}
		ua.Flush()
		mustOpen(t, ug, tid, sealedG, plain)
		if n := w.prov.unwraps.Load(); n != 3 {
			t.Errorf("a flush of one unsealer emptied the other: %d unwraps, want 3", n)
		}
	})

	for name, d := range map[string]Domain{"the gateway's domain": gateway, "a new domain": alpha} {
		t.Run("the contract of the unsealer for "+name, func(t *testing.T) {
			t.Run("a second call reads no row", func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(tid)
				u := newDomainUnsealer(t, w, d)
				sealed := sealIn(t, w, d, tid, plain)
				mustOpen(t, u, tid, sealed, plain)
				mustOpen(t, u, tid, sealed, plain)
				if w.src.count(tid) != 1 || w.prov.unwraps.Load() != 1 {
					t.Errorf("%d reads and %d unwraps for two calls, want 1 and 1", w.src.count(tid), w.prov.unwraps.Load())
				}
			})
			t.Run("a key lives until the start of the loading call plus the lifetime", func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(tid)
				u := newDomainUnsealer(t, w, d)
				sealed := sealIn(t, w, d, tid, plain)
				mustOpen(t, u, tid, sealed, plain)
				w.clk.advance(ukTTL - 1)
				mustOpen(t, u, tid, sealed, plain)
				if w.src.count(tid) != 1 {
					t.Fatalf("read again within the lifetime")
				}
				w.clk.advance(1)
				mustOpen(t, u, tid, sealed, plain)
				if w.src.count(tid) != 2 {
					t.Errorf("%d reads, want 2", w.src.count(tid))
				}
			})
			t.Run("causes of the key material", func(t *testing.T) {
				for _, c := range []struct {
					name, cause string
					setup       func(w *ukWorld)
				}{
					{"no row", "data_key_missing", func(w *ukWorld) { w.src.rows = map[string]DataKeyRow{} }},
					{"unwrap", "data_key_unwrap", func(w *ukWorld) { w.prov.set(ErrUnwrap, false) }},
					{"provider out of reach", "kek_provider_unavailable", func(w *ukWorld) { w.prov.set(ErrProviderUnavailable, false) }},
				} {
					w := newUKWorld(t)
					w.addTenant(tid)
					u := newDomainUnsealer(t, w, d)
					sealed := sealIn(t, w, d, tid, plain)
					c.setup(w)
					var ue *UnsealError
					_, err := u.Unseal(context.Background(), tid, ukCred(1), 1, sealed)
					if err == nil || !errors.As(err, &ue) || ue.Cause != c.cause {
						t.Errorf("%s: %v, want cause %s", c.name, err, c.cause)
					}
				}
			})
			t.Run("a damaged value is authentication and the key stays cached", func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(tid)
				u := newDomainUnsealer(t, w, d)
				sealed := sealIn(t, w, d, tid, plain)
				bad := slices.Clone(sealed)
				bad[len(bad)-1] ^= 1
				var ue *UnsealError
				if _, err := u.Unseal(context.Background(), tid, ukCred(1), 1, bad); !errors.As(err, &ue) || ue.Cause != "authentication" {
					t.Fatalf("damaged value: %v", err)
				}
				mustOpen(t, u, tid, sealed, plain)
				if w.src.count(tid) != 1 {
					t.Errorf("%d reads, want 1", w.src.count(tid))
				}
			})
			t.Run("concurrent first calls share one load", func(t *testing.T) {
				w := newUKWorld(t)
				w.addTenant(tid)
				u := newDomainUnsealer(t, w, d)
				sealed := sealIn(t, w, d, tid, plain)
				done := make(chan struct{})
				for i := 0; i < 8; i++ {
					go func() {
						defer func() { done <- struct{}{} }()
						_, _ = u.Unseal(context.Background(), tid, ukCred(1), 1, sealed)
					}()
				}
				for i := 0; i < 8; i++ {
					<-done
				}
				u.loads.Wait()
				if n := w.prov.unwraps.Load(); n != 1 {
					t.Errorf("%d unwraps for eight concurrent calls, want 1", n)
				}
			})
		})
	}
}

// sealIn seals plain for ukCred(1) of the tenant in the domain with the data key of the world.
func sealIn(t *testing.T, w *ukWorld, d Domain, tid tenant.ID, plain string) []byte {
	t.Helper()
	dk, err := NewDataKey(w.deks[tid], d, tid, 1)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := dk.Seal(ukCred(1), []byte(plain))
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func mustOpen(t *testing.T, u *Unsealer, tid tenant.ID, sealed []byte, want string) {
	t.Helper()
	got, err := u.Unseal(context.Background(), tid, ukCred(1), 1, sealed)
	if err != nil || got.Reveal() != want {
		t.Fatalf("Unseal: %v", err)
	}
}

// gatewayDomain is the domain of the provider credentials, the one the sealed values of v0.4 belong to.
func gatewayDomain(t testing.TB) Domain {
	t.Helper()
	return mustDomain(t, "llm-gateway", "provider-credentials")
}

// fingerprintOf is dk.Fingerprint of a domain that has a fingerprint.
func fingerprintOf(t testing.TB, dk *DataKey, plain []byte) string {
	t.Helper()
	fp, err := dk.Fingerprint(plain)
	if err != nil {
		t.Fatal(err)
	}
	return fp
}
