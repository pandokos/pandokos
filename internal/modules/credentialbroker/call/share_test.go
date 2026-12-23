package call_test

// The share of a tenant in the places for brokered calls, and the refusal of a call that comes back (finding F-43).

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// TestTenantShare: a tenant whose slow calls hold its share is refused at once, while another tenant's calls are
// served; the bound of the instance still holds over all tenants, and an ended call gives both places back.
func TestTenantShare(t *testing.T) {
	t.Parallel()
	const share, total = 2, 3
	api := newAPI(t)
	held, release := make(chan struct{}, total), make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	defer free()
	api.script(func(_ http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/held") {
			held <- struct{}{}
			<-release
		}
	})
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent, o.MaxConcurrentPerTenant = total, share })
	neighbour, err := tenant.ParseID("0192f0f0-0000-7000-8000-0000000000b2")
	if err != nil {
		t.Fatal(err)
	}
	p, theirs := caller(), random("neighbour")
	p.TenantID, p.TenantName = neighbour, "tenant-b"
	b.auth.set(theirs, p)
	as := http.Header{"Authorization": {"Bearer " + theirs}}

	answers := make(chan answer, total)
	hold := func(h ...http.Header) {
		req := b.request(context.Background(), t, "GET", "/-/connections/crm/held", nil, h...)
		go func() {
			resp, err := client.Do(req)
			if err != nil {
				answers <- answer{Err: err}
				return
			}
			answers <- read(resp)
		}()
		await(t, held, "the held call")
	}
	for range share {
		hold()
	}
	records := len(b.rec.records())
	over := b.get(t, "")
	ownAnswer(t, "over the share", over, 503, call.CodeUnavailable)
	if over.Header.Get("Retry-After") != "1" {
		t.Errorf("Retry-After %q", over.Header.Get("Retry-After"))
	}
	if n := len(b.rec.records()); n != records {
		t.Errorf("the refused call has a record: %d, want %d", n, records)
	}
	lines := b.logs.Find(t, "brokered call")
	if l := lines[len(lines)-1]; l["refusal"] != "tenant_share" {
		t.Errorf("the line of the refusal: %v", l)
	}
	apiAnswer(t, "the neighbour", b.do(t, "GET", "/-/connections/crm", "", as), 200)

	// The last place of the instance is taken: the neighbour, under its own share, meets the bound of the instance.
	hold(as)
	ownAnswer(t, "over the instance", b.do(t, "GET", "/-/connections/crm", "", as), 503, call.CodeUnavailable)
	lines = b.logs.Find(t, "brokered call")
	if l := lines[len(lines)-1]; l["refusal"] != nil {
		t.Errorf("the line of a full instance: %v", l)
	}
	free()
	for range total {
		apiAnswer(t, "held", await(t, answers, "the held answers"), 200)
	}
	b.finished(t, total)
	for range 2 * total {
		apiAnswer(t, "after the release", b.get(t, ""), 200)
	}
}

// TestShareAboveTheInstance: a share larger than the places of the instance is those places.
func TestShareAboveTheInstance(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent, o.MaxConcurrentPerTenant = 1, 32 })
	for range 3 {
		apiAnswer(t, "one at a time", b.get(t, ""), 200)
	}
}

// TestCallThatComesBack: a connection whose address is itself is one call and one refusal, not a chain that takes
// every place; the mark is on what is sent, the caller cannot write its value, and a call that carries it is refused.
func TestCallThatComesBack(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent, o.MaxConcurrentPerTenant = 8, 8 })

	apiAnswer(t, "an ordinary call", b.do(t, "GET", "/-/connections/crm", "", http.Header{"X_Pandokos_Hop": {"7"}}), 200)
	got := api.last(t).Header
	if marks := got.Values(call.HeaderHop); len(marks) != 1 || marks[0] != "1" {
		t.Errorf("the external API got the marks %q", marks)
	}
	// An underscore is read as a hyphen by some servers, so the caller's other spelling must not pass either.
	for name, values := range got {
		if name != call.HeaderHop && strings.EqualFold(strings.ReplaceAll(name, "_", "-"), call.HeaderHop) {
			t.Errorf("the external API got %s %q", name, values)
		}
	}

	self, err := url.Parse(b.srv.URL + "/-/connections/crm")
	if err != nil {
		t.Fatal(err)
	}
	r := b.resolved("crm", connection.Scheme{Type: connection.SchemeBearer}, b.key) // its credential is a key of the tenant
	r.Base = self
	b.conns.set("crm", conn{resolved: r})
	before := len(b.rec.records())
	a := read(func() *http.Response {
		resp, err := client.Do(b.request(context.Background(), t, "GET", "/-/connections/crm", nil))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}())
	b.finished(t, 2) // the call and the one that came back
	if a.Status != 403 || a.problem(t)["code"] != call.CodeDestinationNotAllowed {
		t.Errorf("a connection to itself: %d %s", a.Status, a.Body)
	}
	if n := len(b.rec.records()) - before; n != 1 {
		t.Errorf("%d records, want the one of the first call", n)
	}

	resolves := b.conns.resolves()
	for _, mark := range []string{"1", ""} {
		ownAnswer(t, "a call with the mark", b.do(t, "GET", "/-/connections/crm", "", http.Header{call.HeaderHop: {mark}}), 403, call.CodeDestinationNotAllowed)
	}
	if b.conns.resolves() != resolves {
		t.Error("the connection of a refused call was read")
	}
	lines := b.logs.Find(t, "brokered call")
	if l := lines[len(lines)-1]; l["refusal"] != "loop" {
		t.Errorf("the line of the refusal: %v", l)
	}
}
