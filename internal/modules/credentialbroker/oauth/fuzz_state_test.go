package oauth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The state that a browser brings back never panics the parser; an accepted one has a single spelling, names the
// tenant of its first bytes, which is not the zero one, and comes with the digest of the whole of it.
func FuzzParseState(f *testing.F) {
	// The seeds are not vacuous: a state of the product is accepted.
	state, _, err := NewState(tenant.ID{1})
	if err != nil {
		f.Fatal(err)
	}
	if tid, _, ok := ParseState(state); !ok || tid != (tenant.ID{1}) {
		f.Fatalf("a new state is refused: %v, %v", tid, ok)
	}
	plain := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 48))
	for _, seed := range []string{plain, "", plain[1:], plain + "A", plain + "\n", plain[:63] + "=", plain[:63] + "+", plain[:63] + "/",
		plain[:62] + "%4", "\x00" + plain[1:], strings.Repeat("A", 64), strings.Repeat("_", 64), strings.Repeat("-", 64), strings.Repeat("é", 32)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, state string) {
		tid, hash, ok := ParseState(state)
		if !ok {
			return
		}
		b, err := base64.RawURLEncoding.DecodeString(state)
		if err != nil {
			t.Fatalf("%q is accepted and is not base64url: %v", state, err)
		}
		if again := base64.RawURLEncoding.EncodeToString(b); again != state {
			t.Fatalf("%q is accepted and is written %q", state, again)
		}
		if tid.IsZero() || !bytes.HasPrefix(b, tid[:]) || len(b) <= len(tid) {
			t.Fatalf("%q: the tenant is %x", state, tid[:])
		}
		if hash != sha256.Sum256([]byte(state)) {
			t.Fatalf("%q: the digest is not that of the state", state)
		}
	})
}
