package repo

// The tests of sprint 15.1 that read the repository: the second module against the contract (its statements,
// migrations, operations, the handling of a secret, the linter) and the record.

import (
	"go/ast"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

const (
	brokerName = "credential-broker"
	brokerDir  = "internal/modules/credentialbroker"
)

var (
	brokerTableNames = []string{"connection", "connection_call", "connection_consent", "connection_credential", "connection_grant", "connection_revocation",
		"connection_service_account", "organization_oauth_application"}
	// The functions of the database that a statement of the broker may call.
	brokerFunctions = []string{"uuid_v7", "tenant_organization_id", "tenant_oauth_applications", "tenant_oauth_application", "oauth_application_client",
		"connection_consent_record", "connection_grant_revoke", "connection_revocation_take",
		"connection_revocation_finish", "connection_hygiene", "organization_oauth_application_connections"}
	brokerPermissions = []string{"connection:read", "connection:write", "connection:rotate", "connection:delete", "connection:use",
		"organization_oauth_application:read", "organization_oauth_application:write", "connection_call:read",
		"tenant_connection:read", "tenant_connection:revoke", "organization_connection:read", "organization_connection:revoke"}
	brokerOperations = map[string]string{
		"listConnections": "connection:read", "createConnection": "connection:write", "getConnection": "connection:read",
		"updateConnection": "connection:write", "deleteConnection": "connection:delete",
		"writeConnectionCredential": "connection:rotate", "revokeConnectionCredential": "connection:delete",
		"startConnectionConsent": "connection:rotate", "revokeConnectionConsent": "connection:delete",
		"listTenantOAuthApplications": "connection:read", "listOrganizationOAuthApplications": "organization_oauth_application:read",
		"getOrganizationOAuthApplication": "organization_oauth_application:read", "putOrganizationOAuthApplication": "organization_oauth_application:write",
		"deleteOrganizationOAuthApplication": "organization_oauth_application:write",
		"listConnectionCalls":                "connection_call:read", "listOrganizationOAuthApplicationConnections": "organization_connection:read",
		"listTenantConnections": "tenant_connection:read", "getTenantConnection": "tenant_connection:read",
		"disableTenantConnection": "tenant_connection:revoke", "revokeTenantConnection": "tenant_connection:revoke",
		"listOrganizationTenantConnections": "organization_connection:read", "getOrganizationTenantConnection": "organization_connection:read",
		"disableOrganizationTenantConnection": "organization_connection:revoke", "revokeOrganizationTenantConnection": "organization_connection:revoke",
	}
	brokerActions = []string{"connection.create", "connection.update", "connection.delete", "connection_credential.write", "connection_credential.revoke",
		"connection_consent.start", "connection_consent.complete", "connection_consent.revoke", "connection_consent.revoke_service",
		"organization_oauth_application.create", "organization_oauth_application.update", "organization_oauth_application.delete",
		"connection.disable", "connection.revoke"}
	brokerSchemes = []string{"api_key_header", "bearer", "basic", "oauth2_client_credentials", "oauth2_authorization_code"}
)

// TestBrokerMatchesTheMap is T-R152 (T-R138 extended to the broker): the list of the binary and the ownership map
// agree on the number of modules and on the broker's name, package, tables and permission owners; a module's New is called in non-test files by
// internal/composition only (checked by TestModuleMatchesTheMap).
func TestBrokerMatchesTheMap(t *testing.T) {
	m := contractMap(t)
	mods := contractModules()
	if len(mods) != 3 || len(m.Modules) != 3 {
		t.Fatalf("the list has %d modules and the map %d, want 3 each", len(mods), len(m.Modules))
	}
	b := mods[1]
	if b.Name != brokerName || b.Package != "credentialbroker" || m.Modules[1].Name != brokerName || m.Modules[1].Package != b.Package {
		t.Errorf("the second module is %s in %s, the map says %s in %s", b.Name, b.Package, m.Modules[1].Name, m.Modules[1].Package)
	}
	mapped := slices.Clone(m.Tables[brokerName])
	sort.Strings(mapped)
	if !slices.Equal(mapped, brokerTableNames) || !slices.Equal(b.Tables, brokerTableNames) {
		t.Errorf("the tables: the map %v, Tables() %v, want %v", mapped, b.Tables, brokerTableNames)
	}
	if len(b.PermissionOwners) != len(brokerPermissions) {
		t.Errorf("%d permissions, want %d", len(b.PermissionOwners), len(brokerPermissions))
	}
	owners := contractPermissionOwners()
	for _, p := range brokerPermissions {
		if owners[p] != brokerName {
			t.Errorf("the permission %s is owned by %q in the catalogue", p, owners[p])
		}
	}
	for _, rel := range contractSources(t, "cmd", "internal", "test") {
		ast.Inspect(contractParse(t, rel, 0), func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "New" {
					if id, ok := s.X.(*ast.Ident); ok && (id.Name == "llmgateway" || id.Name == "credentialbroker" || id.Name == "pseudonymization") && !strings.HasPrefix(rel, "internal/composition/") {
						t.Errorf("%s calls %s.New: only internal/composition does", rel, id.Name)
					}
				}
			}
			return true
		})
	}
}

