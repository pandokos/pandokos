//go:build idp

// The tests of identity by level against real providers (T-1529, T-1530, T-1531). They run in sprint 13.2 part D: the
// commands and flags of the organization commands are those of the plan (part C9), and the old tests of tenant
// issuers in idp_test.go and binding_test.go are rewritten there to the same shapes.
package idp

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const keycloakClaim = "pandokos_org"

// organization makes an organization with a tenant, a credential and an inference service account of the tenant.
func (g *gw) organization(name string) (org string, tn tenant) {
	g.t.Helper()
	g.upstream()
	tn = g.tenant(name)
	return name + "-org", tn
}

// adminCall reads a path of the administration listener with a bearer token.
func (g *gw) adminCall(token, path string) int {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+g.admin+path, nil)
	if err != nil {
		g.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// organizationIssuer registers a provider in an organization and returns its ID.
func (g *gw) organizationIssuer(org, name, issuer, audience string, extra ...string) string {
	g.t.Helper()
	args := append([]string{"organization-issuer", "create", "--organization", org, "--name", name, "--issuer", issuer, "--audience", audience}, extra...)
	return g.id(g.cli(g.organizationKey(org), args...))
}

// T-1529 is Keycloak with an organization issuer: a client-credentials token with no custom claim authenticates a
// tenant account; a second mapping of the same client is refused; the token of a mapped client of an organization
// account reads on the administration listener.
func TestKeycloakOrganizationIssuer(t *testing.T) {
	g := start(t, nil, nil, "PANDOKOS_TOKENS_ADMIN_LISTENER=true")
	org, tn := g.organization("kc-identity")
	client := env["PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A"]
	issuer := g.organizationIssuer(org, "keycloak", env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"], keycloakAudience, "--subject-claim", "azp")
	g.mapIdentity(tn, issuer, client)

	tok := keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_A")
	if s := g.call(tok); s != 200 {
		t.Fatalf("the token of a mapped client with no tenant claim configured: %d", s)
	}
	wantToken(t, g.waitUsage(tn.id, 1)[0], tn)

	// The claim the realm adds is not read for an organization issuer: a registration without a tenant claim works.
	if _, claims := segments(t, tok); claims[keycloakClaim] == nil {
		t.Log("the realm sends no " + keycloakClaim + " for this client")
	}

	// The same client cannot be mapped twice onto the accounts of an organization: the second mapping, by another
	// tenant of the organization, is refused.
	other := g.tenantIn(org, "kc-identity-second")
	if out, err := tryCLI(g, other.admin, "subject-mapping", "create", "--tenant", other.id, "--issuer", issuer, "--subject", client, "--service-account", other.sa); err == nil {
		t.Errorf("a second mapping of the same subject was accepted:\n%s", out)
	}
	if s := g.call(keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_B", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_B")); s != 401 {
		t.Errorf("an unmapped client: %d, want 401", s)
	}

	// An organization account with a role on the organization reads on the administration listener.
	orgKey := g.organizationKey(org)
	adminAccount := g.id(g.cli(orgKey, "organization-service-account", "create", "--organization", org, "--role", "organization-admin", "organization-reader"))
	g.cli(orgKey, "organization-subject-mapping", "create", "--organization", org, "--issuer", issuer, "--subject", env["PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_B"], "--service-account", adminAccount)
	tokB := keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_B", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_B")
	if s := g.adminCall(tokB, "/v1/organizations/"+org+"/tenants"); s != 200 {
		t.Errorf("the token of an organization account on the administration listener: %d", s)
	}
	if s := g.adminCall(tok, "/v1/organizations/"+org+"/tenants"); s != 403 {
		t.Errorf("the token of an inference account on the administration listener: %d, want 403", s)
	}
}

