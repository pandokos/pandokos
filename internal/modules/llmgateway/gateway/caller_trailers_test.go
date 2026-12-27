package gateway_test

import (
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/egress"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCallerTrailers: the trailers of a request, which a client sends after a body without a length, do not reach the
// provider, whichever protocol it speaks.
func TestCallerTrailers(t *testing.T) {
	t.Parallel()
	for proto, h2 := range map[string]bool{"HTTP/1.1": false, "HTTP/2.0": true} {
		t.Run(proto, func(t *testing.T) {
			t.Parallel()
			got := make(chan *http.Request, 1)
			up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body) // the trailers are read with the end of the body
				got <- r
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{}`))
			}))
			up.EnableHTTP2 = h2
			up.StartTLS()
			t.Cleanup(up.Close)
			pool := x509.NewCertPool()
			pool.AddCert(up.Certificate())
			base, err := url.Parse(up.URL)
			if err != nil {
				t.Fatal(err)
			}
			h := build(t, map[string]gateway.Target{"openai/fake-model": {Provider: "openai", Endpoint: "synthetic-endpoint", ModelID: "synthetic-model",
				Model: "fake-model", UpstreamModel: "fake-model", BaseURL: base, Private: true}},
				testutil.TestGuard(t, func(o *egress.Options) { o.RootCAs = pool }), nil)

			body := struct{ io.Reader }{strings.NewReader(`{"model":"fake-model","messages":[]}`)} // hides the length
			req, err := http.NewRequestWithContext(ctx5(t), http.MethodPost, h.srv.URL+route, body)
			if err != nil {
				t.Fatal(err)
			}
			req.Header = authed()
			req.Trailer = http.Header{"X-Custom": {"v"}, "X-Forwarded-For": {"203.0.113.7"}, "Cookie": {"session=synthetic"}, "Accept": {"text/plain"}}
			resp, err := h.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			r := <-got
			if r.Proto != proto {
				t.Fatalf("the provider was asked over %s", r.Proto)
			}
			if len(r.Trailer) != 0 || r.Header.Get("Trailer") != "" {
				t.Errorf("the provider got the trailers %v", r.Trailer)
			}
		})
	}
}
