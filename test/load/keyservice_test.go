//go:build load

package load_test

// A key service that is far away: the data key of a tenant is unwrapped by it at the first call of the tenant and again
// when cache.data_key_ttl has ended. The double of the key service answers each request late.

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// The lifetimes of the caches in this experiment, short so that their end is soon.
const (
	dataKeyLifetime    = 20 * time.Second
	credentialLifetime = 5 * time.Second
)

func farKeyService(t *testing.T, x *experiment) {
	n, one := 200, 20
	delays := []time.Duration{0, 5 * time.Millisecond, 50 * time.Millisecond, 200 * time.Millisecond}
	if x.short {
		n, one, delays = 20, 5, []time.Duration{0, 50 * time.Millisecond}
	}
	service := transittest.New(t)
	files := vaulttest.Transit(t, service, vaulttest.TransitSetup{})
	w := x.world(t, worldOptions{noKeyFile: true, env: []string{
		"PANDOKOS_VAULT_KEK_PROVIDER=transit",
		"PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS=" + service.URL(),
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT=" + files.Mount,
		"PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME=" + files.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=" + files.Method,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE=" + files.TokenFile,
		"PANDOKOS_CACHE_DATA_KEY_TTL=" + dataKeyLifetime.String(),
		"PANDOKOS_CACHE_CREDENTIAL_TTL=" + credentialLifetime.String(),
	}})
	tenants := w.seed(t, n+1, vaulttest.TransitProvider(t, service, files))
	// The last one is called to make the catalogue ready and is not measured.
	warm, tenants := tenants[n], tenants[:n]
	header := []string{"Delay of the key service (ms)", "Calls", "Calls refused", "p50 (ms)", "p99 (ms)", "Highest (ms)", "Requests to unwrap", "Kinds of refusal"}
	for _, delay := range delays {
		ms := strconv.FormatInt(delay.Milliseconds(), 10)
		var c []drive.Caller
		cold := func() {
			service.Delay(delay)
			w.restart(t)
			w.awaitStatus(t, w.through(), warm.key)
			// A job of the worker unwraps data keys after a start, to move them. Its requests are not those of the calls.
			for before := -1; before != service.Count(transittest.OpUnwrap); time.Sleep(2 * time.Second) {
				before = service.Count(transittest.OpUnwrap)
			}
			c = seededCallers(chat("ready", false), tenants, w.through())
		}
		phase := func(name string, callers []drive.Caller, parallel int) {
			before := service.Count(transittest.OpUnwrap)
			r := burst(t, nil, callers, parallel)
			var kinds []string
			for k, v := range r.failures {
				kinds = append(kinds, k+": "+strconv.FormatInt(v, 10))
			}
			x.table(t, "calls", append([]string{"Phase"}, header...), []string{name, ms, strconv.Itoa(len(callers)), strconv.FormatInt(r.failed(), 10),
				msText(r.times.Quantile(0.5)), msText(r.times.Quantile(0.99)), msText(r.times.Max()),
				strconv.Itoa(service.Count(transittest.OpUnwrap) - before), strings.Join(kinds, "; ")})
		}
		cold()
		phase("first call of each tenant, one at a time", c[:one], 1)
		cold()
		phase("first call of every tenant, all at once", c, 0)
		phase("again, warm", c, 0)
		time.Sleep(dataKeyLifetime + 2*time.Second)
		phase("after the end of cache.data_key_ttl, all at once", c, 0)
	}
	service.Delay(0)
}
