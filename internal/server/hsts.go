package server

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// strictTransportSecurity tells a browser, on every answer of next, to reach the host of the request over TLS only
// for maxAge. It is for a listener that ends TLS itself. The header speaks for that host alone: no subdomains and no
// preload. A local name or an address does not get it, because a browser would then refuse every other plain HTTP
// service on that name.
func strictTransportSecurity(maxAge time.Duration, next http.Handler) http.Handler {
	value := "max-age=" + strconv.FormatInt(int64(maxAge/time.Second), 10)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localOrAddress(r.Host) {
			w.Header().Set("Strict-Transport-Security", value)
		}
		next.ServeHTTP(w, r)
	})
}

// localOrAddress reports whether the Host of a request is an address literal, localhost or a name under .localhost.
func localOrAddress(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	_, err = netip.ParseAddr(host)
	return err == nil
}
