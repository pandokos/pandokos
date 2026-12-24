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
		"http://collector.internal:4318", "https://Collector.Internal", "http://10.1.2.3:4318", "http://localhost:4318"} {
		if !destination.Allowed(raw, listed) {
			t.Errorf("%s is refused", raw)
		}
	}
	for _, raw := range []string{"http://collector.example.com", "https://10.9.9.9", "https://127.0.0.1", "https://[::1]",
		"https://169.254.169.254", "https://a.localhost", "https://a@collector.example.com", "https://collector.example.com/?k=v",
		"https://collector.example.com?", "https://collector.example.com/#f", "collector.example.com", ""} {
		if destination.Allowed(raw, listed) {
			t.Errorf("%s is taken", raw)
		}
	}
	if destination.Allowed("http://localhost:4318", nil) {
		t.Error("localhost with no list is taken")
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
		"https://collector.internal.example.com": "public"} {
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
