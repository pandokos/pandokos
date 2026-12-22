package cli_test

import (
	"context"
	"encoding/json"
	"reflect"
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
