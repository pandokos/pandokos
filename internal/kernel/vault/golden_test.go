package vault

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/testutil"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/vault/v0.4-sealed.json")

// goldenFile is test/fixtures/vault/v0.4-sealed.json: values sealed by the vault of v0.4.0 with a
// synthetic key, the public byte sequences of T-301. It holds no secret.
type goldenFile struct {
	Comment        string             `json:"comment"`
	KEKFile        string             `json:"kek_file"`
	KEKVersion     string             `json:"kek_version"`
	Tenant         string             `json:"tenant"`
	DataKeyVersion int32              `json:"data_key_version"`
	WrappedDataKey string             `json:"wrapped_dek"`
	Credentials    []goldenCredential `json:"credentials"`
	Named          []goldenNamed      `json:"named"`
}

type goldenCredential struct {
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	Label       string `json:"label"`
	Plaintext   string `json:"plaintext"`
	Sealed      string `json:"sealed"`
	Fingerprint string `json:"fingerprint"`
	Hint        string `json:"hint"`
}

type goldenNamed struct {
	Kind      string `json:"kind"`
	Object    string `json:"object"`
	Plaintext string `json:"plaintext"`
	Sealed    string `json:"sealed"`
}

const goldenComment = "Values sealed by the vault of v0.4.0 with a synthetic key (the public byte sequence 40..5f). Not a secret. " +
	"Rewritten only by go test -run TestV04SealedValuesOpen -update at a commit whose internal/vault is v0.4.0's."

// goldenSeq is the public byte sequence from, from+1, ... of n bytes.
func goldenSeq(from, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(from + i)
	}
	return b
}

func goldenPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(testutil.RepoRoot(t), "test", "fixtures", "vault", "v0.4-sealed.json")
}

// writeGolden seals the values of the fixture with the code under test and writes the file. It
// is the only white-box part of the test: the named secret is sealed as SealNamed seals it.
func writeGolden(t *testing.T, path string) {
	t.Helper()
	g := goldenFile{
		Comment:        goldenComment,
		KEKFile:        "QEFCQ0RFRkdISUpLTE1OT1BRUlNUVVZXWFlaW1xdXl8=", // base64 of 40 41 .. 5f
		Tenant:         "00010203-0405-0607-0809-0a0b0c0d0e0f",
		DataKeyVersion: 1,
		Credentials: []goldenCredential{
			{ID: "10111213-1415-1617-1819-1a1b1c1d1e1f", Provider: "openai", Label: "long", Plaintext: "synthetic-golden-credential-0001"},
			{ID: "10111213-1415-1617-1819-1a1b1c1d1e20", Provider: "anthropic", Label: "short", Plaintext: "golden-short"},
			{ID: "10111213-1415-1617-1819-1a1b1c1d1e21", Provider: "openai", Label: "unicode", Plaintext: "synthetic-golden-crédential-ключ-0003"},
		},
		Named: []goldenNamed{
			{Kind: string(KindWebhookSecret), Object: "30313233-3435-3637-3839-3a3b3c3d3e3f", Plaintext: "synthetic-golden-webhook-secret-0001"},
		},
	}
	prov, err := NewLocalProvider(secret.New(g.KEKFile))
	if err != nil {
		t.Fatal(err)
	}
	g.KEKVersion = prov.Versions()[0]
	tid, err := tenant.ParseID(g.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	raw := goldenSeq(0x20, 32) // the data key of T-301; it is not written to the file
	_, wrapped, err := prov.Wrap(t.Context(), raw, DataAAD(tid, g.DataKeyVersion))
	if err != nil {
		t.Fatal(err)
	}
	g.WrappedDataKey = hex.EncodeToString(wrapped)
	dk, err := NewDataKey(raw, gatewayDomain(t), tid, g.DataKeyVersion)
	if err != nil {
		t.Fatal(err)
	}
	for i := range g.Credentials {
		c := &g.Credentials[i]
		plain := []byte(c.Plaintext)
		sealed, err := dk.Seal(c.ID, plain)
		if err != nil {
			t.Fatal(err)
		}
		c.Sealed = hex.EncodeToString(sealed)
		c.Fingerprint = fingerprintOf(t, dk, plain)
		c.Hint = Hint(c.Plaintext)
	}
	for i := range g.Named {
		n := &g.Named[i]
		aad, err := namedAAD(tid, SecretKind(n.Kind), n.Object, g.DataKeyVersion)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]byte, 1, 1+len(n.Plaintext)+dk.enc.Overhead())
		out[0] = sealFormat
		n.Sealed = hex.EncodeToString(dk.enc.Seal(out, nil, []byte(n.Plaintext), aad))
	}
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readGolden(t *testing.T, path string) goldenFile {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- a fixture of the repository
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatalf("the fixture is not valid: %v", err)
	}
	return g
}

