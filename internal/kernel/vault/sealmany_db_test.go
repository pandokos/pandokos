package vault_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
)

// countingProvider counts the unwraps of a key provider, and refuses them when told to.
type countingProvider struct {
	vault.KeyProvider
	unwraps atomic.Int32
	broken  atomic.Bool
}

func (p *countingProvider) Unwrap(c context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	p.unwraps.Add(1)
	if p.broken.Load() {
		return nil, vault.ErrUnwrap
	}
	return p.KeyProvider.Unwrap(c, version, wrapped, aad)
}

func recordID(i int) string { return fmt.Sprintf("0192f0f0-5555-7000-8000-%012x", i+1) }

// TestSealManyDB is T-1925.
func TestSealManyDB(t *testing.T) {
	t.Parallel()
	w := newVWorld(t)
	prov := &countingProvider{KeyProvider: w.prov}
	d, err := vault.NewDomain("pseudonymization", "token-vault")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := vault.NewSealer(vault.InstallationKeyring(prov), d)
	if err != nil {
		t.Fatal(err)
	}
	unsealer := func(d vault.Domain) *vault.Unsealer {
		u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: w.admin, Keyring: vault.InstallationKeyring(w.prov), Domain: d,
			Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	sealMany := func(tid tenant.ID, values []vault.Value) (vault.Batch, error) {
		var b vault.Batch
		err := w.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			var err error
			b, err = sealer.SealMany(c, tx, tid, values)
			return err
		})
		return b, err
	}
	dataKeys := func(tid tenant.ID) int {
		return count(t, w, `SELECT count(*) FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, tid.String())
	}

	tid := w.d.SeedTenant(t, "batch")
	const n = 50
	values := make([]vault.Value, 0, n+2)
	for i := range n {
		v := vault.Value{RecordID: recordID(i), Plaintext: []byte(fmt.Sprintf("synthetic value %02d", i))}
		if i%2 == 0 {
			v.Index = []byte(fmt.Sprintf("synthetic index %02d", i))
		}
		values = append(values, v)
	}
	values = append(values, vault.Value{Index: []byte("synthetic index alone")})

	first, err := sealMany(tid, values)
	if err != nil {
		t.Fatalf("SealMany: %v", err)
	}
	if got := prov.unwraps.Load(); got != 1 {
		t.Errorf("%d unwraps for %d values, want 1", got, len(values))
	}
	if !first.DataKeyCreated || first.KeyVersion != 1 || first.KEKVersion != activeVersion(t, w.prov) || len(first.Values) != len(values) {
		t.Fatalf("created %v, version %d, %d values", first.DataKeyCreated, first.KeyVersion, len(first.Values))
	}
	u := unsealer(d)
	for i, s := range first.Values {
		in := values[i]
		if in.Plaintext == nil {
			if s.Sealed != nil {
				t.Errorf("value %d: sealed without a plaintext", i)
			}
		} else {
			got, err := u.Unseal(ctx(t), tid, in.RecordID, first.KeyVersion, s.Sealed)
			if err != nil || got.Reveal() != string(in.Plaintext) {
				t.Errorf("value %d does not open: %v", i, err)
			}
			if bytes.Contains(s.Sealed, in.Plaintext) {
				t.Errorf("value %d holds the plaintext", i)
			}
		}
		if in.Index == nil {
			if s.Fingerprint != nil {
				t.Errorf("value %d: a fingerprint without an index", i)
			}
			continue
		}
		want, err := u.Fingerprint(ctx(t), tid, first.KeyVersion, secret.New(string(in.Index)))
		if err != nil || len(s.Fingerprint) != 16 || hex.EncodeToString(s.Fingerprint) != want {
			t.Errorf("value %d: the fingerprint is not the unsealer's: %v", i, err)
		}
	}

	t.Run("a second batch creates no key and unwraps once", func(t *testing.T) {
		before := prov.unwraps.Load()
		b, err := sealMany(tid, values[:3])
		if err != nil || b.DataKeyCreated || len(b.Values) != 3 || prov.unwraps.Load() != before+1 {
			t.Fatalf("created %v, %d unwraps: %v", b.DataKeyCreated, prov.unwraps.Load()-before, err)
		}
	})

	t.Run("nothing else opens a value", func(t *testing.T) {
		other := w.d.SeedTenant(t, "other")
		if _, err := sealMany(other, values[:1]); err != nil {
			t.Fatal(err)
		}
		elsewhere, err := vault.NewDomain("pseudonymization", "something-else")
		if err != nil {
			t.Fatal(err)
		}
		sealed, id := first.Values[0].Sealed, values[0].RecordID
		for name, open := range map[string]func() error{
			"another tenant":  func() error { _, err := u.Unseal(ctx(t), other, id, 1, sealed); return err },
			"another record":  func() error { _, err := u.Unseal(ctx(t), tid, recordID(1), 1, sealed); return err },
			"another domain":  func() error { _, err := unsealer(elsewhere).Unseal(ctx(t), tid, id, 1, sealed); return err },
			"another version": func() error { _, err := u.Unseal(ctx(t), tid, id, 2, sealed); return err },
		} {
			if open() == nil {
				t.Errorf("%s opens the value", name)
			}
		}
	})

	t.Run("the creation of the data key rolls back with the transaction", func(t *testing.T) {
		fresh := w.d.SeedTenant(t, "rolled-back")
		abort := errors.New("abort")
		err := w.admin.WithTenant(ctx(t), fresh, func(c context.Context, tx store.Tx) error {
			b, err := sealer.SealMany(c, tx, fresh, []vault.Value{{Index: []byte("synthetic index")}})
			if err != nil || !b.DataKeyCreated {
				return fmt.Errorf("created %v: %w", b.DataKeyCreated, err)
			}
			return abort
		})
		if !errors.Is(err, abort) {
			t.Fatal(err)
		}
		if got := dataKeys(fresh); got != 0 {
			t.Errorf("%d data keys after the rollback", got)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		fresh := w.d.SeedTenant(t, "refused")
		good := vault.Value{RecordID: recordID(0), Plaintext: []byte("synthetic value")}
		for name, in := range map[string][]vault.Value{
			"an empty list":           {},
			"a value with neither":    {good, {RecordID: recordID(1)}},
			"an empty plaintext":      {{RecordID: recordID(0), Plaintext: []byte{}}},
			"a record id that is bad": {{RecordID: "not-an-id", Plaintext: []byte("synthetic value")}},
		} {
			b, err := sealMany(fresh, in)
			if err == nil || len(b.Values) != 0 {
				t.Errorf("%s: %d values, %v", name, len(b.Values), err)
			}
		}
		if got := dataKeys(fresh); got != 0 {
			t.Errorf("%d data keys after refused calls", got)
		}
	})

	t.Run("a data key that does not unwrap", func(t *testing.T) {
		prov.broken.Store(true)
		defer prov.broken.Store(false)
		_, err := sealMany(tid, values[:1])
		var se *vault.SealError
		if !errors.Is(err, vault.ErrUnavailable) || !errors.As(err, &se) || se.Cause != "data_key_unwrap" || se.TenantID != tid {
			t.Errorf("%v", err)
		}
	})

	t.Run("values print nothing", func(t *testing.T) {
		in := vault.Value{RecordID: recordID(0), Plaintext: []byte("synthetic canary"), Index: []byte("synthetic canary")}
		for _, v := range []any{in, first, first.Values[0]} {
			if got := fmt.Sprintf("%v %+v %#v %s", v, v, v, v); strings.Contains(got, "synthetic") || !strings.Contains(got, "REDACTED") {
				t.Errorf("%T prints its content", v)
			}
		}
	})
}
