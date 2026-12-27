package governance_test

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/apitest"
)

const reportQuery = "?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z&period=total"

// T-1566 is the usage report and the export of an organization: rows per tenant, billing_currency flag, complete_until, validation.
func TestOrganizationUsageReport(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	w.api.DB.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		for _, q := range []string{
			`INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id, currency, price_source,
				outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
				estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
			VALUES ($1::uuid, '2026-01-10T00:00:00Z', '', '', '', 'p', 'm', '', 'EUR', '', '', true, 2, 3, 4, 0, 0, 0, 0, 0, 1.5, 2, 0)`,
			`INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) VALUES ($1::uuid, '2026-01-15T00:00:00Z')`,
		} {
			if _, err := c.Exec(ctx, q, w.a); err != nil {
				t.Fatal(err)
			}
		}
	})
	rep := object(t, "report", w.org.Do(t, http.MethodGet, "/usage-report"+reportQuery, nil, nil), http.StatusOK)
	if _, ok := rep["complete_until"]; !ok {
		t.Errorf("the report has no complete_until: %v", rep)
	}
	if rows, _ := rep["rows"].([]any); len(rows) != 1 {
		t.Errorf("the report has %d rows, want the one of tenant a: %v", len(rows), rep)
	} else if row, _ := rows[0].(map[string]any); text(row, "tenant_id") != w.a || text(row, "cost") != "1.5" {
		t.Errorf("the row of tenant a: %v", row)
	}
	days := w.org.Do(t, http.MethodGet, "/usage-export?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z&period=day&format=csv", nil, nil)
	if lines := strings.Split(strings.TrimSpace(string(days.Body)), "\n"); len(lines) != 2 {
		t.Errorf("the daily csv has %d lines, want the header and one row: %s", len(lines), days.Body)
	}
	for _, q := range []string{"", "?from=bad&to=2026-02-01T00:00:00Z&period=total", "?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z&period=total", reportQuery + "&group_by=key"} {
		status(t, "query "+q, w.org.Do(t, http.MethodGet, "/usage-report"+q, nil, nil), http.StatusBadRequest)
	}
	for _, format := range []string{"ndjson", "csv"} {
		r := w.org.Do(t, http.MethodGet, "/usage-export"+reportQuery+"&format="+format, nil, nil)
		status(t, "export "+format, r, http.StatusOK)
		if format == "csv" && !strings.Contains(strings.SplitN(string(r.Body), "\n", 2)[0], "tenant") {
			t.Errorf("the csv header names no tenant: %q", r.Body)
		}
	}
	status(t, "another organization's report", w.other.Do(t, http.MethodGet, "/usage-report"+reportQuery, nil, nil), http.StatusOK)
	status(t, "report of an organization that is not the caller's", w.other.Admin.Do(t, http.MethodGet, w.org.Path("/usage-report"+reportQuery), nil, nil), http.StatusNotFound)
	if !hasAction(w.api.DB.OrganizationAuditRows(t, w.org.ID), "organization_usage.export", "") {
		t.Error("the export is not in the organization's log")
	}
}

