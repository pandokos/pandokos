//go:build load

package load_test

// The experiments on the path of a request: what the harness costs, what Pandokos adds to a plain call, what limits
// add, many streams at once, and the levels of the organization.

import (
	"fmt"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// harness: direct calls to the mock alone, so that what the driver and the mock cost is known at every rate.
func harness(t *testing.T, x *experiment) {
	w := x.world(t, worldOptions{noProduct: true})
	for _, rate := range []float64{100, 500, 1000, 2000, 4000} {
		// The mock reads no key.
		w.measure(t, calls(rate, 10*time.Second), setup{variant: "direct", callers: same(callers(w.direct(), chat(text2KB, false), "none"))})
	}
}

// addedLatency: one tenant, 2 KB, no limit.
func addedLatency(t *testing.T, x *experiment) {
	w := x.world(t, worldOptions{})
	tenant := w.tenants.Add("plain")
	w.ready(t, tenant.Key)
	for _, rate := range []float64{100, 500, 1000, 2000} {
		body := chat(text2KB, false)
		w.measure(t, calls(rate, 30*time.Second),
			setup{variant: "direct", callers: same(callers(w.direct(), body, tenant.Key))},
			setup{variant: "through", callers: same(callers(w.through(), body, tenant.Key))})
	}
}

// Ceilings high enough that no call is refused.
const (
	manyRequests = 1_000_000_000
	manyTokens   = 1_000_000_000_000
	manyInFlight = 10_000
)

func createLimit(t *testing.T, w *world, keyFile string, command []string, metric string, value int, more ...string) {
	t.Helper()
	args := append(append([]string{}, command...), "create", "--metric", metric, "--limit", fmt.Sprint(value))
	w.cli(t, keyFile, append(args, more...)...)
}

// rates gives the tenant a rule of requests and one of tokens a minute.
func rates(t *testing.T, w *world, tn *fixture.Tenant) {
	t.Helper()
	createLimit(t, w, tn.Admin, []string{"limit"}, "requests_per_minute", manyRequests, "--tenant", tn.ID)
	createLimit(t, w, tn.Admin, []string{"limit"}, "tokens_per_minute", manyTokens, "--tenant", tn.ID)
}

// nine gives the tenant the nine limits of the guide of limits (section 17): requests in flight, requests and tokens a
// minute, for the tenant, its service account and its key.
func nine(t *testing.T, w *world, tn *fixture.Tenant) {
	t.Helper()
	for _, subject := range [][]string{nil, {"--subject", "service-account", "--service-account", tn.SA}, {"--subject", "key", "--key", tn.KeyID}} {
		more := append([]string{"--tenant", tn.ID}, subject...)
		createLimit(t, w, tn.Admin, []string{"limit"}, "concurrent_requests", manyInFlight, more...)
		createLimit(t, w, tn.Admin, []string{"limit"}, "requests_per_minute", manyRequests, more...)
		createLimit(t, w, tn.Admin, []string{"limit"}, "tokens_per_minute", manyTokens, more...)
	}
}

// limitsCost: 500 calls a second over 20 tenants, with rates in memory, the nine limits in memory, and the same in
// Valkey.
func limitsCost(t *testing.T, x *experiment) {
	for i, v := range []struct {
		name   string
		rules  func(*testing.T, *world, *fixture.Tenant)
		valkey bool
	}{{"rates, memory", rates, false}, {"nine limits, memory", nine, false}, {"nine limits, Valkey", nine, true}} {
		t.Run(v.name, func(t *testing.T) {
			var o worldOptions
			config := map[string]string{"limits.store.kind": "memory"}
			if v.valkey {
				store := valkeytest.New(t)
				o.env = store.Env(store.Addr())
				config["limits.store.kind"] = "valkey"
			}
			w := x.world(t, o)
			keys := make([]string, 20)
			for k := range keys {
				tn := w.tenants.Add(fmt.Sprintf("limited-%d", k))
				v.rules(t, w, tn)
				keys[k] = tn.Key
			}
			w.ready(t, keys...)
			body := chat(text2KB, false)
			setups := []setup{{variant: v.name, config: config, callers: same(callers(w.through(), body, keys...))}}
			if i == 0 {
				setups = append([]setup{{variant: "direct", callers: same(callers(w.direct(), body, keys...))}}, setups...)
			}
			w.measure(t, calls(500, 30*time.Second), setups...)
		})
	}
}

// manyStreams: up to 5,000 streams held at once, at 5 and at 20 events a second each. Pandokos is started again before
// each run through it, so that the growth of its memory is that of the streams.
func manyStreams(t *testing.T, x *experiment) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil || limit.Max < 11_000 {
		t.Fatalf("Pandokos takes two descriptors for a stream: the hard limit of open files is %d and 11,000 are needed (%v)", limit.Max, err)
	}
	ramp, plateau := 10*time.Second, time.Minute
	for _, pace := range []struct {
		events  int // a second
		streams []int
	}{{5, []int{1000, 2500, 5000}}, {20, []int{1000, 5000}}} {
		t.Run(fmt.Sprintf("%d a second", pace.events), func(t *testing.T) {
			period := time.Second / time.Duration(pace.events)
			w := x.world(t, worldOptions{mock: []string{"-first-event", firstEvent.String(), "-period", period.String(),
				"-events", fmt.Sprint(x.events(held(5000, ramp, plateau), period))}})
			tenant := w.tenants.Add("streams")
			w.ready(t, tenant.Key)
			body := chat(text2KB, true)
			for _, n := range pace.streams {
				w.measure(t, held(n, ramp, plateau),
					setup{variant: fmt.Sprintf("direct, %d events a second", pace.events), callers: same(callers(w.direct(), body, tenant.Key))},
					setup{variant: fmt.Sprintf("through, %d events a second", pace.events), before: func() { w.restart(t); w.ready(t, tenant.Key) },
						callers: func(int) []drive.Caller { return callers(w.through(), body, tenant.Key) }})
			}
		})
	}
}

