package cli_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
)

func (f *fakeAPI) CreateConnection(_ context.Context, in adminapi.CreateConnectionInput) (*adminapi.Connection, error) {
	return pick[adminapi.Connection](f, "createConnection"), f.rec("createConnection", in)
}

func (f *fakeAPI) UpdateConnection(_ context.Context, in adminapi.UpdateConnectionInput) (*adminapi.Connection, error) {
	return pick[adminapi.Connection](f, "updateConnection"), f.rec("updateConnection", in)
}

func (f *fakeAPI) WriteConnectionCredential(_ context.Context, in adminapi.WriteConnectionCredentialInput) (*adminapi.Connection, error) {
	return pick[adminapi.Connection](f, "writeConnectionCredential"), f.rec("writeConnectionCredential", in)
}

// TestConnectionCommands: create, update and set-credential send what the flags say, the credential comes
// from --secret-file and no output carries it.
func TestConnectionCommands(t *testing.T) {
	conn := &adminapi.Connection{ID: cid, Name: "crm", BaseURL: "https://api.example.test", Scheme: adminapi.ConnectionScheme{Type: adminapi.ConnectionSchemeTypeBearer},
		Access: adminapi.ConnectionAccess{ServiceAccounts: []string{}}, Status: adminapi.ConnectionStatusNoCredential, CreatedAt: t0, UpdatedAt: t0}
	r := newRig(t)
	r.f.out["createConnection"] = conn
	mustRun(t, r, "connection", "create", "--tenant", tid, "--base-url", "https://api.example.test", "--scheme", "bearer", "--service-account", "bot", "crm")
	want := adminapi.CreateConnectionInput{Tenant: tid, Body: adminapi.ConnectionCreate{Name: "crm", BaseURL: "https://api.example.test", Enabled: true,
		Scheme: conn.Scheme, Access: &adminapi.ConnectionAccess{ServiceAccounts: []string{"bot"}}}}
	got, _ := r.f.only(t, "createConnection").(adminapi.CreateConnectionInput)
	got.IdempotencyKey = ""
	if !reflect.DeepEqual(got, want) {
		t.Errorf("create: the API received %+v", got)
	}

	r = newRig(t)
	r.f.out["updateConnection"] = conn
	mustRun(t, r, "connection", "update", "--tenant", tid, "--disabled=false", "--no-service-accounts", "crm")
	update := adminapi.UpdateConnectionInput{Tenant: tid, Connection: "crm", Body: adminapi.ConnectionUpdate{
		Enabled: adminapi.Some(true), Access: adminapi.Some(adminapi.ConnectionAccess{ServiceAccounts: []string{}})}}
	if got := r.f.only(t, "updateConnection"); !reflect.DeepEqual(got, update) {
		t.Errorf("update: the API received %+v", got)
	}

	r = newRig(t)
	r.f.out["writeConnectionCredential"] = conn
	out, errs := mustRun(t, r, "connection", "set-credential", "--tenant", tid, "--secret-file", testutil.WriteSecret(t, "credential", fixtures.CanaryCredential), "crm")
	write := adminapi.WriteConnectionCredentialInput{Tenant: tid, Connection: "crm", Body: adminapi.ConnectionSecret{Secret: fixtures.CanaryCredential}}
	if got := r.f.only(t, "writeConnectionCredential"); !reflect.DeepEqual(got, write) {
		t.Errorf("set-credential: the API received %+v", got)
	}
	testutil.AssertAbsent(t, "the output", out+errs, testutil.SecretForms(fixtures.CanaryCredential)...)
}

// T-1776: create and update send the members of a client-credentials connection from their flags, --scope repeated.
func TestConnectionCommandsOfClientCredentials(t *testing.T) {
	const want = `{"type":"oauth2_client_credentials","token_url":"https://auth.example.test/token","client_id":"client-1","client_auth":"post","scopes":["read","write"]}`
	flags := []string{"--scheme", "oauth2_client_credentials", "--token-url", "https://auth.example.test/token", "--client-id", "client-1",
		"--client-auth", "post", "--scope", "read", "--scope", "write"}
	conn := &adminapi.Connection{ID: "01890000-0000-7000-8000-000000000001", Name: "crm"}
	sent := func(t *testing.T, body any) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Scheme map[string]any `json:"scheme"`
		}
		var members map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(want), &members); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Scheme, members) {
			t.Errorf("the API received the scheme %v, want %v", got.Scheme, members)
		}
	}

	r := newRig(t)
	r.f.out["createConnection"] = conn
	mustRun(t, r, append([]string{"connection", "create", "--tenant", tid, "--base-url", "https://api.example.test", "crm"}, flags...)...)
	created, _ := r.f.only(t, "createConnection").(adminapi.CreateConnectionInput)
	sent(t, created.Body)

	r = newRig(t)
	r.f.out["updateConnection"] = conn
	mustRun(t, r, append([]string{"connection", "update", "--tenant", tid, "crm"}, flags...)...)
	updated, _ := r.f.only(t, "updateConnection").(adminapi.UpdateConnectionInput)
	sent(t, updated.Body)
}

