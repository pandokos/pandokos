package repo

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestPseudonymizationDocument is T-R178 and T-R183: the tag and its owner, thirteen operations of the vault and nine
// of the policies, 315 in all. Of the thirteen, every request body is marked as carrying values and the only path
// parameter is the tenant. Of the nine, the body with a content is marked, and a path has no parameter but the tenant,
// a policy and a service account. No operation takes an Idempotency-Key and the only query parameters are limit and
// cursor, so that no value of a person, and no name of a scope, is ever in an address.
func TestPseudonymizationDocument(t *testing.T) {
	var doc struct {
		Tags []struct {
			Name  string `yaml:"name"`
			Owner string `yaml:"x-pandokos-owner"`
		} `yaml:"tags"`
		Paths      map[string]map[string]yaml.Node `yaml:"paths"`
		Components struct {
			Parameters map[string]struct {
				Name string `yaml:"name"`
				In   string `yaml:"in"`
			} `yaml:"parameters"`
			Schemas map[string]yaml.Node `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "api/openapi/admin.v1.yaml")), &doc); err != nil {
		t.Fatal(err)
	}
	owner := ""
	for _, tag := range doc.Tags {
		if tag.Name == "pseudonymization" {
			owner = tag.Owner
		}
	}
	if owner != "pseudonymization" {
		t.Errorf("the tag pseudonymization has owner %q", owner)
	}
	want := map[string]string{
		"protectTexts": "post /protect", "restoreTexts": "post /restore", "checkTexts": "post /check",
		"registerPeople": "post /people/register", "removePeople": "post /people/remove", "eraseValues": "post /erase",
		"retireScope": "post /scopes/retire", "configureScope": "post /scopes/configure", "describeScope": "post /scopes/describe",
		"listScopes": "get /scopes", "getPseudonymizationSettings": "get /settings", "getPseudonymizationKinds": "get /kinds", "updatePseudonymizationSettings": "patch /settings",
		"exportVaultValues": "post /values/export",
	}
	policies := map[string]string{
		"listPolicies": "get /policies", "getPolicy": "get /policies/{policy}", "putPolicy": "put /policies/{policy}",
		"deletePolicy": "delete /policies/{policy}", "getPolicyContent": "get /policies/{policy}/content",
		"listPolicyBindings": "get /bindings", "getAccountPolicy": "get /accounts/{service_account}",
		"setAccountPolicy": "put /accounts/{service_account}", "clearAccountPolicy": "delete /accounts/{service_account}",
	}
	// The destination of the text export of an organization, the module's operations outside the path of a tenant.
	const exportAt = " /v1/organizations/{organization}/pseudonymization/export"
	organizationExport := map[string]string{"getOrganizationPseudonymizationExport": "get" + exportAt,
		"putOrganizationPseudonymizationExport": "put" + exportAt, "deleteOrganizationPseudonymizationExport": "delete" + exportAt}
	type parameter struct {
		Ref  string `yaml:"$ref"`
		Name string `yaml:"name"`
		In   string `yaml:"in"`
	}
	got := map[string]string{}
	total := 0
	for path, item := range doc.Paths {
		var shared []parameter
		if n, ok := item["parameters"]; ok {
			if err := n.Decode(&shared); err != nil {
				t.Fatal(err)
			}
		}
		for method, node := range item {
			if method == "parameters" {
				continue
			}
			total++
			var op struct {
				ID         string      `yaml:"operationId"`
				Tags       []string    `yaml:"tags"`
				Parameters []parameter `yaml:"parameters"`
				Body       *struct {
					Content map[string]struct {
						Schema yaml.Node `yaml:"schema"`
					} `yaml:"content"`
				} `yaml:"requestBody"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			rest, ok := strings.CutPrefix(path, "/v1/tenants/{tenant}/pseudonymization")
			if !slices.Contains(op.Tags, "pseudonymization") {
				if ok {
					t.Errorf("%s is under the module's path without its tag", op.ID)
				}
				continue
			}
			got[op.ID] = method + " " + rest
			for _, p := range append(shared, op.Parameters...) {
				if name, ref := strings.CutPrefix(p.Ref, "#/components/parameters/"); ref {
					p.Name, p.In = doc.Components.Parameters[name].Name, doc.Components.Parameters[name].In
				}
				switch {
				case strings.EqualFold(p.Name, "Idempotency-Key"):
					t.Errorf("%s takes an Idempotency-Key", op.ID)
				case p.In == "path" && p.Name != "tenant" && (organizationExport[op.ID] == "" || p.Name != "organization") && (policies[op.ID] == "" || p.Name != "policy" && p.Name != "service_account"), p.In == "query" && p.Name != "limit" && p.Name != "cursor", p.In != "path" && p.In != "query":
					t.Errorf("%s has the parameter %s in %s", op.ID, p.Name, p.In)
				}
			}
			if op.Body == nil {
				continue
			}
			for _, c := range op.Body.Content {
				var s struct {
					Ref    string `yaml:"$ref"`
					Values bool   `yaml:"x-pandokos-values"`
				}
				if err := c.Schema.Decode(&s); err != nil {
					t.Fatal(err)
				}
				if name, ref := strings.CutPrefix(s.Ref, "#/components/schemas/"); ref {
					n := doc.Components.Schemas[name]
					if err := n.Decode(&s); err != nil {
						t.Fatal(err)
					}
				}
				// Of the policies, the body that writes a content is the one that carries values.
				if !s.Values && (policies[op.ID] == "" || op.ID == "putPolicy") {
					t.Errorf("the body of %s is not marked x-pandokos-values", op.ID)
				}
			}
		}
	}
	for id, at := range policies {
		want[id] = at
	}
	for id, at := range organizationExport {
		want[id] = at
	}
	for id, at := range want {
		if got[id] != at {
			t.Errorf("%s: %q, want %q", id, got[id], at)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the tag has %d operations, want %d", len(got), len(want))
	}
	if total != 314 {
		t.Errorf("the document has %d operations, want 314", total)
	}
}

// TestPseudonymizationStatements is T-R179 and T-R184: no statement of the module takes a parameter that can hold a
// value in clear, an expression, a term or an allow value. The text parameters of the generated statements are the
// listed ones: those of the vault, of a policy its name, description, kinds, settings and
// model names, and of the audit rows of the gateway their members.
func TestPseudonymizationStatements(t *testing.T) {
	allowed := []string{"Name", "ExternalID", "Kind", "Label", "Role", "Series", "Restore", "DefaultRestore",
		"Description", "Unreadable", "ExemptModels", "Analysis",
		// of the rows of the audit log that the gateway writes: identifiers, names and tokens, which hold no value
		// the address of a destination of the text export: configuration, not a value
		"Endpoint",
		// of the settings of a tenant: where its texts are from
		"Language", "Country",
		"RequestID", "Account", "Operation", "Provider", "Model", "Tokens"}
	files, err := filepath.Glob(filepath.Join(root(t), "internal", "modules", "pseudonymization", "queries", "*.sql.go"))
	if err != nil {
		t.Fatal(err)
	}
	statements := 0
	textual := func(e ast.Expr) bool {
		found := false
		ast.Inspect(e, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == "string" || id.Name == "Text") {
				found = true
			}
			return true
		})
		return found
	}
	check := func(statement, name string) {
		if !slices.Contains(allowed, name) && !slices.Contains(allowed, strings.TrimSuffix(name, "s")) {
			t.Errorf("%s takes a text %s", statement, name)
		}
	}
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	for _, path := range files {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					continue
				}
				statements++
				for _, p := range d.Type.Params.List {
					if textual(p.Type) {
						for _, n := range p.Names {
							check(d.Name.Name, title(n.Name))
						}
					}
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					ts, ok := s.(*ast.TypeSpec)
					if !ok || !strings.HasSuffix(ts.Name.Name, "Params") {
						continue
					}
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							if textual(field.Type) {
								for _, n := range field.Names {
									check(ts.Name.Name, n.Name)
								}
							}
						}
					}
				}
			}
		}
	}
	if statements == 0 {
		t.Error("the module has no statement")
	}
}

