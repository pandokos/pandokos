package cbadmin_test

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

type list struct {
	Items      []connectionJSON `json:"items"`
	NextCursor string           `json:"next_cursor"`
}

func (w *world) list(t *testing.T, query string) list {
	t.Helper()
	r := w.do(t, "GET", w.path()+query, nil)
	if r.Status != 200 {
		t.Fatalf("list %s: %d %s", query, r.Status, r.Body)
	}
	var l list
	r.JSON(t, &l)
	return l
}

func names(l list) []string {
	var out []string
	for _, c := range l.Items {
		out = append(out, c.Name)
	}
	return out
}

// T-1664: create, get and list answer the canonical members with their defaults; pagination, both sorts and the
// status filter; 409 for a taken name; the same name in two tenants.
func TestCreateGetList(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	c := w.create(t, obj{"name": "crm", "description": "the CRM", "base_url": "HTTPS://API.Example.TEST/v1/", "scheme": obj{"type": "api_key_header", "header_name": "X-Api-Key"}})
	if c.Name != "crm" || c.Description != "the CRM" || c.BaseURL != "https://api.example.test/v1" || c.Private || !c.Enabled {
		t.Errorf("created: %+v", c)
	}
	if c.Scheme.Type != "api_key_header" || c.Scheme.HeaderName == nil || *c.Scheme.HeaderName != "x-api-key" || c.Scheme.Username != nil {
		t.Errorf("scheme: %+v", c.Scheme)
	}
	if c.Access.All || c.Access.ServiceAccounts == nil || len(c.Access.ServiceAccounts) != 0 || c.Status != "no_credential" || c.Credential != nil {
		t.Errorf("defaults: access %+v, status %q, credential %v", c.Access, c.Status, c.Credential)
	}
	if c.ID == "" || c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		t.Errorf("identity and times: %+v", c)
	}
	if got := w.get(t, "crm"); got.ID != c.ID || got.BaseURL != c.BaseURL {
		t.Errorf("get: %+v", got)
	}
	refused(t, "a taken name", w.do(t, "POST", w.path(), body("crm")), 409, "conflict")
	refused(t, "an unknown name", w.do(t, "GET", w.path("absent"), nil), 404, "not_found")
	other := worldOn(t, w.api)
	if o := other.create(t, body("crm")); o.ID == c.ID {
		t.Error("the same name in another tenant is the same connection")
	}

	w.create(t, body("billing", obj{"enabled": false}))
	w.create(t, body("mail"))
	w.write(t, "mail", "value-for-the-mail-api-0001")
	for sort, want := range map[string][]string{
		"created_at": {"crm", "billing", "mail"}, "-created_at": {"mail", "billing", "crm"},
		"name": {"billing", "crm", "mail"}, "-name": {"mail", "crm", "billing"},
	} {
		var got []string
		cursor := ""
		for range 4 {
			q := "?limit=2&sort=" + sort
			if cursor != "" {
				q += "&cursor=" + cursor
			}
			page := w.list(t, q)
			if len(page.Items) > 2 {
				t.Fatalf("a page of %d with limit 2", len(page.Items))
			}
			got = append(got, names(page)...)
			if cursor = page.NextCursor; cursor == "" {
				break
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("sort %s: %v, want %v", sort, got, want)
		}
	}
	if got := names(w.list(t, "")); !slices.Equal(got, []string{"crm", "billing", "mail"}) {
		t.Errorf("the default sort is by creation: %v", got)
	}
	for status, want := range map[string]string{"ready": "mail", "no_credential": "crm", "disabled": "billing"} {
		l := w.list(t, "?status="+status)
		if !slices.Equal(names(l), []string{want}) || l.Items[0].Status != status {
			t.Errorf("status %s: %v", status, names(l))
		}
	}
	if got := w.list(t, "?status=ready").Items[0].Credential; got == nil || got.Fingerprint == "" {
		t.Errorf("a listed connection shows the metadata of its credential: %+v", got)
	}
}

// T-1665: a replay of createConnection answers the first response; the same key with another body is refused.
func TestCreateIdempotency(t *testing.T) {
	t.Parallel()
	w := newWorld(t, withIdempotency)
	hdr := http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}}
	first := w.do(t, "POST", w.path(), body("crm"), hdr)
	ok(t, first, 201)
	again := w.do(t, "POST", w.path(), body("crm"), hdr)
	// The kept response is JSON in the database: the replay has the same members, not the same bytes.
	var a, b map[string]any
	first.JSON(t, &a)
	again.JSON(t, &b)
	if again.Status != 201 || !reflect.DeepEqual(a, b) {
		t.Errorf("the replay answered %d %s, the first %s", again.Status, again.Body, first.Body)
	}
	refused(t, "the same key with another body", w.do(t, "POST", w.path(), body("other"), hdr), 422, "idempotency_key_reused")
	if n, _ := w.rows(t); n != 1 {
		t.Errorf("%d connections, want 1", n)
	}
}

