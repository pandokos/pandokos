package call_test

// The steps of a call and what each refuses (sprint 15.2, sections 5.2 and 5.5): T-1711 to T-1714, T-1727 and
// T-1728.

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

// without returns the body of a problem with its request ID replaced, so that two answers can be compared.
func without(a answer) string {
	return strings.ReplaceAll(string(a.Body), a.Header.Get(call.HeaderRequestID), "-")
}

// T-1711: the caller's credential is Authorization: Bearer and nowhere else.
func TestAuthentication(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	var bodies []string
	for name, header := range map[string]http.Header{
		"no header":            {},
		"basic":                {"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte("u:"+b.key))}},
		"no value":             {"Authorization": {"Bearer"}},
		"a blank value":        {"Authorization": {"Bearer  "}},
		"no scheme":            {"Authorization": {b.key}},
		"an unknown value":     {"Authorization": {"Bearer " + random("other")}},
		"only in X-Api-Key":    {"X-Api-Key": {b.key}},
		"only in a cookie":     {"Cookie": {"key=" + b.key}},
		"only in Proxy header": {"Proxy-Authorization": {"Bearer " + b.key}},
	} {
		req, err := http.NewRequestWithContext(context.Background(), "GET", b.srv.URL+"/-/connections/crm", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = header
		a := b.send(t, req)
		ownAnswer(t, name, a, 401, call.CodeUnauthenticated)
		if a.Header.Get("Www-Authenticate") != "Bearer" {
			t.Errorf("%s: WWW-Authenticate %q", name, a.Header.Get("Www-Authenticate"))
		}
		bodies = append(bodies, without(a))
	}
	for _, body := range bodies {
		if body != bodies[0] {
			t.Errorf("two refusals differ: %q and %q", bodies[0], body)
		}
	}
	lines := b.logs.Find(t, "authentication failed")
	if len(lines) != len(bodies) {
		t.Errorf("%d lines of authentication failed, want %d", len(lines), len(bodies))
	}
	for _, l := range lines {
		if l["listener"] != "inference" || l["reason"] == "" || l["request_id"] == "" {
			t.Errorf("the line %v", l)
		}
		for _, k := range []string{"key_id", "tenant_id", "subject"} {
			if _, ok := l[k]; ok {
				t.Errorf("the line names %s", k)
			}
		}
	}
	// The unknown value names a tenant, so it is audited.
	b.failures.mu.Lock()
	got := append([]call.AuthFailure(nil), b.failures.got...)
	b.failures.mu.Unlock()
	if len(got) != 1 || got[0].Reason != "unknown_key" || got[0].TenantID != tenantA.String() || len(got[0].RequestID) != 32 {
		t.Errorf("the failure recorder got %+v", got)
	}

	b.auth.mu.Lock()
	b.auth.err = fmt.Errorf("test: %w", authz.ErrUnavailable)
	b.auth.mu.Unlock()
	a := b.get(t, "")
	ownAnswer(t, "cannot be verified", a, 503, call.CodeUnavailable)
	if a.Header.Get("Retry-After") != "5" {
		t.Errorf("Retry-After %q", a.Header.Get("Retry-After"))
	}
	if api.count() != 0 || b.conns.resolves() != 0 || len(b.rec.records()) != 0 {
		t.Errorf("%d requests of the API, %d resolves, %d records", api.count(), b.conns.resolves(), len(b.rec.records()))
	}
}

// T-1712: a request wrong in two ways gets the refusal of the earlier step.
func TestOrderOfSteps(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	held, release := make(chan struct{}, 1), make(chan struct{})
	api.script(func(_ http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/held") {
			held <- struct{}{}
			<-release
		}
	})
	b := newBroker(t, api, func(o *call.Options) { o.MaxConcurrent, o.MaxRequestBodyBytes = 1, 4 })
	defer close(release)
	powerless, noKey := random("powerless"), random("nobody")
	p := caller()
	p.Roles = nil
	b.auth.set(powerless, p)
	b.conns.set("off", conn{err: call.ErrDisabled})
	as := func(key string) http.Header { return http.Header{"Authorization": {"Bearer " + key}} }

	// 2 before 3: an unknown caller learns nothing, not even whether the method is accepted.
	ownAnswer(t, "authentication before the method", b.do(t, "PROPPATCH", "/-/connections/crm/%2e%2e", "", as(noKey)), 401, call.CodeUnauthenticated)
	// The method before the target.
	ownAnswer(t, "the method before the path", b.raw(t, "TRACE", "/-/connections/crm/%2e%2e"), 405, call.CodeInvalidRequest)
	// 3 before 4.
	ownAnswer(t, "the request before the permission", b.do(t, "GET", "/-/connections/crm/%2e%2e", "", as(powerless)), 400, call.CodeInvalidRequest)

	// Hold the one slot.
	first := make(chan answer, 1)
	go func() {
		resp, err := client.Do(b.request(context.Background(), t, "GET", "/-/connections/crm/held", nil))
		if err != nil {
			first <- answer{Err: err}
			return
		}
		first <- read(resp)
	}()
	await(t, held, "the held call")
	// 4 before 5.
	ownAnswer(t, "the permission before the room", b.do(t, "GET", "/-/connections/crm", "", as(powerless)), 403, call.CodeForbidden)
	// 5 before 6.
	before := b.conns.resolves()
	ownAnswer(t, "the room before the connection", b.do(t, "GET", "/-/connections/absent", ""), 503, call.CodeUnavailable)
	if b.conns.resolves() != before {
		t.Error("the connection was read without a slot")
	}
	release <- struct{}{}
	await(t, first, "the held answer")
	b.finished(t, 1)

	// 6 before 7.
	b.rec.set(errStore, nil)
	ownAnswer(t, "the connection before the record", b.do(t, "GET", "/-/connections/off", ""), 409, call.CodeConnectionDisabled)
	// 7 before 8.
	ownAnswer(t, "the record before the body", b.do(t, "POST", "/-/connections/crm", "more than four"), 503, call.CodeUnavailable)
}

// T-1713: a principal without the permission is refused before any connection is looked at.
func TestPermission(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	for name, c := range map[string]struct {
		mutate func(*authz.Principal)
		code   string
	}{
		"no role":               {func(p *authz.Principal) { p.Roles = nil }, call.CodeForbidden},
		"scopes leave it out":   {func(p *authz.Principal) { p.Scopes = []string{"model:invoke"} }, call.CodeForbidden},
		"a suspended tenant":    {func(p *authz.Principal) { p.TenantState = "suspended" }, call.CodeTenantSuspended},
		"a tenant being erased": {func(p *authz.Principal) { p.TenantState = "deleting" }, call.CodeTenantSuspended},
	} {
		p := caller()
		c.mutate(&p)
		key := random("caller")
		b.auth.set(key, p)
		for _, target := range []string{"/-/connections/crm", "/-/connections/absent"} {
			ownAnswer(t, name+" "+target, b.do(t, "GET", target, "", http.Header{"Authorization": {"Bearer " + key}}), 403, c.code)
		}
	}
	if b.conns.resolves() != 0 || api.count() != 0 || len(b.rec.records()) != 0 {
		t.Errorf("%d resolves, %d requests of the API, %d records", b.conns.resolves(), api.count(), len(b.rec.records()))
	}
	// Scopes that hold the permission let the call through.
	p := caller()
	p.Scopes = []string{"connection:use"}
	b.auth.set(b.key, p)
	apiAnswer(t, "with the scope", b.get(t, ""), 200)
}

// T-1714: a connection that does not exist and one that does not admit the account answer the same; the line tells
// them apart.
func TestConnectionRefusals(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	b.conns.set("closed", conn{err: call.ErrNotAdmitted})
	b.conns.set("off", conn{err: call.ErrDisabled})
	b.conns.set("empty", conn{err: call.ErrNoCredential})
	b.conns.set("away", conn{err: fmt.Errorf("%w: the database", vault.ErrUnavailable)})
	refusal := func(name string, status int, code string) (answer, map[string]any) {
		t.Helper()
		b.logs.Reset()
		a := b.do(t, "GET", "/-/connections/"+name+"/x", "")
		ownAnswer(t, name, a, status, code)
		return a, b.line(t)
	}
	unknown, ul := refusal("absent", 404, call.CodeConnectionNotFound)
	closed, cl := refusal("closed", 404, call.CodeConnectionNotFound)
	if without(unknown) != without(closed) {
		t.Errorf("the answers differ: %q and %q", unknown.Body, closed.Body)
	}
	if ul["refusal"] != "unknown" || cl["refusal"] != "not_admitted" {
		t.Errorf("refusal is %v and %v, want unknown and not_admitted", ul["refusal"], cl["refusal"])
	}
	refusal("off", 409, call.CodeConnectionDisabled)
	refusal("empty", 409, call.CodeNoCredential)
	a, l := refusal("away", 503, call.CodeUnavailable)
	if a.Header.Get("Retry-After") != "5" || l["outcome"] != "pandokos_error" || l["error_code"] != call.CodeUnavailable {
		t.Errorf("unavailable: Retry-After %q, line %v", a.Header.Get("Retry-After"), l)
	}
	if api.count() != 0 || len(b.rec.records()) != 0 {
		t.Errorf("%d requests of the API, %d records", api.count(), len(b.rec.records()))
	}
}

// T-1727: the record is written before the API receives anything, and no credential is used for a call that has no
// record.
func TestRecordBeforeForward(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	b.rec.onRecord = func() {
		if n := api.count(); n != len(b.rec.calls) {
			t.Errorf("the API had %d requests when the record of call %d was written", n, len(b.rec.calls)+1)
		}
	}
	for i, method := range []string{"GET", "DELETE"} {
		a := b.do(t, method, "/-/connections/crm/x", "")
		apiAnswer(t, method, a, 200)
		records := b.rec.records()
		if len(records) != i+1 {
			t.Fatalf("%d records after %d calls", len(records), i+1)
		}
		want := call.Call{Tenant: tenantA, RequestID: a.Header.Get(call.HeaderRequestID), ConnectionID: "0192f0f0-0000-7000-8000-0000000000c1",
			ConnectionName: "crm", Actor: audit.ActorOf(caller()), Method: method}
		if records[i] != want {
			t.Errorf("the record %+v, want %+v", records[i], want)
		}
	}

	b.rec.set(errStore, nil)
	before := api.count()
	a := b.get(t, "")
	ownAnswer(t, "the record cannot be written", a, 503, call.CodeUnavailable)
	if a.Header.Get("Retry-After") != "5" || api.count() != before {
		t.Errorf("Retry-After %q, %d requests of the API", a.Header.Get("Retry-After"), api.count()-before)
	}
	b.rec.set(nil, nil)

	// A refused call writes no record.
	written := len(b.rec.records())
	b.conns.set("off", conn{err: call.ErrDisabled})
	p := caller()
	p.Roles = nil
	b.auth.set("powerless", p)
	ownAnswer(t, "401", b.do(t, "GET", "/-/connections/crm", "", http.Header{"Authorization": {"Bearer " + random("x")}}), 401, call.CodeUnauthenticated)
	ownAnswer(t, "400", b.do(t, "GET", "/-/connections/crm/%2e%2e", ""), 400, call.CodeInvalidRequest)
	ownAnswer(t, "403", b.do(t, "GET", "/-/connections/crm", "", http.Header{"Authorization": {"Bearer powerless"}}), 403, call.CodeForbidden)
	ownAnswer(t, "404", b.do(t, "GET", "/-/connections/absent", ""), 404, call.CodeConnectionNotFound)
	ownAnswer(t, "409", b.do(t, "GET", "/-/connections/off", ""), 409, call.CodeConnectionDisabled)
	if n := len(b.rec.records()); n != written {
		t.Errorf("%d records written by refused calls", n-written)
	}
}

// T-1728: a panic in the pipeline is 500 internal with a line of its type and no value; a failure after the status
// aborts the connection.
func TestPanicAndAbort(t *testing.T) {
	t.Parallel()
	api := newAPI(t)
	b := newBroker(t, api)
	value := random("panic-value")
	for name, set := range map[string]func(){
		"the resolver": func() { b.conns.mu.Lock(); b.conns.panic = value; b.conns.mu.Unlock() },
		"the recorder": func() { b.conns.mu.Lock(); b.conns.panic = nil; b.conns.mu.Unlock(); b.rec.set(nil, value) },
	} {
		set()
		b.logs.Reset()
		a := b.get(t, "")
		ownAnswer(t, name, a, 500, call.CodeInternal)
		lines := b.logs.Find(t, "panic recovered")
		if len(lines) != 1 || lines[0]["panic_type"] != "string" || lines[0]["request_id"] != a.Header.Get(call.HeaderRequestID) {
			t.Errorf("%s: the lines of the panic: %v", name, lines)
		}
		if strings.Contains(b.logs.String()+string(a.Body), value) {
			t.Errorf("%s: the value of the panic is in the answer or the log", name)
		}
		if l := b.line(t); l["outcome"] != "pandokos_error" || l["error_code"] != call.CodeInternal {
			t.Errorf("%s: the line %v", name, l)
		}
		b.conns.mu.Lock()
		b.conns.panic = nil
		b.conns.mu.Unlock()
		b.rec.set(nil, nil)
	}
	if api.count() != 0 {
		t.Errorf("%d requests of the API", api.count())
	}

	api.script(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "half")
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	b.logs.Reset()
	a := b.get(t, "")
	apiAnswer(t, "cut", a, 200)
	if a.Err == nil {
		t.Errorf("the caller read %q whole: the connection was not aborted", a.Body)
	}
	if l := b.line(t); l["outcome"] != "upstream_aborted" {
		t.Errorf("the line %v", l)
	}
}
