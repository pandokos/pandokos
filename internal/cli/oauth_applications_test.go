package cli_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestApplicationCommands is T-1776, second half: the commands of the consent and of the applications exist with
// their flags. The usage of a command is that of package flag, which writes a flag with one dash.
func TestApplicationCommands(t *testing.T) {
	for command, flags := range map[string][]string{
		"connection consent":                    {"--return-url", "--tenant"},
		"connection revoke-consent":             {"--tenant"},
		"connection applications":               {"--tenant"},
		"connection create":                     {"--application"},
		"connection update":                     {"--application"},
		"organization oauth-application list":   nil,
		"organization oauth-application get":    nil,
		"organization oauth-application set":    {"--client-secret-file", "--base-url", "--authorization-url", "--token-url", "--revocation-url", "--client-id", "--scope"},
		"organization oauth-application delete": nil,
	} {
		r := newRig(t)
		args := append(strings.Fields(command), "--help")
		code, out, errs := r.run(t, args...)
		usage := out + errs
		if code != 0 || !strings.Contains(usage, command) {
			t.Errorf("%s: exit %d, no such command", command, code)
			continue
		}
		for _, flag := range flags {
			name := strings.TrimPrefix(flag, "-")
			if !strings.Contains(usage, "  "+name+" ") && !strings.Contains(usage, "  "+name+"\n") {
				t.Errorf("%s has no %s", command, flag)
			}
		}
	}
}

func (f *fakeAPI) StartConnectionConsent(_ context.Context, in adminapi.StartConnectionConsentInput) (*adminapi.ConnectionConsent, error) {
	return pick[adminapi.ConnectionConsent](f, "startConnectionConsent"), f.rec("startConnectionConsent", in)
}

func (f *fakeAPI) RevokeConnectionConsent(_ context.Context, in adminapi.RevokeConnectionConsentInput) (*adminapi.ConnectionConsentRevoked, error) {
	return pick[adminapi.ConnectionConsentRevoked](f, "revokeConnectionConsent"), f.rec("revokeConnectionConsent", in)
}

func (f *fakeAPI) ListTenantOAuthApplications(_ context.Context, in adminapi.ListTenantOAuthApplicationsInput) (*adminapi.TenantOAuthApplicationList, error) {
	return pick[adminapi.TenantOAuthApplicationList](f, "listTenantOAuthApplications"), f.rec("listTenantOAuthApplications", in)
}

func (f *fakeAPI) ListOrganizationOAuthApplications(_ context.Context, in adminapi.ListOrganizationOAuthApplicationsInput) (*adminapi.OrganizationOAuthApplicationList, error) {
	return pick[adminapi.OrganizationOAuthApplicationList](f, "listOrganizationOAuthApplications"), f.rec("listOrganizationOAuthApplications", in)
}

func (f *fakeAPI) GetOrganizationOAuthApplication(_ context.Context, in adminapi.GetOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	return pick[adminapi.OrganizationOAuthApplication](f, "getOrganizationOAuthApplication"), f.rec("getOrganizationOAuthApplication", in)
}

func (f *fakeAPI) PutOrganizationOAuthApplication(_ context.Context, in adminapi.PutOrganizationOAuthApplicationInput) (*adminapi.OrganizationOAuthApplication, error) {
	return pick[adminapi.OrganizationOAuthApplication](f, "putOrganizationOAuthApplication"), f.rec("putOrganizationOAuthApplication", in)
}

func (f *fakeAPI) DeleteOrganizationOAuthApplication(_ context.Context, in adminapi.DeleteOrganizationOAuthApplicationInput) (*adminapi.NoContent, error) {
	return &adminapi.NoContent{}, f.rec("deleteOrganizationOAuthApplication", in)
}

