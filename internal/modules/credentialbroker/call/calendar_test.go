package call_test

// The two methods by which a CalDAV calendar is read (RFC 4918, RFC 3253, RFC 4791): PROPFIND and REPORT.

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

var calendarBodies = map[string]string{
	"PROPFIND": `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:"><d:prop><d:displayname/><d:resourcetype/></d:prop></d:propfind>`,
	"REPORT": `<?xml version="1.0" encoding="utf-8"?>
<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><c:calendar-data/></d:prop><c:filter>
<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:time-range start="20260101T000000Z" end="20260201T000000Z"/></c:comp-filter></c:comp-filter>
</c:filter></c:calendar-query>`,
}

const multiStatus = `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:"><d:response><d:href>/calendars/à/</d:href><d:status>HTTP/1.1 200 OK</d:status></d:response></d:multistatus>`

// A request with an XML body and Depth arrives as sent with the credential of the connection, 207 comes back as the
// API sent it, and the record, the line, the spans and the observation name the method.
func TestCalendarMethods(t *testing.T) {
	t.Parallel()
	for method, body := range calendarBodies {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			api := newAPI(t)
			b := newBroker(t, api)
			reply := http.Header{"Content-Type": {"application/xml; charset=utf-8"}, "Dav": {"1, calendar-access"}, "Etag": {`"7"`}}
			api.reply(http.StatusMultiStatus, reply, multiStatus)
			send := http.Header{"Depth": {"1"}, "Content-Type": {"application/xml; charset=utf-8"}, "Prefer": {"return=minimal"}}
			a := b.do(t, method, "/-/connections/crm/calendars/%C3%A0/", body, send)

			apiAnswer(t, method, a, http.StatusMultiStatus)
			if a.Err != nil || string(a.Body) != multiStatus {
				t.Errorf("the answer is %q %v, want %q", a.Body, a.Err, multiStatus)
			}
			for name, want := range reply {
				if !slices.Equal(a.Header[name], want) {
					t.Errorf("%s is %q, want %q", name, a.Header[name], want)
				}
			}
			if api.count() != 1 {
				t.Fatalf("the API received %d requests, want 1", api.count())
			}
			got := api.last(t)
			if want := method + " /base/calendars/%C3%A0/ HTTP/1.1"; got.Line != want || string(got.Body) != body {
				t.Errorf("the API got %q %q, want %q %q", got.Line, got.Body, want, body)
			}
			for name, want := range send {
				if !slices.Equal(got.Header[name], want) {
					t.Errorf("the API got %s %q, want %q", name, got.Header[name], want)
				}
			}
			if v := got.Header["Authorization"]; !slices.Equal(v, []string{"Bearer " + b.secret}) {
				t.Error("the API did not get the credential of the connection once")
			}

			if r := b.rec.records(); len(r) != 1 || r[0].Method != method || r[0].RequestID != a.Header.Get(call.HeaderRequestID) {
				t.Errorf("the records %+v, want one of %s", r, method)
			}
			if l := b.line(t); l["method"] != method || l["outcome"] != "ok" || l["upstream_status"] != float64(http.StatusMultiStatus) {
				t.Errorf("the line %v", l)
			}
			if o, _ := b.metrics.snapshot(); len(o) != 1 || o[0].Method != method || o[0].UpstreamStatus != http.StatusMultiStatus {
				t.Errorf("the observations %+v", o)
			}
			spans := b.spans.Ended()
			if len(spans) != 2 {
				t.Fatalf("%d spans, want 2", len(spans))
			}
			for _, s := range spans {
				if !slices.Contains(s.Attributes(), attribute.String("http.request.method", method)) {
					t.Errorf("the span %s has %v", s.Name(), s.Attributes())
				}
			}
		})
	}
}

// Neither method is sent twice when the API closes a connection that was used before, with a body or without one.
func TestCalendarMethodsNoRetry(t *testing.T) {
	t.Parallel()
	for method, body := range calendarBodies {
		for what, sent := range map[string]string{"with a body": body, "without a body": ""} {
			t.Run(method+" "+what, func(t *testing.T) {
				t.Parallel()
				api := newAPI(t)
				b := newBroker(t, api)
				apiAnswer(t, "warm", b.get(t, ""), 200)
				api.script(func(w http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
						_ = c.Close()
					}
				})
				before := api.count()
				ownAnswer(t, "closed", b.do(t, method, "/-/connections/crm", sent), 502, call.CodeUpstreamUnreachable)
				if n := api.count() - before; n != 1 {
					t.Errorf("the API received %d requests, want 1", n)
				}
			})
		}
	}
}

// A redirect of either method is returned, not followed.
func TestCalendarMethodsRedirects(t *testing.T) {
	t.Parallel()
	api, elsewhere := newAPI(t), newAPI(t)
	b := newBroker(t, api)
	for method, body := range calendarBodies {
		for _, status := range []int{301, 302, 303, 307, 308} {
			what := method + " " + strconv.Itoa(status)
			location := elsewhere.srv.URL + "/principals/"
			api.reply(status, http.Header{"Location": {location}}, "moved")
			before := api.count()
			a := b.do(t, method, "/-/connections/crm/.well-known/caldav", body)
			apiAnswer(t, what, a, status)
			if a.Header.Get("Location") != location || string(a.Body) != "moved" {
				t.Errorf("%s: %q %q", what, a.Header.Get("Location"), a.Body)
			}
			if api.count() != before+1 || elsewhere.count() != 0 {
				t.Errorf("%s: %d requests of the API and %d of the target", what, api.count()-before, elsewhere.count())
			}
		}
	}
}