// TestPseudonymizationDocumentsAreWritten is T-R180: the decision record, its links and the guide.
func TestPseudonymizationDocumentsAreWritten(t *testing.T) {
	adrs := func(number string) string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(root(t), "docs", "adr", number+"-*.md"))
		if err != nil || len(found) != 1 {
			t.Errorf("docs/adr has %d records %s", len(found), number)
			return ""
		}
		return filepath.Base(found[0])
	}
	record := adrs("0103")
	if record != "" {
		if !strings.Contains(read(t, "docs/adr/README.md"), record) {
			t.Error("the index has no ADR 0103")
		}
		for _, from := range []string{"0033", "0088", "0102"} {
			if name := adrs(from); name != "" && !strings.Contains(read(t, "docs/adr/"+name), record) {
				t.Errorf("ADR %s does not link ADR 0103", from)
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(root(t), "docs", "operations", "pseudonymization.md"))
	if err != nil {
		t.Fatal("docs/operations/pseudonymization.md is missing")
	}
	guide := strings.ReplaceAll(string(raw), ",", "")
	for _, limit := range []string{"1048576", "256", "20000", "60000", "512", "100", "16", "32", "4", "10000", "1000", "500", "999999", "1000000",
		"request_too_large", "invalid_request", "json_not_preserved", "scope_limit_reached", "tenant_scope_limit_reached", "scope_busy",
		"recognizer_timeout", "unavailable", "scope_retired", "tokens_not_restored", "recognizer_not_configured", "recognizer_unavailable",
		"recognizer_too_large", "invalid_state", "upgrade_pending", "not_found",
		"log_parameter_max_length", "log_parameter_max_length_on_error"} {
		if !regexp.MustCompile(`(^|[^0-9A-Za-z_])` + limit + `($|[^0-9A-Za-z_])`).MatchString(guide) {
			t.Errorf("the guide does not say %s", limit)
		}
	}
}

// TestPseudonymizationIsMapped is T-R181: the ownership map has the packages and the six tables, and sqlc.yaml the
// statements and the generated package of the module.
func TestPseudonymizationIsMapped(t *testing.T) {
	m := contractMap(t)
	owners := m.PackageOwners()
	for _, p := range []string{"", "/migrations", "/perm", "/psadmin", "/psstore", "/queries", "/scope", "/token"} {
		if owners["internal/modules/pseudonymization"+p] != "pseudonymization" {
			t.Errorf("internal/modules/pseudonymization%s is not of the module", p)
		}
	}
	raw := read(t, "docs/architecture/ownership.yaml")
	for _, table := range []string{"settings", "scope", "counter", "entry", "person", "person_entry"} {
		if !regexp.MustCompile(`(?m)\bpseudonymization_` + table + `\b`).MatchString(raw) {
			t.Errorf("the ownership map has no table pseudonymization_%s", table)
		}
	}
	sqlc := read(t, "sqlc.yaml")
	for _, dir := range []string{"internal/modules/pseudonymization/queries/sql", "out: internal/modules/pseudonymization/queries\n"} {
		if !strings.Contains(sqlc, dir) {
			t.Errorf("sqlc.yaml has no %s", strings.TrimSpace(dir))
		}
	}
}

// TestPseudonymizationRulesHaveNoSwitch is T-R182: no rule of the scope can be switched off. That the scripts and
// their results are kept is not read here: no Go file reads that directory (T-R176).
func TestPseudonymizationRulesHaveNoSwitch(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(root(t), "internal", "modules", "pseudonymization", "scope", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	switches := regexp.MustCompile(`(?i)^(disable|skip|without|no[A-Z]|enforce)|rule(s)?(on|off|enabled|disabled)`)
	seen := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		seen++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range f.Comments {
			if strings.HasPrefix(c.List[0].Text, "//go:build") {
				t.Errorf("%s is built under a tag", filepath.Base(path))
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Field:
				for _, id := range n.Names {
					if t2, ok := n.Type.(*ast.Ident); ok && t2.Name == "bool" && switches.MatchString(id.Name) {
						t.Errorf("%s has a switch %s", filepath.Base(path), id.Name)
					}
				}
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok && (x.Name == "os" && strings.HasSuffix(n.Sel.Name, "Getenv") || x.Name == "os" && n.Sel.Name == "LookupEnv" || x.Name == "flag") {
					t.Errorf("%s reads %s.%s", filepath.Base(path), x.Name, n.Sel.Name)
				}
			}
			return true
		})
	}
	if seen == 0 {
		t.Error("the package scope has no file")
	}
}