// brokerSQL are the statements of the module: its query files and the SQL literals of its non-test Go files.
func brokerSQL(t *testing.T) (queries, all []string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root(t), brokerDir, "queries/sql/*.sql"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		queries = append(queries, regexp.MustCompile(`(?m)^-- name:`).Split(string(b), -1)[1:]...)
	}
	all = slices.Clone(queries)
	for _, rel := range contractSources(t, brokerDir) {
		ast.Inspect(contractParse(t, rel, 0), func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind.String() == "STRING" {
				if s := strings.Trim(l.Value, "`\""); reSQLStart.MatchString(s) {
					all = append(all, s)
				}
			}
			return true
		})
	}
	return queries, all
}

// TestBrokerStatements is T-R153: the module has statements, they name no table but its own, and the read list of
// T-R139 is unchanged.
func TestBrokerStatements(t *testing.T) {
	queries, all := brokerSQL(t)
	if len(queries) == 0 {
		t.Fatalf("%s/queries/sql has no statement", brokerDir)
	}
	if files, _ := filepath.Glob(filepath.Join(root(t), brokerDir, "queries/sql/*.sql")); len(files) != 5 {
		t.Errorf("%d query files, want 5", len(files))
	}
	named := map[string]bool{}
	for _, s := range all {
		for _, g := range reTableRef.FindAllStringSubmatch(s, -1) {
			named[g[1]] = true
			if !slices.Contains(brokerTableNames, g[1]) && !slices.Contains(brokerFunctions, g[1]) {
				t.Errorf("a statement of the broker names pandokos.%s:\n%s", g[1], s)
			}
		}
	}
	for _, tbl := range brokerTableNames {
		if !named[tbl] {
			t.Errorf("no statement of the module names %s", tbl)
		}
	}
	if want := []string{"identity_mapping", "tenant", "virtual_key"}; !slices.Equal(moduleMayRead, want) {
		t.Errorf("the read list is %v, want %v", moduleMayRead, want)
	}
}

