package pseudonymization_test

// The settings of the text export over the administration API: T-2073, and of T-2072 what the write refuses.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

type exportSettingsOut struct {
	Enabled      bool   `json:"export_enabled"`
	Endpoint     string `json:"export_endpoint"`
	HeadersSet   bool   `json:"export_headers_set"`
	Organization string `json:"organization_export_endpoint"`
}

const (
	collectorAt    = "https://collector.example.com/tenant"
	organizationAt = "https://organization.example.com"
)

// noValue fails when a text holds a value of a header.
func noValue(t *testing.T, where string, text string) {
	t.Helper()
	for _, v := range []string{headerValue("api"), headerValue("org")} {
		if strings.Contains(text, v) {
			t.Errorf("%s holds a value of a header", where)
		}
	}
}

// auditDetails are the details of the rows of an action, in either log.
func auditDetails(t *testing.T, w *world, table, action string) (out []string) {
	t.Helper()
	rows, err := w.d.Super(t).Query(context.Background(),
		`SELECT detail::text FROM pandokos.`+table+` WHERE action = $1 ORDER BY detail::text`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func patch(t *testing.T, w *world, body obj) *apitest.Response {
	t.Helper()
	return w.send(t, http.MethodPatch, "/settings", body)
}

func TestExportSettingsOverTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	read := func() (out exportSettingsOut) {
		t.Helper()
		r := w.send(t, http.MethodGet, "/settings", nil)
		if r.Status != http.StatusOK {
			t.Fatalf("GET settings: %d %q", r.Status, r.Problem())
		}
		noValue(t, "the settings", string(r.Body))
		r.JSON(t, &out)
		return out
	}
	if got := read(); got != (exportSettingsOut{}) {
		t.Errorf("a new tenant exports: %+v", got)
	}

	refused(t, "on with no destination", patch(t, w, obj{"export_enabled": true}), http.StatusConflict, "invalid_state")
	refused(t, "headers with no destination", patch(t, w, obj{"export_headers": obj{"Authorization": headerValue("api")}}),
		http.StatusConflict, "invalid_state")

	// The address passes the checks of every outgoing destination at the write, and the answer never quotes it.
	for _, at := range []string{"http://collector.example.com", "https://10.0.0.1", "https://127.0.0.1:4318", "https://[::1]",
		"https://169.254.169.254", "https://localhost:4318", "https://a@collector.example.com", "https://collector.example.com/?k=v",
		"https://collector.example.com/#f", "collector.example.com", "ftp://collector.example.com"} {
		r := patch(t, w, obj{"export_endpoint": at})
		refused(t, at, r, http.StatusBadRequest, "invalid_request")
		if got := fields(r); len(got) != 1 || got[0] != "export_endpoint" || strings.Contains(string(r.Body), at) {
			t.Errorf("%s: fields %v, or the answer quotes the address", at, got)
		}
	}
	for what, headers := range map[string]obj{
		"a name with a space":      {"A B": "x"},
		"a header of the exporter": {"Content-Type": headerValue("api")},
		"a line break":             {"Authorization": headerValue("api") + "\r\nX: y"},
		"an empty value":           {"Authorization": ""},
		"one name twice":           {"X-Key": "1", "x-key": "2"},
		"too long together":        {"X-A": strings.Repeat("a", 4096), "X-B": strings.Repeat("b", 4096), "X-C": "c"},
	} {
		r := patch(t, w, obj{"export_endpoint": collectorAt, "export_headers": headers})
		refused(t, what, r, http.StatusBadRequest, "invalid_request")
		noValue(t, what, string(r.Body))
	}
	if got := read(); got != (exportSettingsOut{}) {
		t.Errorf("a refused write changed the settings: %+v", got)
	}

	r := patch(t, w, obj{"export_enabled": true, "export_endpoint": collectorAt,
		"export_headers": obj{"Authorization": headerValue("api")}})
	if r.Status != http.StatusOK {
		t.Fatalf("turning the export on: %d %q %v", r.Status, r.Problem(), fields(r))
	}
	noValue(t, "the answer of the change", string(r.Body))
	on := exportSettingsOut{Enabled: true, Endpoint: collectorAt, HeadersSet: true}
	if got := read(); got != on {
		t.Errorf("read %+v, want %+v", got, on)
	}
	rows := auditDetails(t, w, "audit_event", "pseudonymization_settings.update")
	if len(rows) != 1 || !strings.Contains(rows[0], "export_enabled") || !strings.Contains(rows[0], "collector.example.com") ||
		!strings.Contains(rows[0], "export_headers") || strings.Contains(rows[0], "/tenant") {
		t.Errorf("the audit rows of the change: %q", rows)
	}
	noValue(t, "the audit log", strings.Join(rows, " "))
	if n := len(auditDetails(t, w, "audit_event", "data_key.create")); n != 1 {
		t.Errorf("%d rows of a data key made, want 1", n)
	}
	// The same again changes nothing and writes no row.
	patch(t, w, obj{"export_enabled": true, "export_endpoint": collectorAt})
	if n := len(auditDetails(t, w, "audit_event", "pseudonymization_settings.update")); n != 1 {
		t.Errorf("a change of nothing wrote a row: %d rows", n)
	}

	// Stored headers never follow to another address.
	refused(t, "another address", patch(t, w, obj{"export_endpoint": organizationAt}), http.StatusConflict, "invalid_state")
	if r := patch(t, w, obj{"export_endpoint": collectorAt + "2", "export_headers": obj{}}); r.Status != http.StatusOK {
		t.Fatalf("another address with no header: %d %q", r.Status, r.Problem())
	}
	if got := read(); got.HeadersSet || got.Endpoint != collectorAt+"2" {
		t.Errorf("after the move: %+v", got)
	}

	// The organization's destination.
	org := w.api.TenantsOrganization(t)
	const sub = "/pseudonymization/export"
	if r := org.Do(t, http.MethodGet, sub, nil, nil); r.Status != http.StatusNotFound {
		t.Errorf("no destination of the organization: %d %q", r.Status, r.Problem())
	}
	refused(t, "a private address of the organization", org.Do(t, http.MethodPut, sub, obj{"endpoint": "https://10.0.0.1"}, nil),
		http.StatusBadRequest, "invalid_request")
	refused(t, "a tenant key on the organization", w.api.Do(t, http.MethodPut, org.Path(sub), w.owner, obj{"endpoint": organizationAt}, nil),
		http.StatusForbidden, "forbidden")
	r = org.Do(t, http.MethodPut, sub, obj{"endpoint": organizationAt, "headers": obj{"X-Key": headerValue("org")}}, nil)
	if r.Status != http.StatusOK {
		t.Fatalf("PUT of the organization: %d %q %v", r.Status, r.Problem(), fields(r))
	}
	noValue(t, "the answer of the organization", string(r.Body))
	refused(t, "another address of the organization", org.Do(t, http.MethodPut, sub, obj{"endpoint": collectorAt}, nil),
		http.StatusConflict, "invalid_state")
	var destination struct {
		Endpoint   string `json:"endpoint"`
		HeadersSet bool   `json:"headers_set"`
	}
	r = org.Do(t, http.MethodGet, sub, nil, nil)
	r.JSON(t, &destination)
	noValue(t, "the destination of the organization", string(r.Body))
	if destination.Endpoint != organizationAt || !destination.HeadersSet {
		t.Errorf("the destination of the organization: %+v", destination)
	}
	if got := read(); got.Organization != organizationAt {
		t.Errorf("the tenant does not see the organization's destination: %+v", got)
	}
	// The tenant's own destination removed, the organization's carries the export.
	if r := patch(t, w, obj{"export_endpoint": ""}); r.Status != http.StatusOK {
		t.Fatalf("removing the destination: %d %q", r.Status, r.Problem())
	}
	if got := (exportSettingsOut{Enabled: true, Organization: organizationAt}); read() != got {
		t.Errorf("read %+v, want %+v", read(), got)
	}
	if r := org.Do(t, http.MethodDelete, sub, nil, nil); r.Status != http.StatusOK {
		t.Fatalf("DELETE of the organization: %d %q", r.Status, r.Problem())
	}
	for action, n := range map[string]int{"organization_pseudonymization_export.update": 1, "organization_pseudonymization_export.delete": 1} {
		rows := auditDetails(t, w, "organization_audit_event", action)
		if len(rows) != n {
			t.Errorf("%d rows of %s, want %d", len(rows), action, n)
		}
		noValue(t, "the audit log of the organization", strings.Join(rows, " "))
	}
	noValue(t, "the log of the server", w.api.Logs.String())
}

// Until the upgrade is declared complete a gateway of the release before may run: the export is not written.
func TestExportWaitsForTheUpgrade(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	s := newServer(t, d, nil)
	w := worldOn(t, d, s)
	refused(t, "a tenant", patch(t, w, obj{"export_endpoint": collectorAt}), http.StatusConflict, "upgrade_pending")
	refused(t, "an organization", w.api.TenantsOrganization(t).Do(t, http.MethodPut, "/pseudonymization/export", obj{"endpoint": organizationAt}, nil),
		http.StatusConflict, "upgrade_pending")
}
