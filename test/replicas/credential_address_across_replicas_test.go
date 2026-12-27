package replicas

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCredentialAddressAcrossReplicas: the address of a provider changes through replica 0 while every replica holds the
// opened credential and the catalogue in its caches (lifetimes of 60 s, so only a notification explains a change that is
// in force sooner): each refuses the calls and nothing is sent to the new address. The credential replaced through
// replica 0 is served by every replica.
func TestCredentialAddressAcrossReplicas(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot("PANDOKOS_CACHE_CREDENTIAL_TTL=60s", "PANDOKOS_CACHE_CATALOG_TTL=60s", "PANDOKOS_CACHE_PRINCIPAL_TTL=60s")
	var received atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		received.Add(1)
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{}`))
	}))
	t.Cleanup(other.Close)
	tn := w.AddTenant("moved-provider")
	everywhere := func(what string, status int) {
		t.Helper()
		start := time.Now()
		for i := range Count {
			took, ok := inForce(w, i, tn, fakeprovider.ModelBasic, start, 20*time.Second, func(r Result) bool { return r.Status == status })
			if !ok {
				t.Errorf("%s: replica %d does not answer %d after %v", what, i, status, took)
			}
		}
	}
	everywhere("the credential is entered", http.StatusOK)
	w.CLI(0, w.Inst.PlatformKey, "endpoint", "update", "--base-url", other.URL, "--private", "openai", "default")
	everywhere("the address changed", http.StatusConflict)
	if n := received.Load(); n != 0 {
		t.Fatalf("the new address received %d requests", n)
	}
	w.CLI(0, tn.Admin, "credential", "replace", "--tenant", tn.ID, "--secret-file", testutil.WriteSecret(t, "replacement", "synthetic-replacement-value"), tn.CredentialID)
	everywhere("the credential is replaced", http.StatusOK)
	if received.Load() == 0 {
		t.Error("the new address received nothing after the replacement")
	}
}
