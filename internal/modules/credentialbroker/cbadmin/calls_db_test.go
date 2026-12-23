package cbadmin_test

// The read of the records of calls over the administration API (sprint 15.4, section 5.2): T-1836 and T-1837.

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/apitest"
)

type callJSON struct {
	ID             string    `json:"id"`
	StartedAt      time.Time `json:"started_at"`
	RequestID      string    `json:"request_id"`
	ConnectionID   string    `json:"connection_id"`
	ConnectionName string    `json:"connection_name"`
	ActorID        string    `json:"actor_id"`
	ActorName      string    `json:"actor_name"`
	KeyID          string    `json:"key_id"`
	Method         string    `json:"method"`
}

var callMembers = []string{"actor_id", "actor_name", "connection_id", "connection_name", "id", "key_id", "method", "request_id", "started_at"}

// The two service accounts of the records: the filter takes the identifier of an account.
const (
	accountA = "01890000-0000-7000-8000-0000000000aa"
	accountB = "01890000-0000-7000-8000-0000000000bb"
)

// requestID is the request identifier of the record number n.
func requestID(n int) string { return fmt.Sprintf("%032x", n+1) }

// call writes a record of a call of the tenant, age ago, with the number n of its request identifier.
func (w *world) call(t *testing.T, n int, age time.Duration, name, actor string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := w.api.Super(t).Exec(ctx, `INSERT INTO pandokos.connection_call (tenant_id, started_at, request_id, connection_id, connection_name,
		actor_id, actor_name, key_id, method) VALUES ($1::uuid, date_trunc('second', now()) - make_interval(secs => $2), $3, pandokos.uuid_v7(), $4, $5, 'caller', 'key-1', 'GET')`,
		w.tid, age.Seconds(), requestID(n), name, actor); err != nil {
		t.Fatal(err)
	}
}

// calls reads one page of the records.
func (w *world) calls(t testing.TB, query string) (items []callJSON, next string) {
	t.Helper()
	r := w.do(t, "GET", "/v1/tenants/"+w.tid+"/connection-calls"+query, nil)
	if r.Status != 200 {
		t.Fatalf("connection-calls%s: %d %s", query, r.Status, r.Body)
	}
	var page struct {
		Items      []callJSON `json:"items"`
		NextCursor string     `json:"next_cursor"`
	}
	r.JSON(t, &page)
	return page.Items, page.NextCursor
}

func requestsOf(items []callJSON) []string {
	out := []string{}
	for _, c := range items {
		out = append(out, c.RequestID)
	}
	return out
}

// walk reads every page of the query with pages of the size.
func (w *world) walk(t testing.TB, query string, limit int) (all []callJSON) {
	t.Helper()
	cursor := ""
	for range 20 {
		q := "?limit=" + strconv.Itoa(limit) + query
		if cursor != "" {
			q += "&cursor=" + url.QueryEscape(cursor)
		}
		items, next := w.calls(t, q)
		if len(items) > limit {
			t.Fatalf("a page of %d with a limit of %d", len(items), limit)
		}
		all = append(all, items...)
		if cursor = next; cursor == "" {
			return all
		}
	}
	t.Fatal("the pages do not end")
	return nil
}

