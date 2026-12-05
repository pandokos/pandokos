package authn

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
)

// FuzzConfirmationClaim is T-1341: never a panic, and a token reported as bound has a 32-byte thumbprint that
// encodes back to the member of the claim.
func FuzzConfirmationClaim(f *testing.F) {
	sum := sha256.Sum256([]byte("a client certificate"))
	enc := base64.RawURLEncoding.EncodeToString(sum[:])
	for _, s := range []string{
		``, `{}`, `{"x5t#S256":"` + enc + `"}`, `{"x5t#S256":"` + enc + `="}`, `{"x5t#S256":"` + enc[:42] + `"}`,
		`{"x5t#S256":"` + enc + `","x5t#S256":"` + enc + `"}`, `{"jkt":"x"}`, `{"x5t#S256":1}`, `[]`, `"x"`, `null`,
		`{"x5t#S256":"` + enc + `","jkt":{"a":[1,2,{"b":null}]}}`, `{"x5t#S256":"A` + enc[1:] + `"}`, `{"x5t#S256"`, `{"`,
		`{"x5t#S256":"` + enc + `"} trailing`, "\x00",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, cnf string) {
		claims := map[string]json.RawMessage{}
		if cnf != "" {
			claims["cnf"] = json.RawMessage(cnf)
		}
		tp, bound, ok := confirmation(claims)
		if !ok {
			if bound {
				t.Fatal("bound and not ok")
			}
			return
		}
		if !bound {
			return
		}
		if !json.Valid([]byte(cnf)) {
			t.Fatalf("bound from invalid JSON %q", cnf)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(cnf), &obj); err != nil {
			t.Fatalf("bound, but cnf is not an object: %v", err)
		}
		var member string
		if err := json.Unmarshal(obj["x5t#S256"], &member); err != nil {
			t.Fatalf("bound, but x5t#S256 is not a string: %v", err)
		}
		if got := base64.RawURLEncoding.EncodeToString(tp[:]); got != member || len(member) != 43 {
			t.Fatalf("thumbprint %q does not encode back to the member %q", got, member)
		}
		if bytes.Equal(tp[:], make([]byte, 32)) && member != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
			t.Fatal("a zero thumbprint for another member")
		}
	})
}