// T-1666: every refusal of the rules of the members is 400 with its field and writes nothing, at creation and at
// update.
func TestRefusedMembers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.create(t, body("kept"))
	long := strings.Repeat("a", 2100)
	cases := []struct {
		name, field string
		change      obj
	}{
		{"an upper case name", "name", obj{"name": "Crm"}},
		{"a long description", "description", obj{"description": strings.Repeat("d", 501)}},
		{"an address with no scheme", "base_url", obj{"base_url": "api.example.test"}},
		{"ftp", "base_url", obj{"base_url": "ftp://api.example.test"}},
		{"user information", "base_url", obj{"base_url": "https://user@api.example.test"}},
		{"a query", "base_url", obj{"base_url": "https://api.example.test/v1?a=b"}},
		{"a fragment", "base_url", obj{"base_url": "https://api.example.test/#x"}},
		{"a dot segment", "base_url", obj{"base_url": "https://api.example.test/a/../b"}},
		{"a percent-encoding", "base_url", obj{"base_url": "https://api.example.test/a%2Fb"}},
		{"not ASCII", "base_url", obj{"base_url": "https://bücher.example.test"}},
		{"too long", "base_url", obj{"base_url": "https://api.example.test/" + long}},
		{"http that is not private", "", obj{"base_url": "http://api.example.test"}},
		{"a forbidden literal", "base_url", obj{"base_url": "https://169.254.169.254"}},
		{"a private literal that is not marked", "", obj{"base_url": "https://10.0.0.1"}},
		{"private with no listed network", "private", obj{"private": true}},
		{"an unknown scheme", "scheme", obj{"scheme": obj{"type": "oauth2"}}},
		{"api_key_header without a header", "header_name", obj{"scheme": obj{"type": "api_key_header"}}},
		{"a refused header", "header_name", obj{"scheme": obj{"type": "api_key_header", "header_name": "Host"}}},
		{"a refused prefix", "header_name", obj{"scheme": obj{"type": "api_key_header", "header_name": "x-forwarded-for"}}},
		{"a header that is no token", "header_name", obj{"scheme": obj{"type": "api_key_header", "header_name": "a b"}}},
		{"bearer with a username", "username", obj{"scheme": obj{"type": "bearer", "username": "alice"}}},
		{"bearer with a header", "header_name", obj{"scheme": obj{"type": "bearer", "header_name": "x-a"}}},
		{"basic without a username", "username", obj{"scheme": obj{"type": "basic"}}},
		{"a colon in the username", "username", obj{"scheme": obj{"type": "basic", "username": "a:b"}}},
		{"a control character in the username", "username", obj{"scheme": obj{"type": "basic", "username": "a\nb"}}},
	}
	before := w.api.SnapshotTenant(t, w.tid)
	check := func(t *testing.T, op, field string, r *apitest.Response) {
		t.Helper()
		refused(t, op, r, 400, "invalid_request")
		if field != "" && !strings.Contains(strings.Join(fields(r), " "), field) {
			t.Errorf("%s: the fields are %v, want %s", op, fields(r), field)
		}
		if field == "" && len(fields(r)) == 0 {
			t.Errorf("%s: no field is named", op)
		}
		if strings.Contains(string(r.Body), "user@") || strings.Contains(string(r.Body), "169.254") {
			t.Errorf("%s: the answer quotes the address: %s", op, r.Body)
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			check(t, "create", c.field, w.do(t, "POST", w.path(), body("crm", c.change)))
			if _, isName := c.change["name"]; !isName {
				check(t, "update", c.field, w.do(t, "PATCH", w.path("kept"), c.change))
			}
		})
	}
	refused(t, "an unknown member", w.do(t, "POST", w.path(), body("crm", obj{"secret": "no place for it"})), 400, "invalid_request")
	// An object member of an update is as closed as at creation.
	refused(t, "an unknown member of a scheme", w.do(t, "PATCH", w.path("kept"), obj{"scheme": obj{"type": "bearer", "extra": 1}}), 400, "invalid_request")
	refused(t, "an update of nothing", w.do(t, "PATCH", w.path("kept"), obj{}), 400, "invalid_request")
	if after := w.api.SnapshotTenant(t, w.tid); after != before {
		t.Errorf("a refused request wrote something:\nbefore %s\nafter  %s", before, after)
	}
}

// T-1667: description, enabled and access change without touching the credential; an update that changes nothing
// writes no audit row; name is not a member.
func TestUpdate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.create(t, body("crm"))
	written := w.write(t, "crm", "value-of-the-crm-api-0001")
	got := w.patch(t, "crm", obj{"description": "changed", "enabled": false, "access": obj{"all": true, "service_accounts": []string{}}})
	if got.Description != "changed" || got.Enabled || !got.Access.All || got.Status != "disabled" {
		t.Errorf("updated: %+v", got)
	}
	if got.Credential == nil || written.Credential == nil || *got.Credential != *written.Credential {
		t.Errorf("the credential changed: %+v, was %+v", got.Credential, written.Credential)
	}
	if got.UpdatedAt.Before(written.UpdatedAt) || got.ID != written.ID {
		t.Errorf("updated_at %v, was %v", got.UpdatedAt, written.UpdatedAt)
	}
	n := len(w.audit(t))
	same := w.patch(t, "crm", obj{"description": "changed", "enabled": false, "base_url": "HTTPS://api.example.test/v1", "scheme": obj{"type": "bearer"}})
	if same.Credential == nil {
		t.Error("an update that changes nothing removed the credential")
	}
	if rows := w.audit(t); len(rows) != n {
		t.Errorf("an update that changes nothing wrote %v", actions(rows[n:]))
	}
	refused(t, "name is not a member", w.do(t, "PATCH", w.path("crm"), obj{"name": "other"}), 400, "invalid_request")
	refused(t, "an unknown connection", w.do(t, "PATCH", w.path("absent"), obj{"description": "x"}), 404, "not_found")
}