// T-1836: newest first, every record once over pages of 1, 2 and 200, each filter alone and all together, a record
// of a deleted connection by its name, the refusals and the members of a record.
func TestListConnectionCalls(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	// Records 1 and 2 began in the same second, so the identifier orders them.
	w.call(t, 0, 50*time.Minute, "crm", accountA)
	w.call(t, 1, 40*time.Minute, "crm", accountB)
	w.call(t, 2, 40*time.Minute, "billing", accountA)
	w.call(t, 3, 20*time.Minute, "gone", accountA)
	w.call(t, 4, 10*time.Minute, "crm", accountA)

	all := w.walk(t, "", 200)
	if len(all) != 5 || all[0].RequestID != requestID(4) || all[4].RequestID != requestID(0) {
		t.Fatalf("newest first: %v", requestsOf(all))
	}
	if !slices.IsSortedFunc(all, func(a, b callJSON) int {
		if c := b.StartedAt.Compare(a.StartedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	}) {
		t.Errorf("the order is not (started_at, id) descending: %v", requestsOf(all))
	}
	for _, limit := range []int{1, 2} {
		if got := requestsOf(w.walk(t, "", limit)); !slices.Equal(got, requestsOf(all)) {
			t.Errorf("pages of %d: %v, want %v", limit, got, requestsOf(all))
		}
	}

	at := func(n int) string {
		for _, c := range all {
			if c.RequestID == requestID(n) {
				return url.QueryEscape(c.StartedAt.UTC().Format(time.RFC3339Nano))
			}
		}
		t.Fatalf("record %d is missing", n)
		return ""
	}
	want := func(what, query string, numbers ...int) {
		t.Helper()
		var ids []string
		for _, n := range numbers {
			ids = append(ids, requestID(n))
		}
		got := requestsOf(w.walk(t, query, 2))
		slices.Sort(got)
		slices.Sort(ids)
		if !slices.Equal(got, ids) {
			t.Errorf("%s: %v, want the records %v", what, got, numbers)
		}
	}
	want("from is inclusive", "&from="+at(3), 3, 4)
	want("to is exclusive", "&to="+at(3), 0, 1, 2)
	want("a window", "&from="+at(1)+"&to="+at(4), 1, 2, 3)
	want("a connection", "&connection=crm", 0, 1, 4)
	want("a deleted connection by its name", "&connection=gone", 3)
	want("a service account", "&service_account="+accountA, 0, 2, 3, 4)
	want("a request", "&request_id="+requestID(2), 2)
	want("all together", "&from="+at(0)+"&to="+at(4)+"&connection=crm&service_account="+accountB+"&request_id="+requestID(1), 1)
	want("nothing", "&connection=none")

	refusedWith := func(what, query string) {
		t.Helper()
		r := w.do(t, "GET", "/v1/tenants/"+w.tid+"/connection-calls"+query, nil)
		refused(t, what, r, 400, "invalid_request")
	}
	refusedWith("from after to", "?from="+at(4)+"&to="+at(1))
	refusedWith("from equal to to", "?from="+at(1)+"&to="+at(1))
	refusedWith("a from that does not parse", "?from=yesterday")
	refusedWith("a request identifier that does not parse", "?request_id=xyz")
	refusedWith("a limit of 201", "?limit=201")
	refusedWith("a cursor that is not one", "?cursor=nonsense")
	_, next := w.calls(t, "?limit=1&connection=crm")
	if next == "" {
		t.Fatal("no next page")
	}
	refusedWith("a cursor of other filters", "?limit=1&connection=billing&cursor="+url.QueryEscape(next))
	refusedWith("a cursor without its filters", "?limit=1&cursor="+url.QueryEscape(next))

	r := w.do(t, "GET", "/v1/tenants/"+w.tid+"/connection-calls?limit=1", nil)
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(t, &raw)
	if len(raw.Items) != 1 {
		t.Fatalf("one record: %s", r.Body)
	}
	var keys []string
	for k := range raw.Items[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, callMembers) {
		t.Errorf("the members of a record are %v, want %v", keys, callMembers)
	}
}

// T-1837: who reads the records, whose they are, and a suspended tenant.
func TestWhoReadsConnectionCalls(t *testing.T) {
	t.Parallel()
	api := apitest.NewPeople(t, apitest.PeopleConfig{})
	api.DB.CompleteUpgrade(t)
	w, other := worldOn(t, api), worldOn(t, api)
	w.call(t, 1, time.Minute, "crm", accountA)
	other.call(t, 2, time.Minute, "crm", accountA)
	path := "/v1/tenants/" + w.tid + "/connection-calls"

	for role, allowed := range map[string]bool{"owner": true, "tenant-admin": true, "read-only": true, "auditor": true, "credential-manager": true,
		"developer": false, "connection-user": false, "usage-viewer": false} {
		r := api.AsRole(t, w.tid, role).Do(t, "GET", path, nil, nil)
		switch {
		case allowed && r.Status != 200:
			t.Errorf("%s: %d %s", role, r.Status, r.Body)
		case !allowed:
			refused(t, role, r, 403, "forbidden")
		}
	}
	if items, next := w.calls(t, ""); len(items) != 1 || items[0].RequestID != requestID(1) || next != "" {
		t.Errorf("the records of the tenant: %v", requestsOf(items))
	}
	r := api.Do(t, "GET", "/v1/tenants/"+other.tid+"/connection-calls", w.owner, nil, nil)
	if r.Status != 403 && r.Status != 404 {
		t.Errorf("another tenant's records: %d %s", r.Status, r.Body)
	}
	org := api.Organization(t, apitest.UniqueName("calls"), 1)
	for who, key := range map[string]string{"the platform": api.PlatformKey(), "an organization": org.AdminKey} {
		if r := api.Do(t, "GET", path, key, nil, nil); r.Status != 403 && r.Status != 404 {
			t.Errorf("%s reads the records: %d %s", who, r.Status, r.Body)
		}
	}
	w.api.DB.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, w.tid)
	refused(t, "a suspended tenant", w.do(t, "GET", path, nil), 403, "tenant_suspended")
}
