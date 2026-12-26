package credentials_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/test/boundtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// A lock on the table of the credential, or of its data key, ends the opening with vault.ErrUnavailable; once the
// lock is gone the credential opens.
func TestOpenOnLockedRows(t *testing.T) {
	t.Parallel()
	for name, table := range map[string]string{"the credential": "provider_credential", "the data key": "tenant_data_key"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newVWorld(t)
			a := w.d.SeedTenant(t, "tenant-a")
			const value = "synthetic-provider-value-lookup-0001"
			w.createCredential(t, w.sealer, a, "openai", "main", value)
			o := w.opener(t, &testutil.LogBuffer{}, w.prov, 30*time.Second, 5*time.Minute, nil)
			release := w.d.Lock(t, table)
			err := boundtest.Within(t, name, func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
				defer cancel()
				_, err := o.Open(ctx, credentials.Use{Principal: principalFor(a, ""), RequestID: "req-0001", Provider: "openai"})
				return err
			})
			if !errors.Is(err, vault.ErrUnavailable) || errors.Is(err, credentials.ErrNoCredential) {
				t.Errorf("%v, want vault.ErrUnavailable", err)
			}
			release()
			if got, err := open(t, o, principalFor(a, ""), "openai"); err != nil || got.Secret.Reveal() != value {
				t.Errorf("after the lock: %v", err)
			}
		})
	}
}
