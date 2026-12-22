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
	statuses := []string{"ready", "no_credential", "disabled", "renewal_failing"}
	words := slices.Concat(brokerSchemes, oauth.Classes, statuses, brokerCodes)
	mentionsAll(t, "ADR 0100", adr0100(t), words...)
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), words...)
}

// TestBrokerRenewalBoundaries is T-R167: the ownership map has the new packages and table, the definer function is
// in the lint's list, nothing under internal/kernel names the module's table, and migration 0031 names no event type.
// The tables the module's statements name are T-R153.
func TestBrokerRenewalBoundaries(t *testing.T) {
	m := contractMap(t)
	if !slices.Contains(m.Tables[brokerName], "connection_grant") {
		t.Errorf("the ownership map does not give connection_grant to %s: %v", brokerName, m.Tables[brokerName])
	}
	mentionsAll(t, "the ownership map", read(t, "docs/architecture/ownership.yaml"), brokerDir+"/oauth", brokerDir+"/events")
	mentionsAll(t, "the lint's list of definer functions", read(t, "test/isolation/spec.go"), `"connection_grant_event"`)
	mentionsAll(t, "migration 0032", read(t, brokerDir+"/migrations/sql/0032_renewing_credentials.sql"), "connection_grant_event", "SECURITY DEFINER")
	kernel := contractSources(t, "internal/kernel")
	sql, _ := filepath.Glob(filepath.Join(root(t), "internal/kernel/store/migrations/sql/*.sql"))
	for _, f := range sql {
		kernel = append(kernel, relPath(t, f))
	}
	for _, rel := range kernel {
		if strings.Contains(read(t, rel), "connection_grant") {
			t.Errorf("%s names the module's table", rel)
		}
	}
	const types = "internal/kernel/store/migrations/sql/0031_event_types.sql"
	if found := regexp.MustCompile(`io\.pandokos\.[a-z_.]+\.v[0-9]+`).FindAllString(read(t, types), -1); len(found) != 0 {
		t.Errorf("%s names %v: the types are the modules' data", types, found)
	}
}

// TestBrokerRenewalRecord is T-R168: ADR 0100, its index entry, the amended records, the references and the guide.
func TestBrokerRenewalRecord(t *testing.T) {
	mentionsAll(t, "ADR 0100", adr0100(t), "BRK-10", "D-20", "D-21", "D-22", "D-23", "D-24", "D-25", "D-28")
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
