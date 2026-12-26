//go:build load

package load_test

import (
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// brokeredCall: calls through one connection with a bearer credential, to the plain API of the mock. Each call writes
// its row before it is sent.
func brokeredCall(t *testing.T, x *experiment) {
	w := x.world(t, worldOptions{env: append(instance.BrokerEnv(), "PANDOKOS_CREDENTIAL_BROKER_CALL_MAX_CONCURRENT_PER_TENANT=128")})
	tn := w.tenants.Add("broker")
	sa := fixture.IDOf(t, w.cli(t, tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "connection-user", "adapter"))
	keyFile := filepath.Join(t.TempDir(), "adapter.key")
	w.cli(t, tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", sa, "--key-out", keyFile)
	key := fixture.ReadTrim(keyFile)
	w.cli(t, tn.Admin, "connection", "create", "--tenant", tn.ID, "--base-url", w.mockURL+"/api", "--private", "--scheme", "bearer",
		"--all-service-accounts", "external")
	w.cli(t, tn.Admin, "connection", "set-credential", "--tenant", tn.ID, "--secret-file", testutil.WriteSecret(t, "external", rand.Text()), "external")
	through := func() string { return "http://" + w.proc.Inference + "/-/connections/external" }
	// The connection is served once its row and its credential are read.
	w.awaitStatus(t, through(), key)
	config := map[string]string{"credential-broker.call.max_concurrent_per_tenant": "128"}
	body := `{"text":"` + text2KB + `"}`
	for _, rate := range []float64{100, 300} {
		w.measure(t, calls(rate, 30*time.Second),
			setup{variant: "direct", callers: same(callers(w.mockURL+"/api", body, key))},
			setup{variant: "through", config: config, callers: same(callers(through(), body, key))})
	}
}
