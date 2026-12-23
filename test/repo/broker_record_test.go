package repo

// The tests of sprint 15.4 that read the repository: every sealed column of a module goes with a move, the
// documents of the records, the export and the oversight say what the code does, and what a module adds is named in
// the documents that list it.

import (
	"context"
	"go/ast"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestModulesSealedColumnsMove is T-R170: a bytea column of a table of a module is named in the columns of the
// module's move part, or its table is left out of the bundle; a part with a column that goes checks what it opens.
func TestModulesSealedColumnsMove(t *testing.T) {
	d := dbtest.NewMigrated(t)
	conn := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, m := range composition.Declared() {
		part := m.Lifecycle().Move
		excluded := map[string]bool{}
		for _, tbl := range slices.Concat(part.Tables, part.OrganizationTables) {
			excluded[tbl.Name] = tbl.Class == move.ClassExcluded
		}
		goes := false
		for _, table := range m.Tables() {
			var columns []string
			if err := conn.QueryRow(ctx, `SELECT coalesce(array_agg(column_name::text ORDER BY ordinal_position), '{}') FROM information_schema.columns
				WHERE table_schema = 'pandokos' AND table_name = $1 AND data_type = 'bytea'`, table).Scan(&columns); err != nil {
				t.Fatal(err)
			}
			for _, column := range columns {
				if excluded[table] {
					continue
				}
				goes = true
				if !slices.Contains(part.Columns[table], column) {
					t.Errorf("%s: the column %s of %s is in no list of columns of the move part, and the table is not left out", m.Name(), column, table)
				}
			}
		}
		if goes && part.CheckSecrets == nil {
			t.Errorf("%s: the move part carries sealed values and has no CheckSecrets", m.Name())
		}
	}
}

// adr is the text of the one record with the number.
func adr(t *testing.T, number string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr", number+"-*.md"))
	if len(files) != 1 {
		t.Errorf("%d files of ADR %s, want 1", len(files), number)
		return ""
	}
	return read(t, "docs/adr/"+filepath.Base(files[0]))
}

// TestBrokerRecordDocuments is T-R171.
func TestBrokerRecordDocuments(t *testing.T) {
	const guide = "docs/operations/connections.md"
	text := read(t, guide)
	if !regexp.MustCompile(`(?m)^##+ .*Oversight`).MatchString(text) {
		t.Errorf("%s has no section \"Oversight\"", guide)
	}
	mentionsAll(t, guide, text, "credential-broker.call.record_retention", "connections.ndjson", "connection_calls.ndjson",
		"connection_call:read", "oauth_applications", "rewrap", "not a lock", "connections-integration.md")
	mentionsAll(t, "README.md", read(t, "README.md"), "docs/operations/connections-integration.md")

	const integration = "docs/operations/connections-integration.md"
	if files, _ := filepath.Glob(filepath.Join(root(t), integration)); len(files) != 1 {
		t.Errorf("%s does not exist", integration)
	} else {
		guideForIntegrators := read(t, integration)
		var codes []string
		ast.Inspect(contractParse(t, brokerDir+"/call/problem.go", 0), func(n ast.Node) bool {
			if s, ok := n.(*ast.ValueSpec); ok && len(s.Names) == 1 && strings.HasPrefix(s.Names[0].Name, "Code") {
				if l, ok := s.Values[0].(*ast.BasicLit); ok {
					v, err := strconv.Unquote(l.Value)
					if err != nil {
						t.Fatal(err)
					}
					codes = append(codes, v)
				}
			}
			return true
		})
		// The table of codes: the rows of the one table whose first column is headed "Code".
		var rows []string
		inTable := false
		for _, line := range strings.Split(guideForIntegrators, "\n") {
			cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
			switch first := strings.TrimSpace(cells[0]); {
			case !strings.HasPrefix(line, "|"):
				inTable = false
			case first == "Code":
				inTable = true
			case inTable && strings.Trim(first, "-: ") != "":
				rows = append(rows, strings.Trim(first, "`"))
			}
		}
		slices.Sort(codes)
		slices.Sort(rows)
		if len(codes) != 16 || !slices.Equal(rows, codes) {
			t.Errorf("%s: the table of codes is %v, the code's list is %v", integration, rows, codes)
		}
	}

	record := adr(t, "0101")
	mentionsAll(t, "ADR 0101", record, "Records, export and oversight of connections", "proposed", "BRK-09")
	mentionsAll(t, "the index of the records", read(t, "docs/adr/README.md"), "[0101]")
	mentionsAll(t, "ADR 0088", adr(t, "0088"), "Evidence of the second module (KRN-06)", "Roles()", "0029", "GuardGrant", "decoder", "egress", "deleter", "0031", "0033")
	for _, n := range []string{"0034", "0047", "0066", "0067", "0069", "0081", "0088", "0095", "0098", "0099", "0100"} {
		if !strings.Contains(adr(t, n), "0101") {
			t.Errorf("ADR %s is amended by ADR 0101 and does not name it", n)
		}
	}
	for file, words := range map[string][]string{
		"docs/operations/configuration.md":            {"credential-broker.call.record_retention", "PANDOKOS_CREDENTIAL_BROKER_CALL_RECORD_RETENTION"},
		"docs/reference/logs.md":                      {"connection call retention applied", "connection call retention failing"},
		"docs/operations/audit.md":                    {"connection.disable", "connection.revoke", "stop_cleared"},
		"docs/operations/declarative.md":              {"oauth_applications"},
		"docs/operations/tenant-export.md":            {"connections.ndjson", "connection_calls.ndjson", "connection_call:read"},
		"docs/reference/permissions.md":               {"connection_call:read", "tenant_connection:read", "tenant_connection:revoke", "organization_connection:read", "organization_connection:revoke"},
		"planning/epics/15-credential-broker/epic.md": {"tenant_connection:revoke", "organization_connection:revoke"},
	} {
		mentionsAll(t, file, read(t, file), words...)
	}
}

// TestModulesAdditionsAreDocumented is T-R172: the worker's jobs of a module are in the two tables of jobs of the
// behaviour on failure and in the log reference; its export kinds, sections and operations are in their documents.
func TestModulesAdditionsAreDocumented(t *testing.T) {
	var jobs []string
	for _, rel := range contractSources(t, brokerDir) {
		ast.Inspect(contractParse(t, rel, 0), func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 3 {
				return true
			}
			if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Job" {
				if l, ok := c.Args[1].(*ast.BasicLit); ok {
					jobs = append(jobs, strings.Trim(l.Value, `"`))
				}
			}
			return true
		})
	}
	if len(jobs) != 2 {
		t.Errorf("the module registers the jobs %v, want its hygiene and the retention of the records", jobs)
	}
	failures := read(t, "docs/reference/failure-behaviour.md")
	_, after, _ := strings.Cut(failures, "\n## 6. ")
	one, two, found := strings.Cut(after, "\n## 6a. ")
	if !found {
		t.Fatal("the behaviour on failure has no sections 6 and 6a")
	}
	two, _, _ = strings.Cut(two, "\n## ")
	for _, job := range jobs {
		for name, table := range map[string]string{"section 6": one, "section 6a": two} {
			if !strings.Contains(table, "\n| "+job+" |") {
				t.Errorf("%s of the behaviour on failure has no row of the job %q", name, job)
			}
		}
		mentionsAll(t, "the log reference", read(t, "docs/reference/logs.md"), job)
	}

	for _, m := range composition.Declared() {
		if m.Name() != brokerName {
			continue
		}
		if len(m.ExportKinds()) != 2 {
			t.Errorf("%d export kinds, want two", len(m.ExportKinds()))
		}
		for _, k := range m.ExportKinds() {
			mentionsAll(t, "the export guide", read(t, "docs/operations/tenant-export.md"), k.File)
		}
		for _, s := range m.Sections() {
			mentionsAll(t, "the guide of documents", read(t, "docs/operations/declarative.md"), "`"+s.Key+"`")
		}
	}
	reference := read(t, "docs/reference/admin-api.md")
	n := 0
	for _, op := range adminapi.Operations {
		if op.Owner == brokerName {
			n++
			mentionsAll(t, "the API reference", reference, "`"+op.ID+"`")
		}
	}
	if n != len(brokerOperations) {
		t.Errorf("%d operations of the module, want %d", n, len(brokerOperations))
	}
}
