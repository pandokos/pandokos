package server

import (
	"context"
	"crypto/tls"
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/test/fakeprovider"
)

// statusByPath answers the administration paths of the test with the status their name says.
var statusByPath = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/ok":
		w.WriteHeader(http.StatusOK)
	case "/unauthenticated":
		w.WriteHeader(http.StatusUnauthorized)
	default:
		http.NotFound(w, r)
	}
})

func hstsOf(t *testing.T, client *http.Client, base, path, host string) (int, []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header.Values("Strict-Transport-Security")
}

func startWithAdminTLS(t *testing.T, adminTLS bool, maxAge time.Duration) (*Server, *http.Client) {
	t.Helper()
	cert, pool := tlsFor(t)
	srv, _, _, _, _, _ := startServerOpts(t, func(c *config.Config) {
		c.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
		if adminTLS {
			c.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
		}
		c.Listeners.Admin.TLS.HSTSMaxAge = config.Duration(maxAge)
	}, func(o *Options, _ *fakeprovider.Server) { o.Admin = statusByPath })
	// The certificate is for localhost and the address; the requests carry another Host.
	client := tlsClient(pool, func(c *tls.Config) { c.ServerName = "localhost" })
	return srv, client
}

func TestHSTSOnTheAdministrationListener(t *testing.T) {
	for _, c := range []struct {
		name   string
		maxAge time.Duration
		want   string
	}{
		{"one year", 8760 * time.Hour, "max-age=31536000"},
		{"the key", 90 * time.Second, "max-age=90"},
		{"zero forgets the host", 0, "max-age=0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, client := startWithAdminTLS(t, true, c.maxAge)
			base := "https://" + srv.AdminAddr().String()
			for path, status := range map[string]int{"/ok": 200, "/unauthenticated": 401, "/missing": 404, "/healthz": 200} {
				got, h := hstsOf(t, client, base, path, "pandokos.example:8443")
				if got != status || len(h) != 1 || h[0] != c.want {
					t.Errorf("%s: status %d, header %q, want %d and %q", path, got, h, status, c.want)
				}
			}
		})
	}
}

func TestHSTSIsNotSent(t *testing.T) {
	t.Run("to a local name or an address", func(t *testing.T) {
		srv, client := startWithAdminTLS(t, true, time.Hour)
		base := "https://" + srv.AdminAddr().String()
		for _, host := range []string{
			"localhost", "LOCALHOST:8081", "localhost.", "console.localhost", "console.Localhost:8081",
			"127.0.0.1", "127.0.0.1:8081", "10.1.2.3", "[::1]", "[::1]:8081", "[2001:db8::7]:443",
		} {
			if _, h := hstsOf(t, client, base, "/ok", host); len(h) != 0 {
				t.Errorf("Host %s: header %q", host, h)
			}
		}
		for _, host := range []string{"pandokos.example", "notlocalhost", "localhost.example"} {
			if _, h := hstsOf(t, client, base, "/ok", host); len(h) != 1 {
				t.Errorf("Host %s: header %q, want one", host, h)
			}
		}
	})
	t.Run("on the inference listener", func(t *testing.T) {
		srv, client := startWithAdminTLS(t, true, time.Hour)
		base := "https://" + srv.InferenceAddr().String()
		for _, path := range []string{"/healthz", "/v1/me"} {
			if _, h := hstsOf(t, client, base, path, "pandokos.example"); len(h) != 0 {
				t.Errorf("%s: header %q", path, h)
			}
		}
	})
	t.Run("in clear text", func(t *testing.T) {
		srv, client := startWithAdminTLS(t, false, time.Hour)
		base := "http://" + srv.AdminAddr().String()
		if _, h := hstsOf(t, client, base, "/ok", "pandokos.example"); len(h) != 0 {
			t.Errorf("header %q", h)
		}
	})
}