// TestBrokerMigrations is T-R154: one sequence without a gap over three directories, 0028, 0030, 0032, 0034, 0035, 0037 and 0038 in the broker's and 0029, 0031,
// 0033 and 0036 in the kernel's, and
// sqlc.yaml with three entries that share one schema list.
func TestBrokerMigrations(t *testing.T) {
	files := contractReadMigrations(t, contractMap(t))
	versions := map[int]string{}
	for _, f := range files {
		versions[f.version] = f.owner + "/" + f.name
	}
	for v := 1; v <= 38; v++ {
		if versions[v] == "" {
			t.Errorf("version %d has no file", v)
		}
	}
	if got := versions[28]; got != brokerName+"/0028_connections.sql" {
		t.Errorf("version 28 is %q, want %s/0028_connections.sql", got, brokerName)
	}
	if got := versions[29]; got != "kernel/0029_role_names.sql" {
		t.Errorf("version 29 is %q, want kernel/0029_role_names.sql", got)
	}
	if got := versions[30]; got != brokerName+"/0030_connection_calls.sql" {
		t.Errorf("version 30 is %q, want %s/0030_connection_calls.sql", got, brokerName)
	}
	if got := versions[31]; got != "kernel/0031_event_types.sql" {
		t.Errorf("version 31 is %q, want kernel/0031_event_types.sql", got)
	}
	if got := versions[32]; got != brokerName+"/0032_renewing_credentials.sql" {
		t.Errorf("version 32 is %q, want %s/0032_renewing_credentials.sql", got, brokerName)
	}
	if got := versions[33]; got != "kernel/0033_organization_secrets.sql" {
		t.Errorf("version 33 is %q, want kernel/0033_organization_secrets.sql", got)
	}
	if got := versions[34]; got != brokerName+"/0034_oauth_applications.sql" {
		t.Errorf("version 34 is %q, want %s/0034_oauth_applications.sql", got, brokerName)
	}
	if got := versions[35]; got != brokerName+"/0035_connection_lifecycle.sql" {
		t.Errorf("version 35 is %q, want %s/0035_connection_lifecycle.sql", got, brokerName)
	}
	if got := versions[36]; got != "kernel/0036_organization_tenants.sql" {
		t.Errorf("version 36 is %q, want kernel/0036_organization_tenants.sql", got)
	}
	if got := versions[37]; got != brokerName+"/0037_application_connections.sql" {
		t.Errorf("version 37 is %q, want %s/0037_application_connections.sql", got, brokerName)
	}
	if got := versions[38]; got != brokerName+"/0038_connection_call_methods.sql" {
		t.Errorf("version 38 is %q, want %s/0038_connection_call_methods.sql", got, brokerName)
	}
	var conf struct {
		SQL []struct {
			Schema  []string `yaml:"schema"`
			Queries string   `yaml:"queries"`
		} `yaml:"sql"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "sqlc.yaml")), &conf); err != nil {
		t.Fatal(err)
	}
	if len(conf.SQL) != 4 {
		t.Fatalf("sqlc.yaml has %d entries, want 4", len(conf.SQL))
	}
	var queries []string
	for _, e := range conf.SQL {
		queries = append(queries, e.Queries)
		if !slices.Equal(e.Schema, conf.SQL[0].Schema) || !slices.Contains(e.Schema, brokerDir+"/migrations/sql") || len(e.Schema) != 4 {
			t.Errorf("the schema list of %s is %v", e.Queries, e.Schema)
		}
	}
	if !slices.Contains(queries, brokerDir+"/queries/sql") {
		t.Errorf("sqlc.yaml generates no statement of %s: %v", brokerDir, queries)
	}
}

// TestBrokerOperations is T-R155: the tags of connections and of their oversight are the broker's, its operations name
// their permissions, and the module's server implements exactly them.
func TestBrokerOperations(t *testing.T) {
	ops, tagOwner, _ := operationsOfDocument(t)
	tags := []string{"connections", "tenant-connections", "organization-connections"}
	for _, tag := range tags {
		if tagOwner[tag] != brokerName {
			t.Errorf("the tag %s has the owner %q", tag, tagOwner[tag])
		}
	}
	got := map[string]string{}
	for id, op := range ops {
		if tagOwner[op.Tag] == brokerName {
			if !slices.Contains(tags, op.Tag) {
				t.Errorf("%s has the tag %s", id, op.Tag)
			}
			got[id] = op.Permission
		}
	}
	for id, perm := range brokerOperations {
		if got[id] != perm {
			t.Errorf("the document: %s has the permission %q, want %q", id, got[id], perm)
		}
	}
	if len(got) != len(brokerOperations) {
		t.Errorf("the document has %d operations of the broker, want %d", len(got), len(brokerOperations))
	}
	var generated []string
	for _, op := range adminapi.Operations {
		if op.Owner == brokerName {
			generated = append(generated, op.ID)
		}
	}
	var want, methods []string
	for id := range brokerOperations {
		want = append(want, id)
		methods = append(methods, contractPascal(id))
	}
	sort.Strings(want)
	sort.Strings(generated)
	if !slices.Equal(generated, want) {
		t.Errorf("adminapi.Operations of the broker are %v, want %v", generated, want)
	}
	methods = append(methods, "Part")
	sort.Strings(methods)
	if have := contractMethods(t, brokerDir+"/cbadmin", "Server"); !slices.Equal(have, methods) {
		t.Errorf("cbadmin.Server has the methods %v, want %v", have, methods)
	}
}

// brokerMoveCheck is the one file of the module that is handed a data key: what the move opens of a bundle,
// offline, without an unsealer.
const brokerMoveCheck = brokerDir + "/movecheck.go"

// TestBrokerHandlesOneSecret is T-R156, extended as T-R161 and T-R165: under the module, Reveal is called by
// connection.CheckSecret, the function of the brokered call that injects the credential and the functions of oauth
// that write a request; the package call is the only one that opens sealed values; a sealer is made by Register and
// call only; oauth imports neither the store nor the vault; no file imports a cryptographic package or names a data
// key.
func TestBrokerHandlesOneSecret(t *testing.T) {
	var reveals, unsealers, sealers []string
	for _, rel := range contractSources(t, brokerDir) {
		f := contractParse(t, rel, 0)
		for _, p := range contractImports(f) {
			dir := filepath.ToSlash(filepath.Dir(rel))
			if (dir == brokerDir+"/oauth" || dir == brokerDir+"/application") && (strings.HasSuffix(p, "/internal/kernel/store") || strings.HasSuffix(p, "/internal/kernel/vault")) {
				t.Errorf("%s imports %s", rel, p)
			}
			// The brokered call hands the certificates of the caller's connection to the authenticator.
			// The state and the verifier of a consent are drawn by oauth.
			if p == "crypto/x509" && dir == brokerDir+"/call" || p == "crypto/rand" && dir == brokerDir+"/oauth" {
				continue
			}
			if p == "crypto" || strings.HasPrefix(p, "crypto/") && p != "crypto/sha256" || strings.HasPrefix(p, "golang.org/x/crypto") {
				t.Errorf("%s imports %s", rel, p)
			}
		}
		for _, d := range f.Decls {
			name := ""
			if fn, ok := d.(*ast.FuncDecl); ok {
				name = fn.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					switch x.Sel.Name {
					case "Reveal":
						reveals = append(reveals, filepath.ToSlash(filepath.Dir(rel))+"."+name)
					case "NewSealer":
						sealers = append(sealers, filepath.ToSlash(filepath.Dir(rel)))
					case "NewUnsealer":
						unsealers = append(unsealers, filepath.ToSlash(filepath.Dir(rel)))
					case "NewDataKey", "DataKey":
						if x.Sel.Name == "DataKey" && filepath.ToSlash(rel) == brokerMoveCheck {
							break
						}
						t.Errorf("%s names a data key (%s)", rel, x.Sel.Name)
					}
				case *ast.BasicLit:
					if strings.Contains(x.Value, "tenant_data_key") {
						t.Errorf("%s names the table of data keys", rel)
					}
				}
				return true
			})
		}
	}
	slices.Sort(reveals)
	reveals = slices.Compact(reveals)
	// The functions of oauth that write a request are do and those that call it; the challenge of a verifier is
	// made there too.
	written := 0
	reveals = slices.DeleteFunc(reveals, func(r string) bool {
		if !slices.Contains([]string{"do", "ClientCredentials", "Exchange", "Refresh", "Revoke", "Challenge"}, strings.TrimPrefix(r, brokerDir+"/oauth.")) {
			return false
		}
		written++
		return true
	})
	if written == 0 {
		t.Error("no function of oauth that writes a request calls Reveal")
	}
	if want := []string{brokerDir + "/call.inject", brokerDir + "/connection.CheckSecret"}; !slices.Equal(reveals, want) {
		t.Errorf("beside the requests of oauth, Reveal is called by %v, want %v", reveals, want)
	}
	for _, dir := range sealers {
		if dir != brokerDir && dir != brokerDir+"/call" {
			t.Errorf("vault.NewSealer is named in %s", dir)
		}
	}
	if !slices.Contains(sealers, brokerDir) {
		t.Errorf("Register makes no sealer: %v", sealers)
	}
	slices.Sort(unsealers)
	if want := []string{brokerDir + "/call"}; !slices.Equal(slices.Compact(unsealers), want) {
		t.Errorf("vault.NewUnsealer is named in %v, want %v", unsealers, want)
	}
}

// TestBrokerLinterRules is T-R157: the linter keeps the two modules apart, in both directions.
func TestBrokerLinterRules(t *testing.T) {
	var conf struct {
		Linters struct {
			Settings struct {
				Depguard struct {
					Rules map[string]struct {
						Files []string `yaml:"files"`
						Allow []string `yaml:"allow"`
						Deny  []struct {
							Pkg string `yaml:"pkg"`
						} `yaml:"deny"`
					} `yaml:"rules"`
				} `yaml:"depguard"`
			} `yaml:"settings"`
		} `yaml:"linters"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".golangci.yml")), &conf); err != nil {
		t.Fatal(err)
	}
	rules := conf.Linters.Settings.Depguard.Rules
	const modules = "github.com/pandokos/pandokos/internal/modules"
	for name, dir := range map[string]string{"llm-gateway-imports-no-other-module": "llmgateway", "credential-broker-imports-no-other-module": "credentialbroker"} {
		r, ok := rules[name]
		if !ok {
			t.Errorf(".golangci.yml has no rule %s", name)
			continue
		}
		if !slices.Contains(r.Files, "**/internal/modules/"+dir+"/**") || !slices.Equal(r.Allow, []string{modules + "/" + dir}) || len(r.Deny) != 1 || r.Deny[0].Pkg != modules {
			t.Errorf("%s: files %v, allow %v, deny %v", name, r.Files, r.Allow, r.Deny)
		}
	}
}

