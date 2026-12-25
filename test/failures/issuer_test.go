//go:build failures

package failures

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestIdentityProviderSilent: the identity provider accepts and never answers. A process that has the keys of
// the issuer verifies its tokens; a process started meanwhile answers 503, never 401, forwards nothing, and
// serves virtual keys as ever.
func TestIdentityProviderSilent(t *testing.T) {
	t.Parallel()
	const audience = "pandokos-failures"
	idp := fakeidp.Start(t, fakeidp.Options{})
	env := []string{"PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost", "PANDOKOS_UPSTREAM_TLS_CA_FILE=" + idp.CAFile(),
		"PANDOKOS_TOKENS_JWKS_MIN_REFETCH_INTERVAL=1s", "PANDOKOS_TOKENS_JWKS_FETCH_TIMEOUT=2s"}
	w := newWorld(t, env...)
	issuer := fixture.IDOf(t, w.cli(w.first.OrgKey, "organization-issuer", "create", "--organization", w.first.Organization,
		"--name", "idp", "--issuer", idp.Issuer(), "--audience", audience))
	w.cli(w.first.Admin, "subject-mapping", "create", "--tenant", w.first.ID, "--issuer", issuer, "--subject", "workload",
		"--service-account", w.first.SA)
	warm := w.serve()
	defer warm.Stop(t)
	token := idp.Sign("ES256", idp.Standard("workload", audience, 10*time.Minute))
	w.inst.Canaries.Add(token)
	client := newClient()
	before := len(w.provider.Requests())
	var served []string
	ok := func(what string, a answer) {
		t.Helper()
		expect(t, what, a, http.StatusOK, "", "", 5*time.Second)
		if a.status == http.StatusOK {
			served = append(served, a.requestID)
		}
	}
	ok("before the failure", call(client, warm, "token", token))

	idp.SetFault(fakeidp.Delay(time.Hour))
	defer idp.SetFault(fakeidp.Fault{})
	ok("keys cached", call(client, warm, "token", token))
	cold := w.start(t)
	defer cold.Stop(t)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// The fetch of the keys has 2 s; no call waits for more than one.
			expect(t, "a process without the keys", call(client, cold, "token", token), http.StatusServiceUnavailable,
				"unavailable", "5", 6*time.Second)
		}()
	}
	wg.Wait()
	ok("a virtual key, in the process without the keys", call(client, cold, "key", w.first.Key))
	ok("a virtual key, in the process with them", call(client, warm, "key", w.first.Key))
	testutil.Eventually(t, 30*time.Second, "the log of the failed fetch", func() bool {
		return logged(cold, `"msg":"issuer keys not fetched"`) || logged(cold, `"msg":"issuer metadata not fetched"`)
	})
	if n := w.counter(cold, "pandokos_jwks_fetches_total"); n == 0 {
		t.Error("no fetch of keys is counted")
	}
	w.forwardedAsServed(t, before, served)

	idp.SetFault(fakeidp.Fault{})
	testutil.Eventually(t, 30*time.Second, "a token served after the failure", func() bool {
		a := call(client, cold, "token", token)
		if a.status == http.StatusOK {
			served = append(served, a.requestID)
		}
		return a.status == http.StatusOK
	})
	w.forwardedAsServed(t, before, served)
}