// T-1567 is the usage report and the export of the platform: rows per organization, no tenant in any row, a filter.
func TestPlatformUsageReport(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	w.api.DB.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		for _, tn := range []string{w.a, w.b} {
			for _, q := range []string{
				`INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id, currency, price_source,
					outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
					estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
				VALUES ($1::uuid, '2026-01-10T00:00:00Z', '', '', '', 'p', 'm', '', 'EUR', '', '', true, 2, 3, 4, 0, 0, 0, 0, 0, 1.5, 2, 0)`,
				`INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) VALUES ($1::uuid, '2026-01-15T00:00:00Z')`,
			} {
				if _, err := c.Exec(ctx, q, tn); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	r := w.platform.Do(t, http.MethodGet, "/v1/platform-usage-report"+reportQuery, nil, nil)
	status(t, "report", r, http.StatusOK)
	// The two tenants of the organization are one row of totals, the sum of both.
	var rep struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(r.Body, &rep); err != nil {
		t.Fatalf("the report: %v: %s", err, r.Body)
	}
	var mine int
	for _, row := range rep.Rows {
		if text(row, "organization_id") == w.org.ID {
			mine++
			if fmt.Sprint(row["cost"]) != "3" || fmt.Sprint(row["requests"]) != "4" {
				t.Errorf("the row of the organization is not the sum of its tenants: %v", row)
			}
		}
	}
	if mine != 1 {
		t.Errorf("the report has %d rows of the organization, want one: %s", mine, r.Body)
	}
	for _, forbidden := range []string{w.a, w.b, `"tenant"`} {
		if strings.Contains(string(r.Body), forbidden) {
			t.Errorf("the platform's report names %s: %s", forbidden, r.Body)
		}
	}
	status(t, "filter by organization", w.platform.Do(t, http.MethodGet, "/v1/platform-usage-report"+reportQuery+"&organization="+url.QueryEscape(w.org.ID), nil, nil), http.StatusOK)
	status(t, "export", w.platform.Do(t, http.MethodGet, "/v1/platform-usage-export"+reportQuery, nil, nil), http.StatusOK)
	status(t, "an organization principal", w.org.Admin.Do(t, http.MethodGet, "/v1/platform-usage-report"+reportQuery, nil, nil), http.StatusForbidden)
	if !hasAction(w.api.DB.PlatformAuditRows(t), "platform_usage.export", "") {
		t.Error("the export is not in the platform's log")
	}
}

// T-1568 is ORG-21 as negatives: no organization role reaches a usage record, a principal, a key, metadata, a tenant's limit
// event or its price list, and the schema of the report has no such member.
func TestOrganizationReadsNoDetail(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	billing := w.org.CallerWith(t, "organization-billing")
	for _, c := range []*apitest.Caller{w.org.Admin, billing} {
		for _, p := range []string{"/usage", "/usage/records", "/limit-events", "/prices", "/price-lists", "/virtual-keys", "/metadata-keys", "/service-accounts/" + apitest.RandomUUID() + "/usage"} {
			for _, base := range []string{"/v1/tenants/" + w.a, w.org.Path("/tenants/" + w.a)} {
				if r := c.Do(t, http.MethodGet, base+p, nil, nil); r.Status == http.StatusOK && !strings.Contains(p, "service-accounts") {
					t.Errorf("%s reads %s%s", c.Name, base, p)
				}
			}
		}
	}
	// The routes of the usage records that exist: the tenant's owner reads them, so a refusal of the others is not the
	// answer of an address that does not exist.
	owner := w.api.Owner(t, w.a)
	for _, p := range []string{"/usage-records", "/usage-report" + reportQuery, "/usage-records/export?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z"} {
		path := "/v1/tenants/" + w.a + p
		status(t, "the owner at "+path, owner.Do(t, http.MethodGet, path, nil, nil), http.StatusOK)
		for _, c := range []*apitest.Caller{w.org.Admin, billing} {
			if r := c.Do(t, http.MethodGet, path, nil, nil); r.Status != http.StatusForbidden && r.Status != http.StatusNotFound {
				t.Errorf("%s at %s: %d, want 403 or 404", c.Name, path, r.Status)
			}
		}
	}
	rep := w.org.Do(t, http.MethodGet, "/usage-report"+reportQuery, nil, nil)
	for _, member := range []string{"principal", "key_id", "metadata", "request_id", "limit_event", "price"} {
		if strings.Contains(string(rep.Body), `"`+member+`"`) {
			t.Errorf("the report has the member %s", member)
		}
	}
}

// T-1569 is the transparency to the tenant: getMe of a tenant principal and getOwnOrganization.
func TestTenantSeesItsOrganization(t *testing.T) {
	w := newWorld(t)
	me := object(t, "me", w.api.Owner(t, w.a).Do(t, http.MethodGet, "/v1/me", nil, nil), http.StatusOK)
	organization, _ := me["organization"].(map[string]any)
	if text(organization, "id") != w.org.ID || text(organization, "name") == "" {
		t.Errorf("getMe organization: %v", me["organization"])
	}
	if by := text(me, "usage_totals_read_by"); by != "organization" {
		t.Errorf("getMe says that %q reads the totals, want the organization: %v", by, me)
	}
	own := object(t, "own organization", w.org.Admin.Do(t, http.MethodGet, "/v1/organization", nil, nil), http.StatusOK)
	if text(own, "id") != w.org.ID || text(own, "usage_totals_read_by") != "platform" {
		t.Errorf("getOwnOrganization: %v", own)
	}
}

const hookURL = "https://hooks.example.test/pandokos"

// T-1570 is the webhook: put returns the secret once, get never, rotate keeps the previous valid until, delete; address checks; the audit without the secret.
func TestOrganizationWebhookAPI(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	const path = "/event-webhook"
	keys := func() int {
		return w.api.DB.Count(t, `SELECT count(*)::int FROM pandokos.organization_kek WHERE organization_id = $1::uuid`, w.org.ID)
	}
	before := keys()
	status(t, "rotate without a webhook", w.org.Do(t, http.MethodPost, path+"/rotate-secret", map[string]any{}, idem()), http.StatusNotFound)
	if keys() != before {
		t.Error("a rotation that finds no webhook made a key for the organization")
	}
	put := object(t, "put", w.org.Do(t, http.MethodPut, path, map[string]any{"url": hookURL}, nil), http.StatusOK)
	secret := text(put, "secret")
	if !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf("put returns no secret once: %v", put)
	}
	w.api.Track(secret)
	got := w.org.Do(t, http.MethodGet, path, nil, nil)
	status(t, "get", got, http.StatusOK)
	if strings.Contains(string(got.Body), secret) || strings.Contains(string(got.Body), `"secret"`) {
		t.Errorf("get shows the secret: %s", got.Body)
	}
	again := object(t, "second put", w.org.Do(t, http.MethodPut, path, map[string]any{"url": hookURL + "/2"}, nil), http.StatusOK)
	if _, ok := again["secret"]; ok || text(again, "url") != hookURL+"/2" {
		t.Errorf("a second put shows a secret or does not change the address: %v", again)
	}
	for _, bad := range []string{"http://hooks.example.test/x", "https://127.0.0.1/x", "https://localhost/x", "https://user:pw@hooks.example.test/x", "not a url", "https://169.254.169.254/x"} {
		status(t, "address "+bad, w.org.Do(t, http.MethodPut, path, map[string]any{"url": bad}, nil), http.StatusBadRequest)
	}
	rot := object(t, "rotate", w.org.Do(t, http.MethodPost, path+"/rotate-secret", map[string]any{}, idem()), http.StatusOK)
	next := text(rot, "secret")
	if next == "" || next == secret {
		t.Errorf("rotate: %v", rot)
	}
	w.api.Track(next)
	if _, ok := rot["previous_secret_expires_at"]; !ok {
		t.Errorf("rotate does not say until when the previous secret is valid: %v", rot)
	}
	status(t, "delete", w.org.Do(t, http.MethodDelete, path, nil, nil), http.StatusOK)
	status(t, "get after delete", w.org.Do(t, http.MethodGet, path, nil, nil), http.StatusNotFound)
	rows := w.api.DB.OrganizationAuditRows(t, w.org.ID)
	for _, a := range []string{"organization_event_webhook.put", "organization_event_webhook.rotate", "organization_event_webhook.delete"} {
		if !hasAction(rows, a, "") {
			t.Errorf("the organization's log has no %s row", a)
		}
	}
	for _, r := range rows {
		if strings.Contains(r.Raw, secret) || strings.Contains(r.Raw, next) {
			t.Errorf("an audit row carries a secret: %s", r.Action)
		}
	}
}

// T-1572 is the export of events: after, limit, the skipped events too, the sequences first.
func TestOrganizationEventExport(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	if _, key := w.org.Tenant(t, apitest.UniqueName("t3")); key == "" {
		t.Fatal("no tenant")
	}
	r := w.org.Do(t, http.MethodGet, "/events/export?limit=1", nil, nil)
	status(t, "export", r, http.StatusOK)
	lines := strings.Split(strings.TrimSpace(string(r.Body)), "\n")
	if len(lines) != 1 {
		t.Fatalf("limit=1 gave %d lines", len(lines))
	}
	var first struct {
		Sequence string `json:"sequence"`
		Type     string `json:"type"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil || first.Sequence == "" {
		t.Fatalf("the first line: %v %q", err, lines[0])
	}
	// a webhook that skipped the events: the cursor is past them, and the export still has them all
	object(t, "put", w.org.Do(t, http.MethodPut, "/event-webhook", map[string]any{"url": hookURL}, nil), http.StatusOK)
	if _, err := w.api.DB.Super(t).Exec(context.Background(), `UPDATE pandokos.organization_event_webhook SET cursor_seq = 1000, skipped_events = 2, last_skipped_seq = 1000 WHERE organization_id = $1::uuid`, w.org.ID); err != nil {
		t.Fatal(err)
	}
	all := w.org.Do(t, http.MethodGet, "/events/export", nil, nil)
	status(t, "export of everything", all, http.StatusOK)
	every := strings.Split(strings.TrimSpace(string(all.Body)), "\n")
	if len(every) < 2 || every[0] != lines[0] {
		t.Fatalf("the export after the skip has %d lines and starts with %q, want the events from the first (%q)", len(every), every[0], lines[0])
	}
	after := w.org.Do(t, http.MethodGet, "/events/export?after="+first.Sequence, nil, nil)
	status(t, "after", after, http.StatusOK)
	rest := strings.Split(strings.TrimSpace(string(after.Body)), "\n")
	if len(rest) != len(every)-1 || strings.Join(rest, "\n") != strings.Join(every[1:], "\n") || strings.Contains(string(after.Body), `"sequence":"`+first.Sequence+`"`) {
		t.Errorf("after=%s gave %d lines, want the %d that follow the first, none of them the first", first.Sequence, len(rest), len(every)-1)
	}
	status(t, "limit out of range", w.org.Do(t, http.MethodGet, "/events/export?limit=0", nil, nil), http.StatusBadRequest)
	status(t, "after that is not a sequence", w.org.Do(t, http.MethodGet, "/events/export?after=x", nil, nil), http.StatusBadRequest)
	if !hasAction(w.api.DB.OrganizationAuditRows(t, w.org.ID), "organization_event.export", "") {
		t.Error("the export is not in the organization's log")
	}
}

// T-1573 is the canary: the secret of the webhook is in no log, problem, audit detail, metric, notification or export, and
// not in clear in the database.
func TestOrganizationWebhookCanary(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	put := object(t, "put", w.org.Do(t, http.MethodPut, "/event-webhook", map[string]any{"url": hookURL}, nil), http.StatusOK)
	secret := text(put, "secret")
	w.api.Track(secret)
	rejected := w.org.Do(t, http.MethodPut, "/event-webhook", map[string]any{"url": "http://" + secret}, nil)
	status(t, "rejected put", rejected, http.StatusBadRequest)
	if strings.Contains(string(rejected.Body), secret) {
		t.Errorf("the problem of a rejected put carries the secret: %s", rejected.Body)
	}
	rot := object(t, "rotate", w.org.Do(t, http.MethodPost, "/event-webhook/rotate-secret", map[string]any{}, idem()), http.StatusOK)
	next := text(rot, "secret")
	w.api.Track(next)

	for _, p := range []string{"/event-webhook", "/events/export", "/usage-export" + reportQuery} {
		if r := w.org.Do(t, http.MethodGet, p, nil, nil); strings.Contains(string(r.Body), secret) || strings.Contains(string(r.Body), next) {
			t.Errorf("GET %s carries a secret", p)
		}
	}
	logs := w.api.Logs.String()
	for _, sec := range []string{secret, next} { // the secret as it is, without its prefix, and as hex
		forms := []string{sec, strings.TrimPrefix(sec, "whsec_")}
		if raw, err := base64.StdEncoding.DecodeString(forms[1]); err == nil {
			forms = append(forms, hex.EncodeToString(raw))
		}
		for _, form := range forms {
			if strings.Contains(logs, form) {
				t.Errorf("a secret is in the log of the handler, as %.6s...", form)
			}
		}
	}
	snap := w.api.Snapshot(t)
	if strings.Contains(snap, secret) || strings.Contains(snap, next) {
		t.Error("a secret is in clear in the database")
	}
	for _, sec := range []string{secret, next} { // a column of bytes prints as hex: the text search does not see it
		forms := [][]byte{[]byte(sec), []byte(strings.TrimPrefix(sec, "whsec_"))}
		if raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sec, "whsec_")); err == nil {
			forms = append(forms, raw)
		}
		if apitest.StoredInClear(snap, forms...) {
			t.Error("a secret is in clear in the database")
		}
	}
}

// The totals of an organization and of the platform, reports and exports, are summed with just-in-time compilation off.
func TestUsageTotalsWithoutJIT(t *testing.T) {
	w := newWorld(t)
	w.converted(t)
	w.api.DB.WithSuper(t, func(ctx context.Context, c *pgx.Conn) {
		if _, err := c.Exec(ctx, `INSERT INTO pandokos.usage_rollup (tenant_id, hour, principal_kind, principal_id, key_id, provider, model, model_id, currency, price_source,
				outcome, credential, requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
				estimated_input_tokens, estimated_output_tokens, cost, cost_known, cost_unknown)
			VALUES ($1::uuid, '2026-01-10T00:00:00Z', '', '', '', 'p', 'm', '', 'EUR', '', '', true, 2, 3, 4, 0, 0, 0, 0, 0, 1.5, 2, 0)`, w.a); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(ctx, `INSERT INTO pandokos.usage_rollup_state (tenant_id, watermark) VALUES ($1::uuid, '2026-01-15T00:00:00Z')`, w.a); err != nil {
			t.Fatal(err)
		}
	})
	w.api.DB.RefuseJIT(t)
	for what, r := range map[string]*apitest.Response{
		"the organization's report": w.org.Do(t, http.MethodGet, "/usage-report"+reportQuery, nil, nil),
		"the organization's export": w.org.Do(t, http.MethodGet, "/usage-export"+reportQuery, nil, nil),
		"the platform's report":     w.platform.Do(t, http.MethodGet, "/v1/platform-usage-report"+reportQuery, nil, nil),
		"the platform's export":     w.platform.Do(t, http.MethodGet, "/v1/platform-usage-export"+reportQuery, nil, nil),
	} {
		status(t, what, r, http.StatusOK)
		if !strings.Contains(string(r.Body), `"requests":2`) {
			t.Errorf("%s has no row: %s", what, r.Body)
		}
	}
}
