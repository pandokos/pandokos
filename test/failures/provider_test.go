//go:build failures

package failures

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/valkeytest"
)

// maxRequest is how long a forwarded call may take in this test.
const maxRequest = 3 * time.Second

// TestProviderFails: the provider is refused, silent before the headers, and cut in the middle of a stream.
// Each call ends with its answer, has one usage record, and leaves nothing reserved.
func TestProviderFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	proxy := valkeytest.NewProxy(t, hostOf(t, w.provider.URL()))
	w.cli(w.inst.PlatformKey, "endpoint", "update", "--base-url", "http://"+proxy.Addr(), "--private", "openai", "default")
	w.tenants.ReenterCredential(w.second)
	// One call in flight at a time: a slot that the failed call kept would refuse the next one.
	w.tenants.SetLimit(w.second, "concurrent_requests", 1)
	p := w.serve("PANDOKOS_LIMITS_REQUEST_BODY_READ_TIMEOUT=1s", "PANDOKOS_LIMITS_MAX_REQUEST_DURATION="+maxRequest.String())
	defer p.Stop(t)
	client := newClient()
	one := func() answer { return call(client, p, "slot", w.second.Key) }
	served := func(what string) {
		t.Helper()
		expect(t, what, one(), http.StatusOK, "", "", maxRequest)
	}
	served("before the failure")

	t.Run("refused", func(t *testing.T) {
		proxy.Set(valkeytest.Refuse)
		defer proxy.Set(valkeytest.Pass)
		before := len(w.provider.Requests())
		a := one()
		expect(t, "refused", a, http.StatusBadGateway, "upstream_unreachable", "", maxRequest)
		if l := w.ledgerOf(t, a.requestID); l.outcome != "upstream_error" || l.code != "upstream_unreachable" {
			t.Errorf("the record: outcome %q, code %q", l.outcome, l.code)
		}
		if n := len(w.provider.Requests()) - before; n != 0 {
			t.Errorf("the provider received %d calls", n)
		}
		proxy.Set(valkeytest.Pass)
		served("after the refusal")
	})

	t.Run("silent", func(t *testing.T) {
		proxy.Set(valkeytest.Stall)
		defer proxy.Set(valkeytest.Pass)
		before := len(w.provider.Requests())
		for range 2 { // the second finds the slot of the first free
			a := one()
			expect(t, "silent", a, http.StatusGatewayTimeout, "upstream_timeout", "", maxRequest+2*time.Second)
			if a.took < maxRequest {
				t.Errorf("the call ended after %v, before the bound of a request", a.took)
			}
			if l := w.ledgerOf(t, a.requestID); l.outcome != "timeout" || l.code != "upstream_timeout" {
				t.Errorf("the record: outcome %q, code %q", l.outcome, l.code)
			}
		}
		if n := len(w.provider.Requests()) - before; n != 0 {
			t.Errorf("the provider received %d calls while it was silent", n)
		}
		proxy.Set(valkeytest.Pass)
		served("after the silence")
	})

	t.Run("cut in a stream", func(t *testing.T) {
		w.provider.GateEachEvent()
		defer proxy.Set(valkeytest.Pass)
		start := time.Now()
		resp, err := request(p, client, w.second.Key, chatPath, chat("call", true))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		var got []byte
		buf := make([]byte, 4096)
		read := func(events int) {
			t.Helper()
			for strings.Count(string(got), "\n\n") < events {
				n, err := resp.Body.Read(buf)
				got = append(got, buf[:n]...)
				if err != nil {
					t.Fatalf("the stream ended after %d bytes: %v", len(got), err)
				}
			}
		}
		for events := 1; events <= 3; events++ {
			if events > 1 {
				w.provider.Advance()
			}
			read(events)
		}
		proxy.Set(valkeytest.Cut)
		rest, err := io.ReadAll(resp.Body)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("the end of the cut stream reads as %v, want one that is broken", err)
		}
		if len(rest) != 0 {
			t.Errorf("%d bytes after the cut", len(rest))
		}
		if took := time.Since(start); took > maxRequest {
			t.Errorf("the stream ended after %v", took)
		}
		l := w.ledgerOf(t, resp.Header.Get("X-Pandokos-Request-Id"))
		if l.outcome != "upstream_error" || l.upstream != http.StatusOK || l.code != "" {
			t.Errorf("the record: outcome %q, code %q, status of the provider %d", l.outcome, l.code, l.upstream)
		}
		// The provider had not said what it used when it was cut: the record holds the estimates.
		if l.outputSource != "estimated" || l.estimatedInput <= 0 || l.estimatedOutput <= 0 {
			t.Errorf("what was used: source %q, estimates %d and %d", l.outputSource, l.estimatedInput, l.estimatedOutput)
		}
		w.provider.Release()
		proxy.Set(valkeytest.Pass)
		served("after the cut")
	})

	requireLog(t, p, "request")
	for _, code := range []string{"upstream_unreachable", "upstream_timeout"} {
		if w.counter(p, "pandokos_gateway_requests_total", `pandokos_error_code="`+code+`"`) == 0 {
			t.Errorf("no request is counted with %s", code)
		}
	}
}