// TestPseudonymizationPolicyRulesArePure is T-R187: the patterns and the policy are pure packages for the linter, and
// no file of them or of the declarative member names a label of the design.
func TestPseudonymizationPolicyRulesArePure(t *testing.T) {
	lint := read(t, ".golangci.yml")
	_, rule, found := strings.Cut(lint, "pseudonymization-pure-packages:")
	rule, _, _ = strings.Cut(rule, "deny:")
	for _, p := range []string{"pattern", "policy"} {
		if !found || !strings.Contains(rule, "**/internal/modules/pseudonymization/"+p+"/**") {
			t.Errorf("%s is not among the pure packages", p)
		}
	}
	label := regexp.MustCompile(`§|\bsprint\b|\b[DSOBIR]-[0-9]+\b|\bT-R?[0-9]+\b|\bPSN-[0-9]+\b`)
	for _, p := range []string{"pattern", "policy", "psdeclare"} {
		files, err := filepath.Glob(filepath.Join(root(t), "internal", "modules", "pseudonymization", p, "*.go"))
		if err != nil || len(files) == 0 {
			t.Errorf("%s has no file: %v", p, err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			if found := label.FindString(read(t, relPath(t, path))); found != "" {
				t.Errorf("%s/%s names %q", p, filepath.Base(path), found)
			}
		}
	}
}

// TestNoOperationDeletesAnAccount is T-R188. The binding of a service account goes with its row in the database,
// with no audit row: an operation that deletes one account of a tenant must write the row of the binding it removes.
func TestNoOperationDeletesAnAccount(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal([]byte(read(t, "api/openapi/admin.v1.yaml")), &doc); err != nil {
		t.Fatal(err)
	}
	account := regexp.MustCompile(`^/v1/tenants/\{tenant\}/service-accounts(/\{[a-z_]+\}(/delete)?)?$`)
	deletes := regexp.MustCompile(`(?i)^(delete|remove|purge)ServiceAccounts?$`)
	seen := 0
	for path, item := range doc.Paths {
		for method, node := range item {
			if method == "parameters" {
				continue
			}
			var op struct {
				ID string `yaml:"operationId"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			if account.MatchString(path) {
				seen++
			}
			if account.MatchString(path) && (method == "delete" || strings.HasSuffix(path, "/delete")) || deletes.MatchString(op.ID) {
				t.Errorf("%s deletes a service account of a tenant: it must write the audit row "+
					"pseudonymization_binding.clear for the binding that goes with the account", op.ID)
			}
		}
	}
	if seen == 0 {
		t.Error("no operation on a service account of a tenant was found: the paths moved")
	}
}

// TestPseudonymizationPolicyDocumentsAreWritten is T-R185: ADR 0104, its place in the index and its links, and in the
// guide every limit and code of the policies, what weakens and the measured figures.
func TestPseudonymizationPolicyDocumentsAreWritten(t *testing.T) {
	adr := func(number string) string {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(root(t), "docs", "adr", number+"-*.md"))
		if err != nil || len(found) != 1 {
			t.Errorf("docs/adr has %d records %s", len(found), number)
			return ""
		}
		return filepath.Base(found[0])
	}
	if record := adr("0104"); record != "" {
		if !strings.Contains(read(t, "docs/adr/README.md"), record) {
			t.Error("the index has no ADR 0104")
		}
		for _, from := range []string{"0102", "0103"} {
			if name := adr(from); name != "" && !strings.Contains(read(t, "docs/adr/"+name), record) {
				t.Errorf("ADR %s does not link ADR 0104", from)
			}
		}
		mentionsAll(t, "ADR 0104", read(t, "docs/adr/"+record), "Status: accepted", "O-8")
	}
	const where = "docs/operations/pseudonymization.md"
	guide := strings.ReplaceAll(read(t, where), ",", "")
	mentionsAll(t, where, guide,
		// The limits and the codes of section 6.16.
		"50 policies", "20 patterns", "400 instructions", "200 instructions", "64 characters", "2000 term values", "20 lists",
		"200 allow values", "50 exempt models", "2 to 16 capital letters", "1048576", "policy_limit_reached", "invalid_request",
		"request_too_large", "weakening_refused", "policy_in_use", "policy_unusable",
		// The words of section 6.5.
		"`removed`", "`kinds`", "`patterns`", "`terms`", "`allow`", "`ordinary_words`", "`unreadable`", "`exempt_models`",
		"`content_unknown`",
		// The permissions.
		"pseudonymization_policy:read", "pseudonymization_policy:write", "pseudonymization_policy:weaken",
		// The figures of section 10.
		"2000 of 2000", "0.99808", "78 of 3000", "300 of 300",
		// What section 7 and the open points leave to the reader.
		"address needs name", "seven", "O-8", "keys of", "birth")
}

// TestPseudonymizationCorpusOfTheTests is T-R186: the parts of the corpus that the tests measure against are in the
// product's test data, and their content is what this digest states.
func TestPseudonymizationCorpusOfTheTests(t *testing.T) {
	for name, want := range map[string]string{
		"structured-measure":  "33afbaa909517facc58f7d20b1f5b1af0e44a6997b642095e39f82cf0b41e46d",
		"structured-negative": "7f05b393639e88b78974046b6506cd51489cdcf4668655567666131c2f11a47d",
		"structured-mistyped": "f54c6cad7592b038a94156870a83d1f9dcc34ebf8782c038cbf110b2cc786e6b",
	} {
		f, err := os.Open(filepath.Join(root(t), "internal", "modules", "pseudonymization", "detect", "testdata", name+".jsonl.gz"))
		if err != nil {
			t.Error(err)
			continue
		}
		z, err := gzip.NewReader(f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		h := sha256.New()
		if _, err := io.Copy(h, z); err != nil { //nolint:gosec // a file of the repository
			t.Fatalf("%s: %v", name, err)
		}
		_ = f.Close()
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			t.Errorf("%s: SHA-256 %s", name, got)
		}
	}
}

// TestVaultExportIsInTheReferences is T-R192: the operation, the permission, the audit action, the files and the
// flag of the export of the vault are where a reader looks for them.
func TestVaultExportIsInTheReferences(t *testing.T) {
	for file, words := range map[string][]string{
		"docs/reference/admin-api.md":      {"exportVaultValues", "/pseudonymization/values/export", "pseudonymization:export"},
		"docs/reference/permissions.md":    {"pseudonymization:export"},
		"docs/operations/audit.md":         {"pseudonymization.export"},
		"docs/operations/tenant-export.md": {"--with vault", "pseudonymization_settings.json", "pseudonymization_scopes.ndjson", "pseudonymization_values.ndjson", "pseudonymization:export", "pseudonymization.export"},
	} {
		text := read(t, file)
		for _, w := range words {
			if !strings.Contains(text, w) {
				t.Errorf("%s does not name %s", file, w)
			}
		}
	}
}