// TestBrokerRecord is T-R158: ADR 0098 and the references of the module.
func TestBrokerRecord(t *testing.T) {
	adrs, _ := filepath.Glob(filepath.Join(root(t), "docs/adr/0098-*.md"))
	if len(adrs) != 1 {
		t.Errorf("%d files of ADR 0098, want 1", len(adrs))
	} else {
		b, err := os.ReadFile(adrs[0])
		if err != nil {
			t.Fatal(err)
		}
		mentionsAll(t, "ADR 0098", string(b), "BRK-01", "BRK-02", "BRK-03", "BRK-08", "D-9", "D-10", "D-12")
	}
	if !strings.Contains(read(t, "docs/adr/README.md"), "](0098-") {
		t.Error("the index of the ADRs does not list 0098")
	}
	mentionsAll(t, "the permissions reference", read(t, "docs/reference/permissions.md"), brokerPermissions...)
	mentionsAll(t, "the configuration reference", read(t, "docs/operations/configuration.md"),
		"credential-broker.private_networks", "PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS")
	b, err := os.ReadFile(filepath.Join(root(t), "docs/operations/connections.md"))
	if err != nil {
		t.Errorf("docs/operations/connections.md: %v", err)
		return
	}
	words := slices.Concat(brokerPermissions, brokerActions, brokerSchemes, []string{"credential-broker.private_networks"})
	mentionsAll(t, "docs/operations/connections.md", string(b), words...)
}