// T-1851: the commands of the records, of the oversight and of the connections of an application (sprint 15.4):
// what each sends, and that a change needs its reason. The server only records the requests.
func TestRecordAndOversightCommands(t *testing.T) {
	const org = "01890000-0000-7000-8000-00000000000a"
	type request struct{ method, path, query, body string }
	var (
		mu  sync.Mutex
		got []request
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, request{r.Method, r.URL.Path, r.URL.Query().Encode(), strings.TrimSpace(string(b))})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	t.Cleanup(srv.Close)
	environ := []string{"PANDOKOS_CLI_SERVER=" + srv.URL, "PANDOKOS_CLI_KEY_FILE=" + testutil.WriteSecret(t, "key", testutil.NewKey(t))}

	platform, organization := "/v1/tenant-connections/"+tid, "/v1/organizations/"+org+"/tenants/"+tid+"/connections"
	cases := []struct {
		args []string
		want request
	}{
		{[]string{"connection", "calls", "--tenant", tid}, request{method: "GET", path: "/v1/tenants/" + tid + "/connection-calls"}},
		{[]string{"connection", "calls", "--tenant", tid, "--connection", "crm", "--service-account", sid, "--request-id", strings.Repeat("a", 32),
			"--from", "2026-01-01T00:00:00Z", "--to", "2026-01-02T00:00:00Z", "--limit", "5"},
			request{method: "GET", path: "/v1/tenants/" + tid + "/connection-calls", query: url.Values{"connection": {"crm"}, "service_account": {sid},
				"request_id": {strings.Repeat("a", 32)}, "from": {"2026-01-01T00:00:00Z"}, "to": {"2026-01-02T00:00:00Z"}, "limit": {"5"}}.Encode()}},
		{[]string{"tenant-connection", "list", "--tenant", tid}, request{method: "GET", path: platform}},
		{[]string{"tenant-connection", "get", "--tenant", tid, "crm"}, request{method: "GET", path: platform + "/crm"}},
		{[]string{"tenant-connection", "disable", "--tenant", tid, "--reason", "abuse", "crm"}, request{method: "POST", path: platform + "/crm/disable", body: `{"reason":"abuse"}`}},
		{[]string{"tenant-connection", "revoke", "--tenant", tid, "--reason", "abuse", "crm"}, request{method: "POST", path: platform + "/crm/revoke", body: `{"reason":"abuse"}`}},
		{[]string{"organization-connection", "list", "--organization", org, "--tenant", tid}, request{method: "GET", path: organization}},
		{[]string{"organization-connection", "get", "--organization", org, "--tenant", tid, "crm"}, request{method: "GET", path: organization + "/crm"}},
		{[]string{"organization-connection", "disable", "--organization", org, "--tenant", tid, "--reason", "abuse", "crm"},
			request{method: "POST", path: organization + "/crm/disable", body: `{"reason":"abuse"}`}},
		{[]string{"organization-connection", "revoke", "--organization", org, "--tenant", tid, "--reason", "abuse", "crm"},
			request{method: "POST", path: organization + "/crm/revoke", body: `{"reason":"abuse"}`}},
		// The form of the commands of the applications, the organization before the name.
		{[]string{"organization", "oauth-application", "connections", org, "crm-app"},
			request{method: "GET", path: "/v1/organizations/" + org + "/oauth-applications/crm-app/connections"}},
	}
	for _, c := range cases {
		mu.Lock()
		got = nil
		mu.Unlock()
		code, _, errs := runWith(t, environ, c.args...)
		mu.Lock()
		sent := slices.Clone(got)
		mu.Unlock()
		if code != 0 || len(sent) != 1 || sent[0] != c.want {
			t.Errorf("%v: exit %d, sent %+v, want %+v\n%s", c.args, code, sent, c.want, errs)
		}
	}
	for _, level := range [][]string{{"tenant-connection"}, {"organization-connection", "--organization", org}} {
		for _, action := range []string{"disable", "revoke"} {
			args := append([]string{level[0], action, "--tenant", tid}, level[1:]...)
			mu.Lock()
			got = nil
			mu.Unlock()
			code, _, errs := runWith(t, environ, append(args, "crm")...)
			if code != 2 || len(got) != 0 || !strings.Contains(errs, "reason") {
				t.Errorf("%s %s without a reason: exit %d, %d requests, %q", level[0], action, code, len(got), errs)
			}
		}
	}
}
