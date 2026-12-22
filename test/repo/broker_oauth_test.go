package repo

// The tests of sprint 15.3, first half, that read the repository: T-R166, T-R167 and T-R168 (T-R165 is
// TestBrokerHandlesOneSecret).

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/application"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
)

// adr0100 is the text of the record of the renewing credentials, empty when it is not there.
func adr0100(t *testing.T) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr/0100-*.md"))
	if len(files) != 1 {
		t.Errorf("%d files of ADR 0100, want 1", len(files))
		return ""
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBrokerRenewalLists is T-R166: the scheme types, the failure classes, the statuses and the codes are in ADR 0100
// and in the guide, name for name.
func TestBrokerRenewalLists(t *testing.T) {
	if len(oauth.Classes) == 0 {
		t.Fatal("oauth has no list of failure classes")
	}
	statuses := []string{"ready", "no_credential", "disabled", "renewal_failing", "consent_required"}
	words := slices.Concat(brokerSchemes, oauth.Classes, statuses, brokerCodes)
	mentionsAll(t, "ADR 0100", adr0100(t), words...)
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), words...)

	// Second half: the refused parameters and the outcomes of a return and of a revocation.
	if len(application.RefusedParams) == 0 || len(call.ConsentOutcomes) == 0 || len(call.RevocationOutcomes) == 0 {
		t.Fatal("a list of the second half is empty")
	}
	second := slices.Concat(application.RefusedParams, call.ConsentOutcomes, call.RevocationOutcomes)
	mentionsAll(t, "ADR 0100", adr0100(t), second...)
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), second...)
}

// TestBrokerRenewalBoundaries is T-R167: the ownership map has the new packages and table, the definer function is
// in the lint's list, nothing under internal/kernel names the module's table, and migration 0031 names no event type.
// The tables the module's statements name are T-R153.
func TestBrokerRenewalBoundaries(t *testing.T) {
	m := contractMap(t)
	for _, table := range []string{"connection_grant", "connection_consent", "connection_revocation", "organization_oauth_application"} {
		if !slices.Contains(m.Tables[brokerName], table) {
			t.Errorf("the ownership map does not give %s to %s: %v", table, brokerName, m.Tables[brokerName])
		}
	}
	if !slices.Contains(m.Tables["kernel"], "organization_secret") {
		t.Error("the ownership map does not give organization_secret to the kernel")
	}
	mentionsAll(t, "the ownership map", read(t, "docs/architecture/ownership.yaml"), brokerDir+"/oauth", brokerDir+"/events")
	mentionsAll(t, "the lint's list of definer functions", read(t, "test/isolation/spec.go"), `"connection_grant_event"`,
		`"tenant_oauth_applications"`, `"tenant_oauth_application"`, `"oauth_application_client"`, `"connection_consent_take"`,
		`"connection_consent_record"`, `"connection_grant_revoke"`, `"connection_revocation_take"`, `"connection_revocation_finish"`,
		`"connection_hygiene"`)
	mentionsAll(t, "migration 0032", read(t, brokerDir+"/migrations/sql/0032_renewing_credentials.sql"), "connection_grant_event", "SECURITY DEFINER")
	kernel := contractSources(t, "internal/kernel")
	sql, _ := filepath.Glob(filepath.Join(root(t), "internal/kernel/store/migrations/sql/*.sql"))
	for _, f := range sql {
		kernel = append(kernel, relPath(t, f))
	}
	for _, rel := range kernel {
		for _, table := range []string{"connection_grant", "connection_consent", "connection_revocation", "organization_oauth_application"} {
			// The generated API names the permissions of the operations, which begin with the table's name.
			if strings.Contains(strings.ReplaceAll(read(t, rel), "organization_oauth_application:", ""), table) {
				t.Errorf("%s names the module's table %s", rel, table)
			}
		}
	}
	const types = "internal/kernel/store/migrations/sql/0031_event_types.sql"
	if found := regexp.MustCompile(`io\.pandokos\.[a-z_.]+\.v[0-9]+`).FindAllString(read(t, types), -1); len(found) != 0 {
		t.Errorf("%s names %v: the types are the modules' data", types, found)
	}
}

