package gateway_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/gateway"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// noCertificates is a certAuth that says it accepts no client certificates, as an authenticator of a cell with
// no client authorities does.
type noCertificates struct{ *certAuth }

func (noCertificates) AcceptsCertificates() bool { return false }

// TestExplicitCredentialNeverFallsBack: a header that holds something the family does not accept as a
// credential is an explicit credential that fails, and a verified certificate does not take its place; and a
// cell that accepts no client certificates treats the literal as any other credential.
func TestExplicitCredentialNeverFallsBack(t *testing.T) {
	t.Parallel()
	good := leaf(t, "workload.example.test")
	newAuth := func() *certAuth {
		return &certAuth{key: testKey, identity: "workload.example.test", principal: testutil.InferencePrincipal()}
	}
	t.Run("headers that carry a credential the family does not accept", func(t *testing.T) {
		for name, hdr := range map[string]http.Header{
			"a scheme that is not bearer":             {"Authorization": {"Basic dXNlcjpwdw=="}},
			"a bearer with no value":                  {"Authorization": {"Bearer "}},
			"two different values in the two headers": {"X-Api-Key": {"pdk_one"}, "Authorization": {"Bearer pdk_two"}},
		} {
			a := newAuth()
			h := newFamilies(t, func(o *gateway.Options) { o.Authenticator = a })
			hdr.Set("Content-Type", "application/json")
			hdr.Set("Anthropic-Version", anthropicVersion)
			rec := serve(h, http.MethodPost, anthropicRoute, messages(fakeprovider.ModelBasic, false), hdr, good)
			if rec.Code != 401 {
				t.Errorf("%s: status %d, want 401: the certificate must not take the place of an explicit credential", name, rec.Code)
			}
			if keys, leaves := a.calls(); leaves != 0 || len(keys) != 0 {
				t.Errorf("%s: an authenticator was asked (%v, %d)", name, keys, leaves)
			}
		}
	})
	t.Run("a cell with no client authorities", func(t *testing.T) {
		a := newAuth()
		h := newFamilies(t, func(o *gateway.Options) { o.Authenticator = noCertificates{a} })
		hdr := http.Header{"Content-Type": {"application/json"}, "Authorization": {"Bearer client-certificate"}}
		rec := serve(h, http.MethodPost, route, chat(fakeprovider.ModelBasic, false), hdr, good)
		if rec.Code != 401 {
			t.Fatalf("status %d, want 401", rec.Code)
		}
		keys, leaves := a.calls()
		if leaves != 0 || strings.Join(keys, ",") != "client-certificate" {
			t.Errorf("the literal was not handled as before: %v, %d certificates", keys, leaves)
		}
	})
}