// brokerCodes are the codes of the errors of a brokered call.
var brokerCodes = []string{call.CodeUnauthenticated, call.CodeInvalidRequest, call.CodeNotFound, call.CodeTenantSuspended, call.CodeForbidden,
	call.CodeConnectionNotFound, call.CodeConnectionDisabled, call.CodeNoCredential, call.CodeRequestTooLarge, call.CodeDestinationNotAllowed,
	call.CodeUpstreamUnreachable, call.CodeUpstreamTimeout, call.CodeUnavailable, call.CodeInternal, call.CodeRenewalFailed,
	call.CodeConsentRequired}

// adr0099 is the text of the record of the brokered call, empty when it is not there.
func adr0099(t *testing.T) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr/0099-*.md"))
	if len(files) != 1 {
		t.Errorf("%d files of ADR 0099, want 1", len(files))
		return ""
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBrokerCallLists is T-R162: the two lists of headers and the codes of the code are in ADR 0099 and in the guide,
// name for name.
func TestBrokerCallLists(t *testing.T) {
	words := slices.Concat(call.RequestHeadersRemoved.Names, call.RequestHeadersRemoved.Prefixes,
		call.ResponseHeadersRemoved.Names, call.ResponseHeadersRemoved.Prefixes, brokerCodes)
	if len(call.RequestHeadersRemoved.Names) == 0 || len(call.ResponseHeadersRemoved.Names) == 0 {
		t.Fatal("a list of headers is empty")
	}
	mentionsAll(t, "ADR 0099", adr0099(t), words...)
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), words...)
}

