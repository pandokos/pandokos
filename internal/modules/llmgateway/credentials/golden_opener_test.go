package credentials

import (
	"bytes"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// goldenWorld is an Opener over a fake source that holds the rows of the fixture.
type goldenWorld struct {
	g    goldenFile
	tid  tenant.ID
	src  *fakeSource
	logs *bytes.Buffer
	o    *Opener
}

func newGoldenWorld(t *testing.T) *goldenWorld {
	t.Helper()
	g := readGolden(t, goldenPath(t))
	tid, err := tenant.ParseID(g.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	prov, err := vault.NewLocalProvider(secret.New(g.KEKFile))
	if err != nil {
		t.Fatal(err)
	}
	w := &goldenWorld{g: g, tid: tid, src: newFakeSource(), logs: &bytes.Buffer{}}
	w.src.deks[fmt.Sprintf("%s/%d", tid, g.DataKeyVersion)] = vault.DataKeyRow{
		Version: g.DataKeyVersion, KEKVersion: g.KEKVersion, Wrapped: mustGoldenHex(t, "the wrapped data key", g.WrappedDataKey),
	}
	defaulted := map[string]bool{}
	for _, c := range g.Credentials {
		sealed := mustGoldenHex(t, "the sealed value", c.Sealed)
		w.src.creds[tid.String()+"/"+c.ID] = queries.GetCredentialForUseRow{
			ID: c.ID, Provider: c.Provider, Label: c.Label, State: "active", KeyVersion: g.DataKeyVersion, Secret: sealed, Fingerprint: c.Fingerprint,
		}
		if !defaulted[c.Provider] { // the first credential of a provider is its default
			defaulted[c.Provider] = true
			w.src.defaults[tid.String()+"/"+c.Provider] = queries.GetDefaultCredentialForUseRow{
				ID: c.ID, Provider: c.Provider, Label: c.Label, State: "active", KeyVersion: g.DataKeyVersion, Secret: sealed, Fingerprint: c.Fingerprint,
			}
		}
	}
	clk := &testClock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	w.o, err = newOpener(OpenerOptions{Keyring: vault.InstallationKeyring(prov), Logger: telemetry.NewLogger(w.logs, "debug"), Now: clk.now,
		CredentialTTL: ttlCredential, DataKeyTTL: ttlDataKey}, w.src, w.src)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestV04CredentialsOpenThroughTheOpener is T-1374: the credentials sealed by the vault of v0.4.0
// open through the whole Opener, pinned and by the default of their provider, and a row whose
// sealed bytes belong to another credential does not.
func TestV04CredentialsOpenThroughTheOpener(t *testing.T) {
	t.Parallel()

	t.Run("pinned", func(t *testing.T) {
		w := newGoldenWorld(t)
		for _, c := range w.g.Credentials {
			got, err := w.o.Open(t.Context(), Use{Principal: principalOf(w.tid, c.ID), RequestID: "req-0001", Provider: c.Provider})
			if err != nil {
				t.Fatalf("%s: %v", c.Label, err)
			}
			if got.Secret.Reveal() != c.Plaintext || got.ID != c.ID || got.Label != c.Label || got.Fingerprint != c.Fingerprint || !got.Pinned {
				t.Errorf("%s: opened ID %s label %q fingerprint %s pinned %v, or another plaintext", c.Label, got.ID, got.Label, got.Fingerprint, got.Pinned)
			}
		}
	})

	t.Run("by the default of the provider", func(t *testing.T) {
		w := newGoldenWorld(t)
		for _, c := range []goldenCredential{w.g.Credentials[0], w.g.Credentials[1]} { // the first of each provider
			got, err := w.o.Open(t.Context(), Use{Principal: principalOf(w.tid, ""), RequestID: "req-0001", Provider: c.Provider})
			if err != nil {
				t.Fatalf("%s: %v", c.Label, err)
			}
			if got.Secret.Reveal() != c.Plaintext || got.ID != c.ID || got.Label != c.Label || got.Fingerprint != c.Fingerprint || got.Pinned {
				t.Errorf("%s: opened ID %s label %q fingerprint %s pinned %v, or another plaintext", c.Label, got.ID, got.Label, got.Fingerprint, got.Pinned)
			}
		}
	})

	t.Run("a row whose sealed bytes belong to another credential", func(t *testing.T) {
		w := newGoldenWorld(t)
		long, short := w.g.Credentials[0], w.g.Credentials[1]
		k := w.tid.String() + "/" + short.ID
		row := w.src.creds[k]
		row.Secret = mustGoldenHex(t, "the sealed value", long.Sealed)
		w.src.creds[k] = row
		_, err := w.o.Open(t.Context(), Use{Principal: principalOf(w.tid, short.ID), RequestID: "req-0001", Provider: short.Provider})
		if !errors.Is(err, vault.ErrUndecryptable) {
			t.Fatalf("%v, want vault.ErrUndecryptable", err)
		}
		ls := logLines(t, w.logs, "credential cannot be opened")
		if len(ls) != 1 || ls[0]["cause"] != "authentication" {
			t.Errorf("log lines %v, want one with cause authentication", ls)
		}
	})
}
