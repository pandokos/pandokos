package topology

import (
	"crypto/tls"
	"net"
	"net/http"
	"sync"
	"time"
)

// NewSchemeClient returns an HTTP client for a process whose inference listener has TLS: it speaks https
// with the TLS configuration to a host that answers TLS, and plain http to the others (the administration
// and health listeners of such a process). It decides once per host.
func NewSchemeClient(cfg *tls.Config) *http.Client {
	return &http.Client{Timeout: 20 * time.Second, Transport: &schemeClient{scheme: map[string]string{},
		tlsT: &http.Transport{TLSClientConfig: cfg}, plainT: &http.Transport{}}}
}

// schemeClient is the transport of NewSchemeClient.
type schemeClient struct {
	tlsT, plainT *http.Transport
	mu           sync.Mutex
	scheme       map[string]string
}

func (c *schemeClient) RoundTrip(r *http.Request) (*http.Response, error) {
	c.mu.Lock()
	sc, ok := c.scheme[r.URL.Host]
	c.mu.Unlock()
	if !ok {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", r.URL.Host, c.tlsT.TLSClientConfig)
		sc = "http"
		if err == nil {
			_ = conn.Close()
			sc = "https"
		}
		c.mu.Lock()
		c.scheme[r.URL.Host] = sc
		c.mu.Unlock()
	}
	r = r.Clone(r.Context())
	r.URL.Scheme = sc
	if sc == "https" {
		return c.tlsT.RoundTrip(r)
	}
	return c.plainT.RoundTrip(r)
}