// organizationLevel: 100 tenants of 10 organizations, with a ceiling of the platform on each organization, one of the
// organization on each tenant and a rule of the tenant, in Valkey; calls of the organizations' administration beside.
func organizationLevel(t *testing.T, x *experiment) {
	store := valkeytest.New(t)
	w := x.world(t, worldOptions{env: store.Env(store.Addr())})
	var keys []string
	var administration []drive.Caller
	for o := range 10 {
		var first *fixture.Tenant
		for n := range 10 {
			name := fmt.Sprintf("o%d-%d", o, n)
			var tn *fixture.Tenant
			if first == nil {
				tn = w.tenants.Add(name)
				first = tn
				createLimit(t, w, w.inst.PlatformKey, []string{"platform-limit"}, "requests_per_minute", manyRequests, "--organization", tn.Organization)
				createLimit(t, w, tn.OrgKey, []string{"organization", "limits"}, "requests_per_minute", manyRequests, "--organization", tn.Organization)
			} else {
				tn = w.tenants.AddIn(first, name)
			}
			createLimit(t, w, tn.Admin, []string{"limit"}, "requests_per_minute", manyRequests, "--tenant", tn.ID)
			keys = append(keys, tn.Key)
		}
		c := caller("http://"+w.proc.Admin+"/v1/organizations/"+first.Organization+"/tenants", fixture.ReadTrim(first.OrgKey), "")
		c.Method, c.Untimed = http.MethodGet, true
		administration = append(administration, c)
	}
	w.ready(t, keys...)
	body := chat(text2KB, false)
	config := map[string]string{"limits.store.kind": "valkey"}
	w.measure(t, calls(500, 30*time.Second),
		setup{variant: "direct", callers: same(callers(w.direct(), body, keys...))},
		setup{variant: "through, three levels", config: config, callers: same(callers(w.through(), body, keys...)),
			beside: &beside{variant: "administration beside", rate: 5, callers: administration}})
}
