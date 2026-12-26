//go:build failures

package failures

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// The key service gets one second for each request.
const keyServiceTimeout = time.Second

// TestKeyServiceSilent: the key service accepts and never answers.
func TestKeyServiceSilent(t *testing.T) {
	t.Parallel()
	keyServiceAway(t, func(_ *transittest.Server, proxy *valkeytest.Proxy) (fail, repair func()) {
		return func() { proxy.Set(valkeytest.Stall) }, func() { proxy.Set(valkeytest.Pass) }
	})
}

// TestKeyServiceSealed: the key service answers that it is sealed.
func TestKeyServiceSealed(t *testing.T) {
	t.Parallel()
	keyServiceAway(t, func(s *transittest.Server, _ *valkeytest.Proxy) (fail, repair func()) {
		return s.Sealed, s.Clear
	})
}

// keyServiceAway: what is cached is served until its lifetime ends; then 503 within the timeout of a request to
// the service, nothing forwarded; readiness does not depend on it; recovery needs nothing.
func keyServiceAway(t *testing.T, failure func(*transittest.Server, *valkeytest.Proxy) (fail, repair func())) {
	t.Helper()
	service := transittest.New(t)
	files := vaulttest.Transit(t, service, vaulttest.TransitSetup{})
	proxy := valkeytest.NewProxy(t, hostOf(t, service.URL()))
	w := newWorld(t,
		"PANDOKOS_VAULT_KEK_PROVIDER=transit",
		"PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS=http://"+proxy.Addr(),
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT="+files.Mount,
		"PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME="+files.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD="+files.Method,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="+files.TokenFile,
		"PANDOKOS_VAULT_KEK_TRANSIT_REQUEST_TIMEOUT="+keyServiceTimeout.String(),
	)
	w.inst.Canaries.Add(files.Token)
	p := w.serve("PANDOKOS_CACHE_CREDENTIAL_TTL=2s", "PANDOKOS_CACHE_DATA_KEY_TTL=3s")
	defer p.Stop(t)
	client := newClient()
	before := len(w.provider.Requests())
	var served []string
	one := func(key string) answer {
		a := call(client, p, "plain", key)
		if a.status == http.StatusOK {
			served = append(served, a.requestID)
		}
		return a
	}
	const bound = keyServiceTimeout + 2*time.Second
	expect(t, "before the failure", one(w.first.Key), http.StatusOK, "", "", bound)

	fail, repair := failure(service, proxy)
	fail()
	defer repair()
	expect(t, "cached", one(w.first.Key), http.StatusOK, "", "", bound)
	// Longer than the two lifetimes: nothing of the tenant is cached, and nothing was ever of the other.
	time.Sleep(3500 * time.Millisecond)
	expect(t, "nothing cached", one(w.first.Key), http.StatusServiceUnavailable, "unavailable", "5", bound)
	expect(t, "never cached", one(w.second.Key), http.StatusServiceUnavailable, "unavailable", "5", bound)
	testutil.Eventually(t, 30*time.Second, "the gauge of the provider to read 0", func() bool {
		expect(t, "while the service is away", one(w.first.Key), http.StatusServiceUnavailable, "unavailable", "5", bound)
		return w.counter(p, "pandokos_vault_provider_up") == 0
	})
	if code, _ := w.health(p, "/readyz"); code != http.StatusOK {
		t.Errorf("/readyz %d: the key service is not part of readiness", code)
	}
	requireLog(t, p, "credential cannot be opened")
	if !logged(p, `"msg":"credential cannot be opened"`, `"cause":"kek_provider_unavailable"`) {
		t.Error("the line of the credential does not give the cause kek_provider_unavailable")
	}
	requireLog(t, p, "key provider unavailable")

	repair()
	testutil.Eventually(t, 30*time.Second, "a call served after the failure", func() bool { return one(w.first.Key).status == http.StatusOK })
	requireLog(t, p, "key provider recovered")
	w.forwardedAsServed(t, before, served)
}
