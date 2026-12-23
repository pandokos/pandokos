package egress

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// RecognizerOptions describe the one recognizer of an installation.
type RecognizerOptions struct {
	Roots         *x509.CertPool   // nil: the roots of the guard
	Certificate   *tls.Certificate // required for https
	LocalNetworks []netip.Prefix   // where http is accepted besides loopback
}

// Recognizer returns the transport of the recognizer: its own connection pool, no proxy, no redirect, TLS 1.2 or
// later, a forbidden address always refused, every check on the address that is dialled. An http connection goes
// only to a loopback address or inside one of the local networks; an https one to any address that is not
// forbidden, and only when there is a client certificate: without one, an https request is refused.
func (g *Guard) Recognizer(o RecognizerOptions) (http.RoundTripper, error) {
	roots := o.Roots
	if roots == nil {
		roots = g.rootCAs
	}
	t := g.transport(Options{ConnectTimeout: g.connect, RootCAs: roots}, g.privateControl, false)
	t.Proxy = nil
	t.MaxIdleConns = 32
	t.MaxIdleConnsPerHost = 32
	if o.Certificate != nil {
		t.TLSClientConfig.Certificates = []tls.Certificate{*o.Certificate}
	}
	networks := make([]netip.Prefix, len(o.LocalNetworks))
	for i, p := range o.LocalNetworks {
		networks[i] = p.Masked()
	}
	secure := &net.Dialer{Timeout: g.connect, KeepAlive: 30 * time.Second, Control: g.privateControl}
	plain := &net.Dialer{Timeout: g.connect, KeepAlive: 30 * time.Second, Control: g.localControl(networks)}
	// The transport keeps the connections of http and of https apart, so a connection dialled under one rule
	// never serves a request of the other scheme.
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if ctx.Value(localOnlyKey{}) != nil {
			return plain.DialContext(ctx, network, address)
		}
		return secure.DialContext(ctx, network, address)
	}
	g.track(t)
	return &recognizerTransport{
		guardedTransport: guardedTransport{g: g, tr: t, private: true},
		certified:        o.Certificate != nil,
	}, nil
}

// localOnlyKey marks, in the context of a request, a connection that may only go to loopback or to a local
// network.
type localOnlyKey struct{}

// localControl is the control hook of the http connections of the recognizer.
func (g *Guard) localControl(networks []netip.Prefix) func(string, string, syscall.RawConn) error {
	within := slices.Clone(networks)
	return func(network, address string, _ syscall.RawConn) error {
		a, err := g.dialled(network, address)
		if err != nil {
			return err
		}
		if u := a.Unmap(); u.IsLoopback() && g.classify(u.WithZone("")) != AddrForbidden {
			return nil
		}
		return g.checkWithin(a, within)
	}
}

// recognizerTransport adds, to the checks before a request, the rules of the two schemes.
type recognizerTransport struct {
	guardedTransport
	certified bool // there is a client certificate
}

// RoundTrip refuses https without a client certificate and marks an http request for the local rule.
func (t *recognizerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL != nil {
		switch req.URL.Scheme {
		case "https":
			if !t.certified {
				if req.Body != nil {
					_ = req.Body.Close()
				}
				return nil, t.g.blocked(BlockScheme, netip.Addr{})
			}
		case "http":
			req = req.WithContext(context.WithValue(req.Context(), localOnlyKey{}, true))
		}
	}
	return t.guardedTransport.RoundTrip(req)
}