func mustGoldenHex(t *testing.T, what, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("%s of the fixture is not hexadecimal: %v", what, err)
	}
	return b
}

// TestV04SealedValuesOpen is T-1373: the values sealed by the vault of v0.4.0 open with the code
// of every later commit, through the exported names of the package. With -update it rewrites the
// fixture; that is done once, at a commit whose internal/vault is v0.4.0's.
func TestV04SealedValuesOpen(t *testing.T) {
	t.Parallel()
	path := goldenPath(t)
	if *update {
		writeGolden(t, path)
	}
	g := readGolden(t, path)
	if len(g.Credentials) != 3 || len(g.Named) != 1 {
		t.Fatalf("the fixture holds %d credentials and %d named secrets, want 3 and 1", len(g.Credentials), len(g.Named))
	}
	tid, err := tenant.ParseID(g.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	prov, err := NewLocalProvider(secret.New(g.KEKFile))
	if err != nil {
		t.Fatal(err)
	}
	if v := prov.Versions(); len(v) != 1 || v[0] != g.KEKVersion {
		t.Fatalf("the provider of the fixture's key reports %v, the fixture says %q", v, g.KEKVersion)
	}
	wrapped := mustGoldenHex(t, "the wrapped data key", g.WrappedDataKey)
	raw, err := prov.Unwrap(t.Context(), g.KEKVersion, wrapped, DataAAD(tid, g.DataKeyVersion))
	if err != nil {
		t.Fatalf("the wrapped data key does not unwrap: %v", err)
	}
	if !bytes.Equal(raw, goldenSeq(0x20, 32)) {
		t.Fatal("the data key is not the published sequence")
	}
	dk, err := NewDataKey(raw, gatewayDomain(t), tid, g.DataKeyVersion)
	if err != nil {
		t.Fatal(err)
	}
	otherTenant, err := tenant.ParseID("ffffffff-0405-0607-0809-0a0b0c0d0e0f")
	if err != nil {
		t.Fatal(err)
	}
	otherDK, err := NewDataKey(raw, gatewayDomain(t), otherTenant, g.DataKeyVersion)
	if err != nil {
		t.Fatal(err)
	}
	otherVersion, err := NewDataKey(raw, gatewayDomain(t), tid, g.DataKeyVersion+1)
	if err != nil {
		t.Fatal(err)
	}
	named := g.Named[0]

	for _, c := range g.Credentials {
		t.Run("credential "+c.Label, func(t *testing.T) {
			sealed := mustGoldenHex(t, "the sealed value", c.Sealed)
			plain, err := dk.Open(c.ID, sealed)
			if err != nil {
				t.Fatalf("does not open: %v", err)
			}
			if string(plain) != c.Plaintext {
				t.Errorf("opens to another value (%d bytes, want %d)", len(plain), len(c.Plaintext))
			}
			if got := fingerprintOf(t, dk, plain); got != c.Fingerprint {
				t.Errorf("fingerprint %s, the fixture says %s", got, c.Fingerprint)
			}
			if got := Hint(string(plain)); got != c.Hint {
				t.Errorf("hint %q, the fixture says %q", got, c.Hint)
			}
			if _, err := dk.Open(g.Credentials[(indexOfGolden(g, c.ID)+1)%len(g.Credentials)].ID, sealed); !errors.Is(err, ErrUndecryptable) {
				t.Errorf("opens under another credential ID: %v", err)
			}
			if _, err := otherDK.Open(c.ID, sealed); !errors.Is(err, ErrUndecryptable) {
				t.Errorf("opens under another tenant: %v", err)
			}
			if _, err := otherVersion.Open(c.ID, sealed); !errors.Is(err, ErrUndecryptable) {
				t.Errorf("opens under another key version: %v", err)
			}
			if _, err := dk.OpenSecret(SecretKind(named.Kind), named.Object, sealed); !errors.Is(err, ErrUndecryptable) {
				t.Errorf("opens as a named secret: %v", err)
			}
		})
	}

	t.Run("named secret", func(t *testing.T) {
		sealed := mustGoldenHex(t, "the sealed value", named.Sealed)
		wdk, err := NewDataKey(raw, mustDomain(t, "kernel", "webhook-secret"), tid, g.DataKeyVersion)
		if err != nil {
			t.Fatal(err)
		}
		otherWDK, err := NewDataKey(raw, mustDomain(t, "kernel", "webhook-secret"), otherTenant, g.DataKeyVersion)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := wdk.OpenSecret(SecretKind(named.Kind), named.Object, sealed)
		if err != nil {
			t.Fatalf("does not open: %v", err)
		}
		if string(plain) != named.Plaintext {
			t.Errorf("opens to another value (%d bytes, want %d)", len(plain), len(named.Plaintext))
		}
		if _, err := dk.Open(named.Object, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("opens as a credential: %v", err)
		}
		if _, err := wdk.OpenSecret(SecretKind(named.Kind), g.Credentials[0].ID, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("opens as another object: %v", err)
		}
		if _, err := wdk.OpenSecret("pandokos/other/v1", named.Object, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("opens as another kind: %v", err)
		}
		if _, err := otherWDK.OpenSecret(SecretKind(named.Kind), named.Object, sealed); !errors.Is(err, ErrUndecryptable) {
			t.Errorf("opens under another tenant: %v", err)
		}
	})

	t.Run("a value sealed now has the same layout and opens", func(t *testing.T) {
		c := g.Credentials[0]
		sealed, err := dk.Seal(c.ID, []byte(c.Plaintext))
		if err != nil {
			t.Fatal(err)
		}
		const nonce, tag = 12, 16
		if len(sealed) != 1+nonce+len(c.Plaintext)+tag || sealed[0] != 0x01 {
			t.Errorf("layout: %d bytes starting with %#x, want 0x01, a %d-byte nonce, the ciphertext and a %d-byte tag", len(sealed), sealed[0], nonce, tag)
		}
		old := mustGoldenHex(t, "the sealed value", c.Sealed)
		if len(old) != len(sealed) || old[0] != sealed[0] {
			t.Errorf("a value of v0.4.0 has the layout (%d bytes, %#x), a new one (%d bytes, %#x)", len(old), old[0], len(sealed), sealed[0])
		}
		plain, err := dk.Open(c.ID, sealed)
		if err != nil || string(plain) != c.Plaintext {
			t.Errorf("a value sealed now does not open: %v", err)
		}
	})

	t.Run("through the unsealer", func(t *testing.T) {
		src := goldenSource{row: DataKeyRow{Version: g.DataKeyVersion, KEKVersion: g.KEKVersion, Wrapped: wrapped}}
		u, err := NewUnsealer(UnsealerOptions{Domain: gatewayDomain(t), Source: src, Keyring: InstallationKeyring(prov), Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute})
		if err != nil {
			t.Fatalf("NewUnsealer: %v", err)
		}
		for _, c := range g.Credentials {
			sealed := mustGoldenHex(t, "the sealed value", c.Sealed)
			got, err := u.Unseal(t.Context(), tid, c.ID, g.DataKeyVersion, sealed)
			if err != nil {
				t.Fatalf("%s: does not unseal: %v", c.Label, err)
			}
			if got.Reveal() != c.Plaintext {
				t.Errorf("%s: unseals to another value (%d bytes, want %d)", c.Label, len(got.Reveal()), len(c.Plaintext))
			}
			var ue *UnsealError
			_, err = u.Unseal(t.Context(), tid, named.Object, g.DataKeyVersion, sealed)
			if !errors.Is(err, ErrUndecryptable) || !errors.As(err, &ue) || ue.Cause != "authentication" {
				t.Errorf("%s: unseals under another credential ID: %v", c.Label, err)
			}
			_, err = u.Unseal(t.Context(), otherTenant, c.ID, g.DataKeyVersion, sealed)
			if !errors.Is(err, ErrUndecryptable) || !errors.As(err, &ue) || ue.Cause != "data_key_unwrap" {
				t.Errorf("%s: unseals under another tenant: %v", c.Label, err)
			}
		}
	})
}

// goldenSource serves the one data key row of the fixture, whatever the tenant: another tenant's
// associated data then does not unwrap it.
type goldenSource struct{ row DataKeyRow }

func (s goldenSource) DataKey(context.Context, tenant.ID, int32) (DataKeyRow, error) {
	return s.row, nil
}

func indexOfGolden(g goldenFile, id string) int {
	for i, c := range g.Credentials {
		if c.ID == id {
			return i
		}
	}
	return -1
}
