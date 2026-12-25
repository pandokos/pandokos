package vault

import (
	"context"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/boundtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// heldSource answers a read of a data key when it is released, or with the end of the context of the read.
type heldSource struct {
	release chan struct{}
	row     DataKeyRow
	reads   atomic.Int32
}

func (s *heldSource) DataKey(ctx context.Context, _ tenant.ID, _ int32) (DataKeyRow, error) {
	s.reads.Add(1)
	select {
	case <-s.release:
		return s.row, nil
	case <-ctx.Done():
		return DataKeyRow{}, ctx.Err()
	}
}

func heldUnsealer(t *testing.T, src DataKeySource, kr *Keyring) *Unsealer {
	t.Helper()
	u, err := NewUnsealer(UnsealerOptions{Domain: gatewayDomain(t), Source: src, Keyring: kr, Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), DataKeyTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func localKeyring(t *testing.T) *LocalProvider {
	t.Helper()
	key, err := GenerateLocalKey()
	if err != nil {
		t.Fatal(err)
	}
	local, err := NewLocalProvider(key)
	if err != nil {
		t.Fatal(err)
	}
	return local
}

// The load of a data key is shared: it has its own bound, so that a caller with none is not held by a source that
// never answers, and one caller that leaves does not end the load of the others.
func TestUnsealReadsAreBounded(t *testing.T) {
	t.Parallel()
	a := ukTenant(1)

	t.Run("a source that never answers", func(t *testing.T) {
		t.Parallel()
		u := heldUnsealer(t, &heldSource{release: make(chan struct{})}, InstallationKeyring(localKeyring(t)))
		err := boundtest.Within(t, "the data key", func() error {
			ctx, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
			defer cancel()
			_, err := u.Unseal(ctx, a, ukCred(1), 1, []byte("sealed"))
			return err
		})
		var ue *UnsealError
		if !errors.Is(err, ErrUnavailable) || errors.As(err, &ue) {
			t.Errorf("%v, want ErrUnavailable and no fault of the key material", err)
		}
	})

	t.Run("a caller that leaves does not end the load", func(t *testing.T) {
		t.Parallel()
		local := localKeyring(t)
		raw := make([]byte, dataKeyLen)
		if _, err := rand.Read(raw); err != nil {
			t.Fatal(err)
		}
		version, wrapped, err := local.Wrap(context.Background(), raw, DataAAD(a, 1))
		if err != nil {
			t.Fatal(err)
		}
		dk, err := NewDataKey(raw, gatewayDomain(t), a, 1)
		if err != nil {
			t.Fatal(err)
		}
		sealed, err := dk.Seal(ukCred(1), []byte("plaintext-0001"))
		if err != nil {
			t.Fatal(err)
		}
		src := &heldSource{release: make(chan struct{}), row: DataKeyRow{Version: 1, KEKVersion: version, Wrapped: wrapped}}
		u := heldUnsealer(t, src, InstallationKeyring(local))
		stays := make(chan error, 1)
		go func() {
			got, err := u.Unseal(context.Background(), a, ukCred(1), 1, sealed)
			if err == nil && got.Reveal() != "plaintext-0001" {
				err = errors.New("another value")
			}
			stays <- err
		}()
		testutil.Eventually(t, 5*time.Second, "the read", func() bool { return src.reads.Load() == 1 })
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if _, err := u.Unseal(ctx, a, ukCred(1), 1, sealed); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the caller that leaves: %v", err)
		}
		close(src.release)
		if err := <-stays; err != nil {
			t.Errorf("the caller that stays: %v", err)
		}
		if n := src.reads.Load(); n != 1 {
			t.Errorf("%d reads, want one load", n)
		}
	})

	// The key of the organization is read by the keyring, in the same load.
	t.Run("the key of the organization on a silent database", func(t *testing.T) {
		t.Parallel()
		orgKey, data := make([]byte, 32), make([]byte, dataKeyLen)
		wrapped, err := sealOrganizationForm(orgKey, 1, data, []byte("aad"))
		if err != nil {
			t.Fatal(err)
		}
		kr, err := NewKeyring(KeyringOptions{Provider: localKeyring(t), DB: boundtest.SilentStore(t, store.RoleGateway, 1)})
		if err != nil {
			t.Fatal(err)
		}
		src := &heldSource{release: make(chan struct{}), row: DataKeyRow{Version: 1, KEKVersion: "v1", Wrapped: wrapped}}
		close(src.release)
		u := heldUnsealer(t, src, kr)
		err = boundtest.Within(t, "the organization key", func() error {
			ctx, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
			defer cancel()
			_, err := u.Unseal(ctx, a, ukCred(1), 1, []byte("sealed"))
			return err
		})
		var ue *UnsealError
		if !errors.Is(err, ErrUnavailable) || errors.As(err, &ue) {
			t.Errorf("%v, want ErrUnavailable and no fault of the key material", err)
		}
	})
}
