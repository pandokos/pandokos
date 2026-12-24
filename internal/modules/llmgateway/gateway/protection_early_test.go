package gateway_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/testutil"
)

// A call can end before protection has searched the values of its metadata headers. Its usage record keeps them
// only for an account that no policy applies to; after protection let the call through it keeps them for any.
func TestMetadataOfACallThatEndsEarly(t *testing.T) {
	const path = "/openai/v1/chat/completions"
	credentials := func(err error) func(*gateway.Options) {
		return func(o *gateway.Options) {
			c := testutil.StaticCredentials(map[string]string{"openai": "k-1"})
			c.Err = err
			o.Credentials = c
		}
	}
	ends := map[string]func(*gateway.Options){
		"no credential":       credentials(gateway.ErrNoCredential),
		"credential denied":   credentials(gateway.ErrCredentialDenied),
		"key service is away": credentials(errors.New("away")),
		"limit refusal": func(o *gateway.Options) {
			o.Limits = testutil.NewStaticLimits().Refuse(refusalOf("requests_per_minute"))
		},
	}
	for name, change := range ends {
		for _, c := range []struct {
			account string
			port    gateway.Pseudonymizer
			kept    int
		}{{"with a policy", protecting(), 0}, {"without a policy", testutil.NoPseudonymizer{}, 1}} {
			h := over(t, &provider{}, c.port, change)
			hdr := headerFor(path)
			hdr.Set("X-Pandokos-Metadata-Who", plantedValue)
			h.send(t, http.MethodPost, path, []byte(allRoutes[path]), hdr)
			if rec := h.oneRecord(t); len(rec.Metadata) != c.kept || rec.MetadataDropped != 1-c.kept {
				t.Errorf("%s, %s: %d entries kept and %d dropped", name, c.account, len(rec.Metadata), rec.MetadataDropped)
			}
		}
	}
	// Protection that ends without an answer has not searched them.
	port := &counted{inner: protecting(), panicsAt: "begin"}
	h := over(t, &provider{}, port, nil)
	hdr := headerFor(path)
	hdr.Set("X-Pandokos-Metadata-Who", plantedValue)
	if resp, err := h.request(ctx5(t), t, http.MethodPost, path, []byte(allRoutes[path]), hdr); err == nil {
		_ = resp.Body.Close()
	}
	if rec := h.oneRecord(t); len(rec.Metadata) != 0 {
		t.Error("protection that failed: the record keeps metadata")
	}
	// Once it has let a call through, they are recorded.
	for _, state := range []gateway.ProtectionState{gateway.ProtectionProtected, gateway.ProtectionExemptAccount,
		gateway.ProtectionExemptModel, gateway.ProtectionNone} {
		h := over(t, &provider{}, &protector{state: state}, nil)
		h.send(t, http.MethodPost, path, []byte(allRoutes[path]), hdr)
		if rec := h.oneRecord(t); len(rec.Metadata) != 1 {
			t.Errorf("%s: %d entries kept", state, len(rec.Metadata))
		}
	}
}
