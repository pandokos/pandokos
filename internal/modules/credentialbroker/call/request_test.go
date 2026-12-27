package call_test

// What reaches the external API (sprint 15.2, sections 5.1, 5.3 and 5.4): T-1715 to T-1718.

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

var nine = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PROPFIND", "REPORT"}

// The trailers of a caller's request, which come after a body without a length, do not reach the API.
func TestRequestTrailers(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	got := make(chan http.Header, 1)
	api.script(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		got <- r.Trailer
	})
	req := b.request(context.Background(), t, "POST", "/-/connections/crm", struct{ io.Reader }{strings.NewReader("x")})
	req.Trailer = http.Header{"X-Custom": {"v"}, "Cookie": {"session=synthetic"}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if trailer := <-got; resp.StatusCode != 200 || len(trailer) != 0 {
		t.Errorf("%d, the API got the trailers %v", resp.StatusCode, trailer)
	}
}

// T-1715: the nine methods arrive as sent, the others are refused; no upgrade and no interim answer is passed.
func TestMethods(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	for _, m := range nine {
		apiAnswer(t, m, b.do(t, m, "/-/connections/crm", ""), 200)
		if got := api.last(t).Method; got != m {
			t.Errorf("sent %s, the API got %s", m, got)
		}
	}
	before := api.count()
	for _, m := range []string{"CONNECT", "TRACE", "PROPPATCH", "MKCALENDAR", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK", "PURGE", "get", "report"} {
		a := b.raw(t, m, "/-/connections/crm/x")
		ownAnswer(t, m, a, 405, call.CodeInvalidRequest)
		var allowed []string
		for name := range strings.SplitSeq(a.Header.Get("Allow"), ",") {
			allowed = append(allowed, strings.TrimSpace(name))
		}
		slices.Sort(allowed)
		want := slices.Sorted(slices.Values(nine))
		if !slices.Equal(allowed, want) {
			t.Errorf("%s: Allow %v, want %v", m, allowed, want)
		}
	}
	if api.count() != before {
		t.Error("a refused method reached the API")
	}

	// An upgrade is not offered: the header is hop by hop.
	apiAnswer(t, "upgrade", b.do(t, "GET", "/-/connections/crm", "", http.Header{"Upgrade": {"websocket"}, "Connection": {"Upgrade"}}), 200)
	if h := api.last(t).Header; h.Get("Upgrade") != "" || strings.Contains(strings.ToLower(h.Get("Connection")), "upgrade") {
		t.Errorf("the API got %v", h)
	}

	api.script(func(w http.ResponseWriter, _ *http.Request) {
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nhello")
		_ = rw.Flush()
	})
	b.logs.Reset()
	ownAnswer(t, "101", b.get(t, ""), 502, call.CodeUpstreamUnreachable)
	if l := b.line(t); l["upstream_error"] != "protocol" {
		t.Errorf("101: the line %v", l)
	}

	api.script(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Link", "</style.css>; rel=preload")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		_, _ = io.WriteString(w, "final")
	})
	var interim atomic.Int64
	ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		Got1xxResponse: func(int, textproto.MIMEHeader) error { interim.Add(1); return nil },
	})
	a := b.send(t, b.request(ctx, t, "GET", "/-/connections/crm", nil))
	apiAnswer(t, "103", a, 200)
	if interim.Load() != 0 || string(a.Body) != "final" || a.Header.Get("Link") != "" {
		t.Errorf("103: %d interim answers, %v %q", interim.Load(), a.Header, a.Body)
	}
}

