package credentials

import (
	"context"
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/boundtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// deafSource never answers a read of a credential.
type deafSource struct{ *fakeSource }

func (deafSource) credentialByID(ctx context.Context, _ tenant.ID, _ string) (queries.GetCredentialForUseRow, error) {
	<-ctx.Done()
	return queries.GetCredentialForUseRow{}, ctx.Err()
}

func (deafSource) defaultCredential(ctx context.Context, _ tenant.ID, _ string) (queries.GetDefaultCredentialForUseRow, error) {
	<-ctx.Done()
	return queries.GetDefaultCredentialForUseRow{}, ctx.Err()
}

// The reads that open a credential end after lookup.Timeout with vault.ErrUnavailable: never "no
// credential", and a pinned one never falls back to the default.
func TestOpenOnASourceThatNeverAnswers(t *testing.T) {
	t.Parallel()
	w := newUWorld(t)
	o, err := newOpener(OpenerOptions{Keyring: vault.InstallationKeyring(w.prov), Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug"),
		CredentialTTL: ttlCredential, DataKeyTTL: ttlDataKey}, deafSource{w.src}, w.src)
	if err != nil {
		t.Fatal(err)
	}
	for name, pin := range map[string]string{"the default": "", "the pinned one": cuid(1)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := boundtest.Within(t, name, func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 3*lookup.Timeout)
				defer cancel()
				_, err := o.Open(ctx, Use{Principal: principalOf(uid(1), pin), RequestID: "req-0001", Provider: "openai"})
				return err
			})
			if !errors.Is(err, vault.ErrUnavailable) || errors.Is(err, ErrNoCredential) {
				t.Errorf("%v, want vault.ErrUnavailable", err)
			}
		})
	}
}
