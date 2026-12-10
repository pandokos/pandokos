package testutil

import "net/http"

// FullDuplex wraps the handler of a test reverse proxy so that the proxy, not the HTTP/1 server, owns the
// request body.
//
// An httputil.ReverseProxy hands the incoming request body to its transport, whose write loop makes a last
// read of it after Content-Length, to check that nothing follows. That read can come after the upstream's
// response headers are back. Without full duplex the server closes the request body as soon as the proxy
// writes those headers to the client; the late read then fails, the transport closes the upstream
// connection while the proxy is still copying the response, and a streamed response reaches the client
// cut short (an intermittent "unexpected EOF"). Full duplex leaves the body open until the handler returns.
//
// Enabling it fails only on HTTP/2, which does not have this problem; the error is ignored.
func FullDuplex(h http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(rw).EnableFullDuplex()
		h.ServeHTTP(rw, r)
	})
}