// TestApplicationCommandsSend is T-1776: what each command of the consent and of the applications sends.
func TestApplicationCommandsSend(t *testing.T) {
	r := newRig(t)
	tenant := "01890000-0000-7000-8000-000000000001"
	r.f.out["startConnectionConsent"] = &adminapi.ConnectionConsent{AuthorizationURL: "https://auth.example.test/authorize?state=x"}
	planted := "planted-" + testutil.NewKey(t)
	file := testutil.WriteSecret(t, "client", planted)

	out, _ := mustRun(t, r, "connection", "consent", "crm", "--tenant", tenant, "--return-url", "https://app.example.test/done", "-o", "json")
	if !strings.Contains(out, `"authorization_url"`) {
		t.Errorf("connection consent printed %q", out)
	}
	mustRun(t, r, "connection", "revoke-consent", "crm", "--tenant", tenant)
	mustRun(t, r, "connection", "applications", "--tenant", tenant)
	mustRun(t, r, "connection", "create", "crm", "--tenant", tenant, "--scheme", "oauth2_authorization_code", "--application", "crm-app")
	mustRun(t, r, "connection", "update", "crm", "--tenant", tenant, "--scheme", "oauth2_authorization_code", "--application", "mail-app")
	mustRun(t, r, "organization", "oauth-application", "list", "acme")
	mustRun(t, r, "organization", "oauth-application", "get", "acme", "crm-app")
	out, errs := mustRun(t, r, "organization", "oauth-application", "set", "acme", "crm-app", "--base-url", "https://api.example.test",
		"--authorization-url", "https://auth.example.test/authorize", "--token-url", "https://auth.example.test/token",
		"--revocation-url", "https://auth.example.test/revoke", "--client-id", "c", "--client-secret-file", file,
		"--scope", "read", "--scope", "write", "--param", "prompt=consent")
	if strings.Contains(out+errs, planted) {
		t.Error("the client secret was printed")
	}
	mustRun(t, r, "organization", "oauth-application", "delete", "acme", "crm-app")

	want := map[string]any{
		"startConnectionConsent": adminapi.StartConnectionConsentInput{Tenant: tenant, Connection: "crm",
			Body: adminapi.ConnectionConsentStart{ReturnURL: "https://app.example.test/done"}},
		"revokeConnectionConsent":     adminapi.RevokeConnectionConsentInput{Tenant: tenant, Connection: "crm"},
		"listTenantOAuthApplications": adminapi.ListTenantOAuthApplicationsInput{Tenant: tenant},
		"createConnection": adminapi.CreateConnectionInput{Tenant: tenant, Body: adminapi.ConnectionCreate{Name: "crm", Enabled: true,
			Scheme: adminapi.ConnectionScheme{Type: "oauth2_authorization_code", Application: "crm-app"}}},
		"updateConnection": adminapi.UpdateConnectionInput{Tenant: tenant, Connection: "crm", Body: adminapi.ConnectionUpdate{
			Scheme: adminapi.Some(adminapi.ConnectionScheme{Type: "oauth2_authorization_code", Application: "mail-app"})}},
		"listOrganizationOAuthApplications": adminapi.ListOrganizationOAuthApplicationsInput{Organization: "acme"},
		"getOrganizationOAuthApplication":   adminapi.GetOrganizationOAuthApplicationInput{Organization: "acme", Name: "crm-app"},
		"putOrganizationOAuthApplication": adminapi.PutOrganizationOAuthApplicationInput{Organization: "acme", Name: "crm-app",
			Body: adminapi.OrganizationOAuthApplicationPut{BaseURL: "https://api.example.test", AuthorizationURL: "https://auth.example.test/authorize",
				TokenURL: "https://auth.example.test/token", RevocationURL: "https://auth.example.test/revoke", ClientID: "c",
				ClientSecret: planted, Scopes: []string{"read", "write"}, AuthorizationParams: map[string]string{"prompt": "consent"}, Enabled: true}},
		"deleteOrganizationOAuthApplication": adminapi.DeleteOrganizationOAuthApplicationInput{Organization: "acme", Name: "crm-app"},
	}
	for id, in := range want {
		calls := r.f.calls(id)
		if len(calls) != 1 || !reflect.DeepEqual(calls[0], in) {
			t.Errorf("%s: sent %+v, want %+v", id, calls, in)
		}
	}
}
