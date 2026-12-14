package vault_test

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
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

// printSource serves one data key row, or fails.
type printSource struct {
	row vault.DataKeyRow
	err error
}

func (s printSource) DataKey(context.Context, tenant.ID, int32) (vault.DataKeyRow, error) {
	return s.row, s.err
}

// printProvider answers every unwrap with err when it is set.
type printProvider struct {
	vault.KeyProvider
	err error
}

func (p printProvider) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if p.err != nil {
		return nil, p.err
	}
	return p.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

// TestUnsealPrintsNothing is T-1377: a canary sealed and unsealed with a debug logger attached, and a
// failing unseal of each cause, leave neither the canary nor a key of any form in the log, in an error
// text or in any formatting of the Unsealer, of its provider and of its errors.
func TestUnsealPrintsNothing(t *testing.T) {
	t.Parallel()
	kek, dek := rawKey(t), rawKey(t)
	tid := tenantID(t, 7)
	local := provider(t, kek)
	dk := dataKey(t, dek, tid, 1)
	plain := []byte(fixtures.CanaryCredential)
	sealed, err := dk.Seal(credA, plain)
	if err != nil {
		t.Fatal(err)
	}
	version, wrapped, err := local.Wrap(t.Context(), dek, vault.DataAAD(tid, 1))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := hkdf.Key(sha256.New, dek, nil, "pandokos/vault/v1/credential-encryption", 32)
	if err != nil {
		t.Fatal(err)
	}
	fpk, err := hkdf.Key(sha256.New, dek, nil, "pandokos/vault/v1/credential-fingerprint", 32)
	if err != nil {
		t.Fatal(err)
	}
	var forbid []string
	for _, f := range [][]string{byteForms(kek), {base64.StdEncoding.EncodeToString(kek)}, byteForms(dek), byteForms(enc), byteForms(fpk), byteForms(wrapped),
		testutil.SecretForms(string(plain)), byteForms(plain), byteForms(sealed)} {
		forbid = append(forbid, f...)
	}
	good := vault.DataKeyRow{Version: 1, KEKVersion: version, Wrapped: wrapped}
	damaged := append([]byte(nil), wrapped...)
	damaged[len(damaged)-1] ^= 1

	var logs bytes.Buffer
	logger := telemetry.NewLogger(&logs, "debug")
	newUnsealer := func(t *testing.T, src printSource, prov vault.KeyProvider) *vault.Unsealer {
		t.Helper()
		u, err := vault.NewUnsealer(vault.UnsealerOptions{Domain: gatewayDomain(t), Source: src, Keyring: vault.InstallationKeyring(prov), Logger: logger, DataKeyTTL: time.Minute})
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
		outputs["fmt.Sprintln"] = fmt.Sprintln(v)
		outputs["wrapped in a struct, %+v"] = fmt.Sprintf("%+v", struct{ V any }{v})
		outputs["wrapped in a slice, %v"] = fmt.Sprintf("%v", []any{v})
		outputs["wrapped in a map, %v"] = fmt.Sprintf("%v", map[string]any{"v": v})
		var buf bytes.Buffer
		for _, h := range []slog.Handler{slog.NewJSONHandler(&buf, nil), slog.NewTextHandler(&buf, nil)} {
			l := slog.New(h)
			l.Info("value", "v", v)
			l.Info("value", slog.Any("v", v), slog.Group("g", slog.Any("w", v)))
			l.With("v", v).Error("with")
		}
		outputs["slog"] = buf.String()
		if j, err := json.Marshal(v); err == nil {
			outputs["json.Marshal"] = string(j)
		}
		if j, err := json.MarshalIndent(map[string]any{"v": v}, "", " "); err == nil {
			outputs["json.MarshalIndent"] = string(j)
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
				if f != "" && len(f) >= 6 && strings.Contains(out, f) {
					t.Errorf("%s through %s: form %d of a secret or a key is printed", name, where, i)
				}
			}
		}
	}

	t.Run("a successful unseal", func(t *testing.T) {
		u := newUnsealer(t, printSource{row: good}, local)
		got, err := u.Unseal(t.Context(), tid, credA, 1, sealed)
		if err != nil || got.Reveal() != string(plain) {
			t.Fatalf("Unseal: %v", err)
		}
		if _, err := u.Unseal(t.Context(), tid, credA, 1, sealed); err != nil {
			t.Fatal(err)
		}
		u.Invalidate(tid)
		u.Flush()
		if got := fmt.Sprintf("%v", u); got != secret.Redacted {
			t.Errorf("*Unsealer prints %q, want %q", got, secret.Redacted)
		}
		check(t, "*Unsealer", u)
		check(t, "KeyProvider", local)
		check(t, "KeyProvider of the options", vault.KeyProvider(printProvider{KeyProvider: local}))
	})

	for _, c := range []struct {
		name  string
		src   printSource
		prov  vault.KeyProvider
		cred  string
		cause string // empty: not an *UnsealError
	}{
		{"no data key", printSource{err: store.ErrNoRows}, local, credA, "data_key_missing"},
		{"a data key that does not unwrap", printSource{row: vault.DataKeyRow{Version: 1, KEKVersion: version, Wrapped: damaged}}, local, credA, "data_key_unwrap"},
		{"a version of the key-encryption key that is not served", printSource{row: vault.DataKeyRow{Version: 1, KEKVersion: "local-0000000000000000", Wrapped: wrapped}}, local, credA, "kek_unavailable"},
		{"a key provider out of reach", printSource{row: good}, printProvider{KeyProvider: local, err: vault.ErrProviderUnavailable}, credA, "kek_provider_unavailable"},
		{"a value that does not open", printSource{row: good}, local, credB, "authentication"},
		{"a source out of reach", printSource{err: errors.New("the database is out of reach")}, local, credA, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			u := newUnsealer(t, c.src, c.prov)
			_, err := u.Unseal(t.Context(), tid, c.cred, 1, sealed)
			if err == nil {
				t.Fatal("no error")
			}
			var ue *vault.UnsealError
			if got := errors.As(err, &ue); got != (c.cause != "") || (got && ue.Cause != c.cause) {
				t.Fatalf("%v: UnsealError %v with cause %q, want cause %q", err, got, c.cause, c.cause)
			}
			check(t, "the error", err)
			if ue != nil {
				check(t, "*UnsealError", ue)
				check(t, "UnsealError", *ue)
			}
			check(t, "*Unsealer", u)
		})
	}

	// Everything the cases above made the Unsealer write.
	for i, f := range forbid {
		if f != "" && len(f) >= 6 && strings.Contains(logs.String(), f) {
			t.Errorf("form %d of a secret or a key is in the log", i)
		}
	}
}