// TestBrokerCallBoundaries is T-R163: the ownership map has the package of the brokered call and its table, no file
// of the kernel names the module, and the shell knows the broker as an http.Handler.
func TestBrokerCallBoundaries(t *testing.T) {
	m := contractMap(t)
	if !slices.Contains(m.Tables[brokerName], "connection_call") {
		t.Errorf("the ownership map does not give connection_call to %s: %v", brokerName, m.Tables[brokerName])
	}
	mentionsAll(t, "the ownership map", read(t, "docs/architecture/ownership.yaml"), brokerDir+"/call")
	for _, rel := range contractSources(t, "internal/kernel") {
		for _, p := range contractImports(contractParse(t, rel, 0)) {
			if strings.Contains(p, "internal/modules/credentialbroker") {
				t.Errorf("%s imports %s", rel, p)
			}
		}
	}
	for _, rel := range contractSources(t, "internal/server") {
		for _, p := range contractImports(contractParse(t, rel, 0)) {
			if strings.Contains(p, "internal/modules/credentialbroker") {
				t.Errorf("%s imports %s: the shell knows the broker as an http.Handler", rel, p)
			}
		}
	}
	if !regexp.MustCompile(`(?m)^\s*Broker\s+http\.Handler\b`).MatchString(read(t, "internal/server/server.go")) {
		t.Error("server.Options has no member Broker http.Handler")
	}
}

// TestBrokerCallRecord is T-R164: ADR 0099, the amendments and the references of the brokered call.
func TestBrokerCallRecord(t *testing.T) {
	mentionsAll(t, "ADR 0099", adr0099(t), "BRK-03", "BRK-04", "BRK-05", "BRK-06", "BRK-07", "D-10", "D-12", "D-16", "D-22")
	if !strings.Contains(read(t, "docs/adr/README.md"), "](0099-") {
		t.Error("the index of the ADRs does not list 0099")
	}
	for _, n := range []string{"0020", "0038", "0055", "0062", "0063", "0081", "0088", "0098"} {
		files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr", n+"-*.md"))
		if len(files) != 1 {
			t.Errorf("%d files of ADR %s", len(files), n)
			continue
		}
		b, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "0099") {
			t.Errorf("ADR %s is amended by ADR 0099 and does not name it", n)
		}
	}
	mentionsAll(t, "the metrics reference", read(t, "docs/reference/metrics.md"), "pandokos.broker.call.duration",
		"pandokos.broker.errors", "pandokos.broker.calls.active", "pandokos.broker.echo_removed", "network_not_allowed")
	mentionsAll(t, "the log reference", read(t, "docs/reference/logs.md"), "brokered call", "request_id", "trace_id", "method", "status",
		"outcome", "error_code", "refusal", "duration_ms", "upstream_status", "ttfb_ms", "upstream_error", "egress_reason", "echo_removed")
	var keys []string
	for _, k := range []string{"enabled", "timeout", "max_duration", "max_request_body_bytes", "max_concurrent"} {
		keys = append(keys, "credential-broker.call."+k, "PANDOKOS_CREDENTIAL_BROKER_CALL_"+strings.ToUpper(k))
	}
	mentionsAll(t, "the configuration reference", read(t, "docs/operations/configuration.md"), keys...)
	mentionsAll(t, "docs/operations/connections.md", read(t, "docs/operations/connections.md"), "/-/connections/")
	mentionsAll(t, "the epic", read(t, "planning/epics/15-credential-broker/epic.md"), "/-/connections/")
}
