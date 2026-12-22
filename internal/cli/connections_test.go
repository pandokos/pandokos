package cli_test

import (
	"context"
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
