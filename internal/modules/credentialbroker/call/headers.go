package call

import (
	"net/http"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// HeaderList is a closed list of header names: exact names, in canonical form, and prefixes.
type HeaderList struct{ Names, Prefixes []string }

// RequestHeadersRemoved are the headers of the caller that are not forwarded; the connection's own header and what
// Connection names are removed too.
var RequestHeadersRemoved = HeaderList{
	Names: []string{"Authorization", "Cookie",
		"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Expect",
		"Forwarded", "Via", "X-Real-Ip",
		"Traceparent", "Tracestate", "Baggage",
		"Host", "Content-Length"},
	Prefixes: []string{"Proxy-", "X-Forwarded-", "X-Pandokos-"},
}

// ResponseHeadersRemoved are the headers of the answer that are not returned; what Connection names and every
// header that echoes the credential are removed too.
var ResponseHeadersRemoved = HeaderList{
	Names: []string{"Connection", "Keep-Alive", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
		"Set-Cookie", "Set-Cookie2", "Authentication-Info",
		"Alt-Svc"},
	Prefixes: []string{"Proxy-", "X-Pandokos-"},
}

// outgoing returns the header of the outgoing request.
func outgoing(http.Header, connection.Scheme, secret.Secret) http.Header { return nil }

// inject writes the credential and returns the value it wrote.
func inject(http.Header, connection.Scheme, secret.Secret) (injected string) { return "" }

// filterResponse removes what is not returned and reports how many headers it removed as echoes.
func filterResponse(http.Header, string, string) (echoes int) { return 0 }