// T-1716: the caller's Pandokos credential, its cookies, its proxy credential and its copy of the connection's header
// never reach the API, whatever the scheme.
func TestInboundCredentials(t *testing.T) {
	t.Parallel()
	password := random("password")
	for name, c := range map[string]struct {
		scheme         connection.Scheme
		header, prefix string
	}{
		"api_key_header": {connection.Scheme{Type: connection.SchemeAPIKeyHeader, HeaderName: "x-api-key"}, "X-Api-Key", ""},
		"bearer":         {connection.Scheme{Type: connection.SchemeBearer}, "Authorization", "Bearer "},
		"basic":          {connection.Scheme{Type: connection.SchemeBasic, Username: "alice"}, "Authorization", "Basic "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := newAPI(t)
			b := newBroker(t, api)
			b.conns.set("crm", conn{resolved: b.resolved("crm", c.scheme, password)})
			want := c.prefix + password
			if c.prefix == "Basic " {
				want = c.prefix + base64.StdEncoding.EncodeToString([]byte("alice:"+password))
			}
			planted := random("planted")
			a := b.do(t, "POST", "/-/connections/crm/x", "body", http.Header{
				"Cookie": {"session=" + planted}, "Proxy-Authorization": {"Basic " + planted}, "X-Api-Key": {planted},
				"Proxy-Connection": {planted},
			})
			apiAnswer(t, name, a, 200)
			got := api.last(t)
			if v := got.Header[c.header]; !slices.Equal(v, []string{want}) {
				t.Errorf("%s is %q, want the connection's credential once", c.header, v)
			}
			for h, values := range got.Header {
				for _, v := range values {
					if strings.Contains(v, b.key) {
						t.Errorf("the Pandokos credential is in %s", h)
					}
					if strings.Contains(v, planted) && (h != "X-Api-Key" || c.header == h) {
						t.Errorf("%s of the caller reached the API", h)
					}
				}
			}
			if got.Header.Get("Cookie") != "" || got.Header.Get("Proxy-Authorization") != "" {
				t.Errorf("the API got %v", got.Header)
			}
		})
	}
}

// T-1717: the API sees the host of the base address and the request line as the caller wrote it after the
// connection; the caller's Host and forwarding headers do not arrive and no User-Agent is invented.
func TestHostAndRequestLine(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	for _, c := range []struct{ target, line string }{
		{"/-/connections/crm", "/base"},
		{"/-/connections/crm/", "/base/"},
		{"/-/connections/crm/group%2Fproject/items;v=2/?a=1&a=%2e%2e&b=+", "/base/group%2Fproject/items;v=2/?a=1&a=%2e%2e&b=+"},
		{"/-/connections/crm/a:b@c/%E2%82%AC?", "/base/a:b@c/%E2%82%AC?"},
		{"/-/connections/crm/!$&'()*+,;=[]-._~?x=../..", "/base/!$&'()*+,;=[]-._~?x=../.."},
	} {
		a := b.raw(t, "GET", c.target, "Host: evil.example.test", "X-Forwarded-Host: evil.example.test", "X-Forwarded-For: 10.0.0.1",
			"Forwarded: host=evil.example.test", "Via: 1.1 proxy", "X-Real-Ip: 10.0.0.1")
		apiAnswer(t, c.target, a, 200)
		got := api.last(t)
		if want := "GET " + c.line + " HTTP/1.1"; got.Line != want {
			t.Errorf("the request line is %q, want %q", got.Line, want)
		}
		if got.Host != api.base().Host {
			t.Errorf("Host %q, want %q", got.Host, api.base().Host)
		}
		for h := range got.Header {
			if h == "Forwarded" || h == "Via" || h == "X-Real-Ip" || strings.HasPrefix(h, "X-Forwarded-") || h == "User-Agent" {
				t.Errorf("%s: the API got %s %q", c.target, h, got.Header[h])
			}
		}
	}
}

// T-1718: a redirect is returned with its Location untouched and nothing follows it.
func TestRedirects(t *testing.T) {
	t.Parallel()
	api, elsewhere := newAPI(t), newAPI(t)
	b := newBroker(t, api)
	for _, status := range []int{301, 302, 303, 307, 308} {
		location := elsewhere.srv.URL + "/target/" + strconv.Itoa(status)
		api.reply(status, http.Header{"Location": {location}}, "moved")
		before := api.count()
		a := b.do(t, "POST", "/-/connections/crm/x", "body")
		apiAnswer(t, strconv.Itoa(status), a, status)
		if a.Header.Get("Location") != location || string(a.Body) != "moved" {
			t.Errorf("%d: %q %q", status, a.Header.Get("Location"), a.Body)
		}
		if api.count() != before+1 || elsewhere.count() != 0 {
			t.Errorf("%d: %d requests of the API and %d of the target", status, api.count()-before, elsewhere.count())
		}
	}
}
