package vault_test

// Sprint 14.3, part B: T-1381. It builds only once part C2 adds NewDomain and the domain of a data key and
// of an unsealer; part C2 removes the build tag.

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestDomainsPrintNothing is T-1381: as T-1377, once per domain (the two of v0.4 and a new one). A canary
// sealed, unsealed and fingerprinted with a debug logger attached, and a failing unseal of each cause,
// leave neither the canary nor a key of any form in the log, in an error text or in any formatting of the
// unsealer, of the domain, of the provider and of the errors. A domain formats as its label.
func TestDomainsPrintNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, module, purpose string
		enc, fp               string // the HKDF infos of the subkeys; fp is empty when the domain has none
	}{
		{"the credentials of the gateway", "llm-gateway", "provider-credentials", "pandokos/vault/v1/credential-encryption", "pandokos/vault/v1/credential-fingerprint"},
		{"the webhook secrets of the kernel", "kernel", "webhook-secret", "pandokos/vault/v1/credential-encryption", ""},
		{"a new domain", "orbit", "ledger-notes", "pandokos/orbit/v1/ledger-notes/encryption", "pandokos/orbit/v1/ledger-notes/fingerprint"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d, err := vault.NewDomain(c.module, c.purpose)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := fmt.Sprintf("%v %s %+v", d, d, d), strings.Repeat(c.module+"/"+c.purpose+" ", 3); got+" " != want {
				t.Errorf("the domain formats as %q, want its label %q three times", got, c.module+"/"+c.purpose)
			}
			kek, dek := rawKey(t), rawKey(t)
			tid := tenantID(t, 7)
			local := provider(t, kek)
			dk, err := vault.NewDataKey(dek, d, tid, 1)
			if err != nil {
				t.Fatal(err)
			}
			plain := []byte(fixtures.CanaryCredential)
			sealed, err := dk.Seal(credA, plain)
			if err != nil {
				t.Fatal(err)
			}
			version, wrapped, err := local.Wrap(t.Context(), dek, vault.DataAAD(tid, 1))
			if err != nil {
				t.Fatal(err)
			}
			enc, err := hkdf.Key(sha256.New, dek, nil, c.enc, 32)
			if err != nil {
				t.Fatal(err)
			}
			keys := [][]byte{kek, dek, enc, wrapped, plain, sealed}
			if c.fp != "" {
				fpk, err := hkdf.Key(sha256.New, dek, nil, c.fp, 32)
				if err != nil {
					t.Fatal(err)
				}
				keys = append(keys, fpk)
			}
			var forbid []string
			for _, k := range keys {
				forbid = append(forbid, byteForms(k)...)
			}
			forbid = append(forbid, base64.StdEncoding.EncodeToString(kek))
			forbid = append(forbid, testutil.SecretForms(string(plain))...)
			good := vault.DataKeyRow{Version: 1, KEKVersion: version, Wrapped: wrapped}
			damaged := append([]byte(nil), wrapped...)
			damaged[len(damaged)-1] ^= 1

			var logs bytes.Buffer
			logger := telemetry.NewLogger(&logs, "debug")
			newUnsealer := func(t *testing.T, src printSource, prov vault.KeyProvider) *vault.Unsealer {
				t.Helper()
				u, err := vault.NewUnsealer(vault.UnsealerOptions{Source: src, Keyring: vault.InstallationKeyring(prov), Logger: logger, DataKeyTTL: time.Minute, Domain: d})
				if err != nil {
					t.Fatalf("NewUnsealer: %v", err)
				}
				return u
			}
			check := func(t *testing.T, name string, v any) {
				t.Helper()
				outputs := map[string]string{}
				for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d", "%T"} {
					outputs["fmt "+verb] = fmt.Sprintf(verb, v)
				}
				outputs["fmt.Sprint"] = fmt.Sprint(v)
				outputs["wrapped in a struct, %+v"] = fmt.Sprintf("%+v", struct{ V any }{v})
				var buf bytes.Buffer
				for _, h := range []slog.Handler{slog.NewJSONHandler(&buf, nil), slog.NewTextHandler(&buf, nil)} {
					slog.New(h).Info("value", "v", v)
				}
				outputs["slog"] = buf.String()
				if j, err := json.Marshal(v); err == nil {
					outputs["json.Marshal"] = string(j)
				}
				if m, ok := v.(encoding.TextMarshaler); ok {
					if b, err := m.MarshalText(); err == nil {
						outputs["MarshalText"] = string(b)
					}
				}
				if e, ok := v.(error); ok {
					outputs["Error"] = e.Error()
				}
				for where, out := range outputs {
					for i, f := range forbid {
						if len(f) >= 6 && strings.Contains(out, f) {
							t.Errorf("%s through %s: form %d of a secret or a key is printed", name, where, i)
						}
					}
				}
			}

			t.Run("a successful use", func(t *testing.T) {
				u := newUnsealer(t, printSource{row: good}, local)
				got, err := u.Unseal(t.Context(), tid, credA, 1, sealed)
				if err != nil || got.Reveal() != string(plain) {
					t.Fatalf("Unseal: %v", err)
				}
				fp, err := u.Fingerprint(t.Context(), tid, 1, secret.New(string(plain)))
				if c.fp == "" {
					if err == nil {
						t.Error("Fingerprint answered in a domain without a fingerprint subkey")
					}
					check(t, "the error of a fingerprint", err)
				} else {
					if err != nil {
						t.Fatalf("Fingerprint: %v", err)
					}
					if len(fp) != 32 {
						t.Errorf("a fingerprint of %d characters, want 32", len(fp))
					}
				}
				if got := fmt.Sprintf("%v", u); got != secret.Redacted {
					t.Errorf("*Unsealer prints %q, want %q", got, secret.Redacted)
				}
				check(t, "*Unsealer", u)
				check(t, "the domain", d)
				check(t, "the data key", dk)
			})

			for _, f := range []struct {
				name  string
				src   printSource
				prov  vault.KeyProvider
				cred  string
				cause string
			}{
				{"no data key", printSource{err: store.ErrNoRows}, local, credA, "data_key_missing"},
				{"a data key that does not unwrap", printSource{row: vault.DataKeyRow{Version: 1, KEKVersion: version, Wrapped: damaged}}, local, credA, "data_key_unwrap"},
				{"a key provider out of reach", printSource{row: good}, printProvider{KeyProvider: local, err: vault.ErrProviderUnavailable}, credA, "kek_provider_unavailable"},
				{"a value that does not open", printSource{row: good}, local, credB, "authentication"},
				{"a source out of reach", printSource{err: errors.New("the database is out of reach")}, local, credA, ""},
			} {
				t.Run(f.name, func(t *testing.T) {
					u := newUnsealer(t, f.src, f.prov)
					_, err := u.Unseal(t.Context(), tid, f.cred, 1, sealed)
					if err == nil {
						t.Fatal("no error")
					}
					var ue *vault.UnsealError
					if got := errors.As(err, &ue); got != (f.cause != "") || (got && ue.Cause != f.cause) {
						t.Fatalf("%v: cause %q wanted", err, f.cause)
					}
					check(t, "the error", err)
					if _, ferr := u.Fingerprint(context.Background(), tid, 1, secret.New(string(plain))); ferr != nil {
						check(t, "the error of Fingerprint", ferr)
					}
					check(t, "*Unsealer", u)
				})
			}

			for i, f := range forbid {
				if len(f) >= 6 && strings.Contains(logs.String(), f) {
					t.Errorf("form %d of a secret or a key is in the log", i)
				}
			}
		})
	}
}