// TestBrokerRenewalRecord is T-R168: ADR 0100, its index entry, the amended records, the references and the guide.
func TestBrokerRenewalRecord(t *testing.T) {
	mentionsAll(t, "ADR 0100", adr0100(t), "BRK-10", "D-20", "D-21", "D-22", "D-23", "D-24", "D-25", "D-28",
		"D-3", "D-4", "D-6", "D-8", "D-14", "D-15", "D-30")
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), "application", "consent", "revocation")
	if !strings.Contains(read(t, "docs/adr/README.md"), "](0100-") {
		t.Error("the index of the ADRs does not list 0100")
	}
	// The records that ADR 0100 says it amends name it; which they are is read from its head.
	amended := regexp.MustCompile(`(?im)^.*amends.*$`).FindAllString(adr0100(t), -1)
	numbers := regexp.MustCompile(`\b0\d{3}\b`).FindAllString(strings.Join(amended, " "), -1)
	if len(numbers) == 0 {
		t.Error("ADR 0100 names no record it amends")
	}
	for _, n := range numbers {
		if n == "0100" {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr", n+"-*.md"))
		if len(files) != 1 {
			t.Errorf("%d files of ADR %s", len(files), n)
			continue
		}
		if !strings.Contains(read(t, relPath(t, files[0])), "0100") {
			t.Errorf("ADR %s is amended by ADR 0100 and does not name it", n)
		}
	}
	mentionsAll(t, "the metrics reference", read(t, "docs/reference/metrics.md"), "pandokos.broker.token.duration",
		"pandokos.broker.grant", "pandokos.broker.token.outcome")
	mentionsAll(t, "the log reference", read(t, "docs/reference/logs.md"), "token request", "grant", "settled")
	mentionsAll(t, "the configuration reference", read(t, "docs/operations/configuration.md"),
		"credential-broker.oauth.token_timeout", "PANDOKOS_CREDENTIAL_BROKER_OAUTH_TOKEN_TIMEOUT")
	mentionsAll(t, "the event reference", read(t, "docs/reference/events.md"), "io.pandokos.connection.renewal_failed.v1")
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), "oauth2_client_credentials",
		"token_url", "client_id", "client_auth", "renewal_failing", "renewal_failed")
}

// TestOrganizationSecretLists is T-R169: the lists of an organization's sealed values all name organization_secret;
// every table whose rows name a version of the organization's key is kept by the retirement of a version and by
// the erasure.
func TestOrganizationSecretLists(t *testing.T) {
	sql, _ := filepath.Glob(filepath.Join(root(t), "internal/kernel/store/migrations/sql/*.sql"))
	slices.Sort(sql)
	latest := map[string]string{}
	referencing := []string{"organization_secret"}
	body := regexp.MustCompile(`(?s)CREATE (?:OR REPLACE )?FUNCTION pandokos\.(organization_kek_retire|organization_erase)\(.*?\n\$\$;`)
	table := regexp.MustCompile(`(?s)CREATE TABLE pandokos\.([a-z_]+) \((.*?)\n\);`)
	for _, f := range sql {
		text := read(t, relPath(t, f))
		for _, m := range body.FindAllStringSubmatch(text, -1) {
			latest[m[1]] = m[0]
		}
		for _, m := range table.FindAllStringSubmatch(text, -1) {
			if strings.Contains(m[2], "REFERENCES pandokos.organization_kek ") && !slices.Contains(referencing, m[1]) {
				referencing = append(referencing, m[1])
			}
		}
	}
	if len(referencing) < 3 {
		t.Fatalf("the tables that name a version of the key are %v", referencing)
	}
	for _, name := range referencing {
		for _, function := range []string{"organization_kek_retire", "organization_erase"} {
			if !strings.Contains(latest[function], "pandokos."+name) {
				t.Errorf("%s does not name %s", function, name)
			}
		}
	}
	for _, rel := range []string{"internal/kernel/move/inventory.go", "internal/kernel/move/rewrap.go", "deploy/postgres/recover-lost-kek.sql"} {
		if !strings.Contains(read(t, rel), "organization_secret") {
			t.Errorf("%s does not name organization_secret", rel)
		}
	}
	mentionsAll(t, "the rotation's pass", read(t, "internal/kernel/vault/rewrap.go"), "ResealOrganizationSecrets")
}
