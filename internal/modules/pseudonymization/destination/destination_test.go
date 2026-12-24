package destination_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/destination"
)

var listed = []string{"collector.internal", "10.1.2.3", "localhost"}

func TestCheck(t *testing.T) {
	for _, raw := range []string{"https://collector.example.com", "https://collector.example.com:4318/otlp",
		"http://collector.internal:4318", "https://Collector.Internal", "http://10.1.2.3:4318", "http://localhost:4318",
		"https://localhost.", "https://93.184.215.14", "https://[2606:4700::1111]", "https://collector.example.com.", "https://xn--bcher-kva.example.com",
		"https://4.example.com"} {
		if !destination.Allowed(raw, listed) {
			t.Errorf("%s is refused", raw)
		}
	}
	for _, raw := range []string{"http://collector.example.com", "https://10.9.9.9", "https://127.0.0.1", "https://[::1]",
		"https://169.254.169.254", "https://a.localhost", "https://a.localhost.", "https://a.localhost...", "https://127.0.0.1..", "https://127.1..",
		"https://\u24db" + "ocalhost", "https://localhost\u3002", "https://127\u30020\u30020\u30021",
		"https://b\u00fccher.example.com", "https://%E2%93%9Bocalhost", "https://.",
		"https://127.0.0.1.", "https://10.9.9.9.", "https://127.1", "https://2130706433", "https://0x7f000001",
		"https://0177.0.0.1", "https://127.0.0.0x1", "https://1.2.3.4.5", "https://127.1.",
		"https://a@collector.example.com", "https://collector.example.com/?k=v",
		"https://collector.example.com?", "https://collector.example.com/#f", "collector.example.com", ""} {
		if destination.Allowed(raw, listed) {
			t.Errorf("%s is taken", raw)
		}
	}
	for _, raw := range []string{"http://localhost:4318", "https://localhost.", "https://localhost..", "https://LocalHost.", "https://collector.internal.localhost."} {
		if destination.Allowed(raw, nil) {
			t.Errorf("%s with no list is taken", raw)
		}
	}
}

func TestTraces(t *testing.T) {
	for raw, want := range map[string]string{
		"https://c.example.com":                 "https://c.example.com/v1/traces",
		"https://c.example.com/":                "https://c.example.com/v1/traces",
		"https://c.example.com/otlp":            "https://c.example.com/otlp/v1/traces",
		"https://c.example.com/otlp/v1/traces":  "https://c.example.com/otlp/v1/traces",
		"https://c.example.com/otlp/v1/traces/": "https://c.example.com/otlp/v1/traces/",
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := destination.Traces(u).String(); got != want {
			t.Errorf("%s: %s, want %s", raw, got, want)
		}
	}
}

type named string

func (n named) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{Status: string(n)}, nil
}

// The class of the connection follows the list: only a listed host may reach a private address.
func TestTransport(t *testing.T) {
	rt := destination.Transport(func(private bool) http.RoundTripper {
		if private {
			return named("private")
		}
		return named("public")
	}, listed)
	for raw, want := range map[string]string{"http://COLLECTOR.internal:4318": "private", "https://collector.example.com": "public",
		"https://collector.internal.example.com": "public", "https://collector.internal.": "private"} {
		req, err := http.NewRequest(http.MethodPost, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := rt.RoundTrip(req) //nolint:bodyclose // the fake has no body
		if err != nil || resp.Status != want {
			t.Errorf("%s goes by the %v transport, want %s", raw, resp, want)
		}
	}
}