// T-1530 is authentik and Hydra with an organization issuer and a tenant account, and no scope mapping that carries a
// tenant claim: the realm of the provider is not configured for pandokos beyond the audience.
// It also carries T-607: Authentik, which v0.1 tested on a platform issuer with a tenant claim, now behind an
// organization issuer.
func TestAuthentikAndHydraOrganizationIssuer(t *testing.T) {
	g := start(t, nil, nil)
	org, tn := g.organization("hydra-identity")
	hydraIssuer := g.organizationIssuer(org, "hydra", env["PANDOKOS_TEST_IDP_HYDRA_ISSUER"], hydraAudience)
	g.mapIdentity(tn, hydraIssuer, env["PANDOKOS_TEST_IDP_HYDRA_CLIENT_TENANT"])
	hydra := hydraToken(t, "PANDOKOS_TEST_IDP_HYDRA_CLIENT_TENANT", "PANDOKOS_TEST_IDP_HYDRA_SECRET_TENANT", hydraAudience)
	if s := g.call(hydra); s != 200 {
		t.Fatalf("the Hydra token of a mapped client: %d", s)
	}
	wantToken(t, g.waitUsage(tn.id, 1)[0], tn)
	if s := g.call(hydraToken(t, "PANDOKOS_TEST_IDP_HYDRA_CLIENT_UNMAPPED", "PANDOKOS_TEST_IDP_HYDRA_SECRET_UNMAPPED", hydraAudience)); s != 401 {
		t.Errorf("an unmapped Hydra client: %d, want 401", s)
	}

	g2 := start(t, nil, nil)
	org2, tn2 := g2.organization("authentik-identity")
	authentikIssuer := g2.organizationIssuer(org2, "authentik", env["PANDOKOS_TEST_IDP_AUTHENTIK_ISSUER"], authentikAudience)
	g2.mapIdentity(tn2, authentikIssuer, env["PANDOKOS_TEST_IDP_AUTHENTIK_USER_A"])
	tok := authentikToken(t, "PANDOKOS_TEST_IDP_AUTHENTIK_USER_A", "PANDOKOS_TEST_IDP_AUTHENTIK_SECRET_A")
	if _, claims := segments(t, tok); claims[keycloakClaim] != nil {
		t.Errorf("the authentik token carries %s: the provider must not be set up for a tenant claim", keycloakClaim)
	}
	if s := g2.call(tok); s != 200 {
		t.Fatalf("the authentik token of a mapped service account: %d", s)
	}
	wantToken(t, g2.waitUsage(tn2.id, 1)[0], tn2)
	if s := g2.call(authentikToken(t, "PANDOKOS_TEST_IDP_AUTHENTIK_USER_UNMAPPED", "PANDOKOS_TEST_IDP_AUTHENTIK_SECRET_UNMAPPED")); s != 401 {
		t.Errorf("an unmapped authentik subject: %d, want 401", s)
	}
}

// T-1531 is Keycloak with a platform issuer and a platform service account on the administration listener, and one
// legacy scenario: the platform issuer of v0.4, with the tenant claim pandokos_org, listing a tenant, keeps working
// until it is converted.
func TestKeycloakPlatformServiceAccount(t *testing.T) {
	g := start(t, nil, nil, "PANDOKOS_TOKENS_ADMIN_LISTENER=true")
	boot := g.bootstrap()
	issuer := g.id(g.cli(boot, "platform-issuer", "create", "--name", "keycloak-platform", "--issuer", env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"],
		"--audience", keycloakAudience, "--subject-claim", "azp"))
	account := g.id(g.cli(boot, "platform-service-account", "create", "--role", "platform-auditor", "platform-reader"))
	g.cli(boot, "platform-subject-mapping", "create", "--issuer", issuer, "--subject", env["PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A"], "--service-account", account)

	tok := keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_A")
	if s := g.adminCall(tok, "/v1/tenants"); s != 200 {
		t.Errorf("the token of a platform service account on the administration listener: %d", s)
	}
	if s := g.call(tok); s != 401 {
		t.Errorf("the token of a platform service account on the inference listener: %d, want 401", s)
	}
	if s := g.adminCall(keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_B", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_B"), "/v1/tenants"); s != 401 {
		t.Errorf("an unmapped client on the administration listener: %d, want 401", s)
	}

	// The legacy scenario: the registration of v0.4 (tenant claim pandokos_org, a listed tenant, a mapping) still
	// authenticates, and is reported by `platform-issuer legacy`.
	g2 := start(t, nil, nil)
	legacyKeycloak(g2)
	if s := g2.call(keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_A")); s != 200 {
		t.Errorf("the legacy platform issuer: %d", s)
	}
	if out := g2.cli(g2.bootstrap(), "platform-issuer", "legacy"); !strings.Contains(out, "keycloak") {
		t.Errorf("the legacy platform issuer is not listed:\n%s", out)
	}
}

// tryCLI runs a command of the CLI and returns its error instead of failing.
func tryCLI(g *gw, keyFile string, args ...string) (string, error) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PANDOKOS_CLI_SERVER=http://" + g.admin, "PANDOKOS_CLI_KEY_FILE=" + keyFile}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
