package call_test

// What passes unchanged and how an answer says where it comes from (sprint 15.2, sections 5.4 and 5.6): T-1709,
// T-1710 and the part of T-1707 that needs a request.

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

func gzipped(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// T-1709: status, headers and body bytes of the API reach the caller as they are.
func TestTransparency(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	compressed := gzipped(t, `{"items":[1,2,3]}`)
	cases := []struct {
		name, method, body string
		send               http.Header
		status             int
		header             http.Header
		reply              string
	}{
		{name: "ok", method: "GET", status: 200, header: http.Header{"Content-Type": {"application/json"}, "X-Api-Request": {"u-1"}, "Set-Of": {"a", "b"}}, reply: `{"id":1}`},
		{name: "created", method: "POST", body: `{"name":"n"}`, status: 201, header: http.Header{"Location": {"https://api.example.test/v1/items/7"}, "Etag": {`"7"`}}, reply: `{"id":7}`},
		{name: "no content", method: "DELETE", status: 204},
		{name: "not modified", method: "GET", send: http.Header{"If-None-Match": {`"7"`}}, status: 304, header: http.Header{"Etag": {`"7"`}}},
		{name: "precondition failed", method: "PUT", send: http.Header{"If-Match": {`"6"`}}, body: "x", status: 412, reply: `{"error":"stale"}`},
		{name: "too many", method: "PATCH", body: "x", status: 429, header: http.Header{"Retry-After": {"30"}, "X-Ratelimit-Reset": {"9"}}, reply: "slow down"},
		{name: "not found", method: "GET", status: 404, header: http.Header{"Content-Type": {"text/html"}}, reply: "<h1>no such item</h1>"},
		{name: "server error", method: "GET", status: 500, header: http.Header{"Content-Type": {"application/problem+json"}}, reply: `{"title":"boom"}`},
		{name: "pages", method: "GET", status: 200, header: http.Header{"Link": {`<https://api.example.test/v1/items?page=2>; rel="next"`}}, reply: `{"next":"https://api.example.test/v1/items?page=2","items":[]}`},
		{name: "compressed", method: "GET", send: http.Header{"Accept-Encoding": {"gzip"}}, status: 200, header: http.Header{"Content-Encoding": {"gzip"}}, reply: compressed},
		{name: "head", method: "HEAD", status: 200, header: http.Header{"Content-Length": {"42"}, "Content-Type": {"application/json"}}},
		{name: "options", method: "OPTIONS", status: 200, header: http.Header{"Allow": {"GET, OPTIONS"}, "Access-Control-Allow-Origin": {"*"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			api.reply(c.status, c.header, c.reply)
			a := b.do(t, c.method, "/-/connections/crm/items", c.body, c.send)
			apiAnswer(t, c.name, a, c.status)
			if a.Err != nil {
				t.Fatalf("the body: %v", a.Err)
			}
			for name, want := range c.header {
				if got := a.Header[name]; !slices.Equal(got, want) {
					t.Errorf("%s is %q, want %q", name, got, want)
				}
			}
			want := c.reply
			if c.method == "HEAD" || c.status == 204 || c.status == 304 {
				want = ""
			}
			if string(a.Body) != want {
				t.Errorf("the body is %q, want %q", a.Body, want)
			}
			if c.header.Get("Content-Length") == "" && want != "" && a.Header.Get("Content-Length") != strconv.Itoa(len(want)) {
				t.Errorf("Content-Length %q, want %d as the API sent", a.Header.Get("Content-Length"), len(want))
			}
			got := api.last(t)
			if got.Method != c.method || string(got.Body) != c.body {
				t.Errorf("the API got %s %q, want %s %q", got.Method, got.Body, c.method, c.body)
			}
			for name, want := range c.send {
				if !slices.Equal(got.Header[name], want) {
					t.Errorf("the API got %s %q, want %q", name, got.Header[name], want)
				}
			}
		})
	}
}

// T-1707 (the lists are in headers_test.go): trailers are dropped, the headers of the list do not arrive and
// X-Pandokos-Request-Id is there once.
func TestResponseTrailersAndRequestID(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	api.script(func(w http.ResponseWriter, _ *http.Request) {
		h := w.Header()
		h.Set("Trailer", "X-Checksum")
		h.Set("Set-Cookie", "session=1")
		h.Set("Alt-Svc", `h3=":443"`)
		h.Set("X-Pandokos-Request-Id", "of-the-api")
		h.Set("X-Kept", "1")
		_, _ = io.WriteString(w, "body")
		http.NewResponseController(w).Flush()
		h.Set("X-Checksum", "abc")
		h.Set(http.TrailerPrefix+"X-Late", "late")
	})
	a := b.get(t, "")
	apiAnswer(t, "trailers", a, 200)
	if string(a.Body) != "body" || a.Err != nil {
		t.Errorf("the body %q %v", a.Body, a.Err)
	}
	if len(a.Trailer) != 0 || a.Header.Get("X-Checksum") != "" || a.Header.Get("Trailer") != "" {
		t.Errorf("trailers reached the caller: %v %v", a.Trailer, a.Header)
	}
	if a.Header.Get("Set-Cookie") != "" || a.Header.Get("Alt-Svc") != "" || a.Header.Get("X-Kept") != "1" {
		t.Errorf("headers %v", a.Header)
	}
	id := a.Header.Values(call.HeaderRequestID)
	if len(id) != 1 || len(id[0]) != 32 {
		t.Errorf("X-Pandokos-Request-Id is %q, want one of 32 hexadecimal digits", id)
	}
}

// T-1710: no answer of the API carries X-Pandokos-Error, every answer of Pandokos does, with the problem.
func TestOrigin(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	for _, status := range []int{200, 401, 403, 404, 500, 503} {
		api.reply(status, http.Header{call.HeaderError: {"forbidden"}, "X-Pandokos-Other": {"x"}}, "of the API")
		a := b.get(t, "")
		apiAnswer(t, strconv.Itoa(status), a, status)
		if a.Header.Get("X-Pandokos-Other") != "" || string(a.Body) != "of the API" {
			t.Errorf("%d: %v %q", status, a.Header, a.Body)
		}
	}
	b.conns.set("off", conn{err: call.ErrDisabled})
	before := api.count()
	for _, c := range []struct {
		name, method, target string
		status               int
		code                 string
	}{
		{"unknown connection", "GET", "/-/connections/absent/x", 404, call.CodeConnectionNotFound},
		{"not a connection", "GET", "/-/other", 404, call.CodeNotFound},
		{"a dot segment", "GET", "/-/connections/crm/%2e%2e", 400, call.CodeInvalidRequest},
		{"a method", "PROPPATCH", "/-/connections/crm", 405, call.CodeInvalidRequest},
		{"disabled", "POST", "/-/connections/off", 409, call.CodeConnectionDisabled},
		{"head", "HEAD", "/-/connections/absent", 404, call.CodeConnectionNotFound},
	} {
		a := b.raw(t, c.method, c.target)
		ownAnswer(t, c.name, a, c.status, c.code)
		id := a.Header.Get(call.HeaderRequestID)
		if len(id) != 32 || a.Header.Get("Cache-Control") != "no-store" || a.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: headers %v", c.name, a.Header)
		}
		if c.method == "HEAD" {
			if len(a.Body) != 0 {
				t.Errorf("%s: a body %q", c.name, a.Body)
			}
			continue
		}
		p := a.problem(t)
		if p["type"] != "urn:pandokos:problem:"+c.code || p["code"] != c.code || p["status"] != float64(c.status) || p["request_id"] != id {
			t.Errorf("%s: the problem %v", c.name, p)
		}
		if title, _ := p["title"].(string); title == "" {
			t.Errorf("%s: no title", c.name)
		}
	}
	if api.count() != before {
		t.Error("a refused request reached the API")
	}
}
