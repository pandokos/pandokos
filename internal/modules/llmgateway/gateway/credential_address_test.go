package gateway_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCredentialOfAnotherAddress: a call whose credential was entered for another address than the endpoint has is
// refused before anything is sent, in the form of each family, with a message that says why; the reservation is
// released, the record has the code and the request line the reason. The same address is served.
func TestCredentialOfAnotherAddress(t *testing.T) {
	t.Parallel()
	const base = "https://provider.example.test"
	for _, f := range limFamilies() {
		for name, c := range map[string]struct {
			entered gateway.Address
			served  bool
		}{
			"the same address":                       {gateway.Address{BaseURL: base, Private: true}, true},
			"another base URL":                       {gateway.Address{BaseURL: base + "/v1", Private: true}, false},
			"the same base URL, not private":         {gateway.Address{BaseURL: base}, false},
			"entered while there was no endpoint":    {gateway.Address{}, false},
			"a pinned credential of another address": {gateway.Address{BaseURL: "https://other.example.test", Private: true}, false},
		} {
			t.Run(f.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				lim := testutil.NewStaticLimits()
				h := f.newH(t, func(o *gateway.Options) { o.Limits = lim })
				h.creds.Address, h.creds.Pinned = c.entered, strings.HasPrefix(name, "a pinned")
				for k, target := range h.targets {
					target.Address = gateway.Address{BaseURL: base, Private: true}
					h.targets[k] = target
				}
				got := f.send(t, h, f.body("fake-basic", false))
				if c.served {
					if got.status != http.StatusOK || len(h.up.Requests()) != 1 {
						t.Fatalf("status %d, %d requests at the provider: %s", got.status, len(h.up.Requests()), got.body)
					}
					return
				}
				if got.status != http.StatusConflict || got.header.Get(family.HeaderError) != "no_credential" || !strings.Contains(string(got.body), family.MessageOtherAddress) {
					t.Errorf("status %d %v: %s", got.status, got.header, got.body)
				}
				if strings.Contains(string(got.body), "example.test") {
					t.Errorf("the answer has an address: %s", got.body)
				}
				if n := len(h.up.Requests()); n != 0 {
					t.Errorf("the provider received %d requests", n)
				}
				if len(lim.Of("release")) != 1 || len(lim.Of("settle")) != 0 {
					t.Errorf("the reservation: %+v", lim.Calls())
				}
				if r := h.oneRecord(t); r.Outcome != usage.OutcomeRejectedPolicy || r.ErrorCode != "no_credential" {
					t.Errorf("record %q %q", r.Outcome, r.ErrorCode)
				}
				line := h.lastRequestLine(t)
				if line["credential_reason"] != "other_address" || line["error_code"] != "no_credential" {
					t.Errorf("the request line is %v", line)
				}
				if strings.Contains(h.logs.String(), "example.test") {
					t.Error("the log has an address")
				}
			})
		}
	}
}
