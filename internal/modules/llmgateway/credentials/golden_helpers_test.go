package credentials

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// goldenFile is test/fixtures/vault/v0.4-sealed.json: values sealed by the vault of v0.4.0 with a
// synthetic key, the public byte sequences of T-301. It holds no secret. The fixture is written by
// TestV04SealedValuesOpen of the vault; this package only reads it.
type goldenFile struct {
	Comment        string             `json:"comment"`
	KEKFile        string             `json:"kek_file"`
	KEKVersion     string             `json:"kek_version"`
	Tenant         string             `json:"tenant"`
	DataKeyVersion int32              `json:"data_key_version"`
	WrappedDataKey string             `json:"wrapped_data_key"`
	Credentials    []goldenCredential `json:"credentials"`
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

func goldenPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(testutil.RepoRoot(t), "test", "fixtures", "vault", "v0.4-sealed.json")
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
