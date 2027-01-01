package repo

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// settingRef matches the name of the two settings of the erasure as a whole string (not the attribute
// pandokos.retention.kind of the metrics).
var settingRef = regexp.MustCompile("['\"`]pandokos\\.(erasure|retention)['\"`]")

// TestErasureOnlyInTheDatabase is T-R77: the two settings that let a statement change an append-only row
// appear in migrations 0015, 0016 and 0017 and nowhere else; the deletion job holds no statement but the three of
// the design; and no handler of a platform-scoped operation runs a statement of the kept log but the two of
// section 5.4.
func TestErasureOnlyInTheDatabase(t *testing.T) {
	// The settings are in the two migrations, and in no Go file of the product or of its test helpers.
	for _, dir := range []string{"cmd", "internal", "test"} {
		for _, file := range goFiles(t, dir) {
			if m := settingRef.FindString(read(t, relPath(t, file))); m != "" {
				t.Errorf("%s names the setting %s: only functions of migrations 0015, 0016 and 0017 set it", relPath(t, file), m)
			}
		}
	}
	sqlFiles := migrationSQLFiles(t)
	for _, pattern := range []string{"internal/kernel/store/queries/sql/*.sql", "internal/modules/*/queries/sql/*.sql", "deploy/postgres/*.sql"} {
		m, err := filepath.Glob(filepath.Join(root(t), pattern))
		if err != nil {
			t.Fatal(err)
		}
		sqlFiles = append(sqlFiles, m...)
	}
	found := map[string]bool{}
	for _, f := range sqlFiles {
		rel := relPath(t, f)
		if !settingRef.MatchString(read(t, rel)) && !strings.Contains(read(t, rel), "pandokos.erasure") && !strings.Contains(read(t, rel), "pandokos.retention'") {
			continue
		}
		base := filepath.Base(rel)
		// Sprint 6.4: migration 0017 has the retention of events, and the bodies of the erasure steps
		// that it replaces with the tables of events.
		// Sprint 8.3: migration 0019 names it too (the erasure policy of the certificate tables, cell_other_tenants
		// and the two functions it replaces).
		// Sprint 13.1: migration 0021 names it too (the functions through which an organization writes the row of its tenants
		// and the adoption of tenants).
		// Sprint 13.2: migration 0022 names it too (the erasure of the access of a tenant, with the identity mappings).
		// Sprint 13.3: migration 0023 names it too (the time zones of organizations, the erasure of an organization with its log
		// and webhook, and the retention of the log).
		// Sprint 13.4: migration 0026 names it too (the count of what a cell holds outside its organization, which reads the tenants
		// of every state).
		// Migration 0027 names it too (the erasure of an organization, with its provider and identities).
		// Sprint 15.3: migration 0033 names it too (the same function, with the secrets of the organization), and the broker's
		// 0034 (the two functions that read the state of a tenant without a session).
		// Migration 0036 names it too (two functions of 0021 and the erasure of an organization, with other locks).
		// Migration 0045 names it too (its check reads the tenants and deletes the mirrors of closing ones) and 0046 (the
		// erasure of a tenant's configuration, created again). The kernel's 0050 replaces the four functions of the retention of the
		// logs, and the broker's 0053 and 0054 functions of 0034. Pseudonymization's 0057 reads the names of the tenants
		// that hold data of 0.x, and changes none.
		if !strings.HasPrefix(base, "0015_") && !strings.HasPrefix(base, "0016_") && !strings.HasPrefix(base, "0017_") && !strings.HasPrefix(base, "0019_") && !strings.HasPrefix(base, "0021_") && !strings.HasPrefix(base, "0022_") && !strings.HasPrefix(base, "0023_") && !strings.HasPrefix(base, "0026_") && !strings.HasPrefix(base, "0027_") && !strings.HasPrefix(base, "0033_") && !strings.HasPrefix(base, "0034_") && !strings.HasPrefix(base, "0050_") && !strings.HasPrefix(base, "0053_") && !strings.HasPrefix(base, "0054_") && !strings.HasPrefix(base, "0036_") && !strings.HasPrefix(base, "0045_") && !strings.HasPrefix(base, "0046_") && !strings.HasPrefix(base, "0057_") {
			t.Errorf("%s names a setting of the erasure: only migrations 0015, 0016, 0017, 0019, 0021, 0022, 0023, 0026, 0027, 0033, 0034, 0036, 0045, 0046, 0050, 0053, 0054 and 0057 do", rel)
		}
		found[base[:4]] = true
	}
	if !found["0015"] || !found["0016"] || !found["0017"] || !found["0019"] || !found["0021"] || !found["0022"] || !found["0023"] || !found["0026"] || !found["0027"] || !found["0033"] || !found["0034"] || !found["0036"] {
		t.Errorf("the settings are in %v: they are set by migrations 0015, 0016, 0017, 0019, 0021, 0022, 0023, 0026, 0027, 0033, 0034 and 0036", found)
	}

	// The deletion job: three statements, no SQL of its own.
	allowed := map[string]bool{"ListOpenTenantDeletions": true, "CountTenantDeletions": true, "TenantErasureStep": true, "New": true}
	fset := token.NewFileSet()
	var seen []string
	for _, file := range goFiles(t, "internal/kernel/lifecycle") {
		for _, lit := range regexp.MustCompile(`(?i)\b(insert into|update\s+pandokos|delete from|truncate|set_config|pandokos\.tenant_)`).FindAllString(read(t, relPath(t, file)), -1) {
			t.Errorf("%s holds SQL (%q): the job calls the step function and nothing else", relPath(t, file), lit)
		}
		f := parseFile(t, fset, file)
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch name := calledName(c); {
			case isStatementCall(c):
				seen = append(seen, name)
				if !allowed[name] {
					t.Errorf("%s: internal/kernel/lifecycle runs %s: only ListOpenTenantDeletions, CountTenantDeletions and TenantErasureStep", fset.Position(c.Pos()), name)
				}
			case name == "Exec" || name == "Query" || name == "QueryRow" || name == "CopyFrom" || name == "SendBatch":
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name != "q" && id.Name != "queries" {
						t.Errorf("%s: internal/kernel/lifecycle calls %s.%s: a statement of its own", fset.Position(c.Pos()), id.Name, name)
					}
				}
			}
			return true
		})
	}
	sort.Strings(seen)
	for _, want := range []string{"ListOpenTenantDeletions", "CountTenantDeletions", "TenantErasureStep"} {
		if !contains(seen, want) {
			t.Errorf("internal/kernel/lifecycle does not call %s (calls %v)", want, seen)
		}
	}
	// The worker's statements of the deletion are not called anywhere else, and the statements of
	// the kept log are read by the two handlers of the design only (T-R71 holds the rest).
	for _, file := range goFiles(t, "cmd", "internal") {
		rel := relPath(t, file)
		if strings.HasPrefix(rel, "internal/kernel/store/queries/") || strings.HasPrefix(rel, "internal/kernel/lifecycle/") {
			continue
		}
		for _, stmt := range []string{"TenantErasureStep", "DeletedTenantRetention", "ListDeletedTenantsForWorker"} {
			if strings.Contains(read(t, rel), "."+stmt+"(") && !strings.HasPrefix(rel, "internal/modules/llmgateway/reports/") {
				t.Errorf("%s calls %s: only the deletion job and the retention job do", rel, stmt)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TestKEKOneWriter is T-R78: only kek_activate and kek_retire write kek_version; only internal/kernel/vault
// wraps and unwraps with a key provider, with cmd/pandokos/kek.go (`kek generate` and `kek check`) as the one
// exception; RegisterKEKVersion is gone.
func TestKEKOneWriter(t *testing.T) {
	writes := regexp.MustCompile(`(?i)(insert\s+into|update|delete\s+from)\s+pandokos\.kek_version\b`)
	files, err := filepath.Glob(filepath.Join(root(t), "internal", "kernel", "store", "queries", "sql", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the statements: %v", err)
	}
	for _, f := range files {
		if m := writes.FindString(read(t, relPath(t, f))); m != "" {
			t.Errorf("%s writes kek_version (%q): only kek_activate and kek_retire do", relPath(t, f), m)
		}
	}
	for _, file := range goFiles(t, "cmd", "internal", "test") {
		rel := relPath(t, file)
		if strings.Contains(read(t, rel), "RegisterKEKVersion") {
			t.Errorf("%s names RegisterKEKVersion, which is gone", rel)
		}
	}
	if strings.Contains(read(t, "internal/kernel/store/queries/sql/vault.sql"), "RegisterKEKVersion") {
		t.Error("vault.sql still holds RegisterKEKVersion")
	}
	// Wrap(ctx, plain, aad) and Unwrap(ctx, version, wrapped, aad) are called by internal/kernel/vault only.
	fset := token.NewFileSet()
	for _, file := range goFiles(t, "cmd", "internal") {
		rel := relPath(t, file)
		// internal/kernel/vault is the one user; `kek generate` makes one test wrap on the *LocalProvider it has just
		// built from a generated key, to learn its version (it holds no data and no interface value), and
		// `kek check` (sprint 12.1) proves a provider's configuration with vault.Probe and the version it wraps under.
		if strings.HasPrefix(rel, "internal/kernel/vault/") || rel == "cmd/pandokos/kek.go" {
			continue
		}
		f := parseFile(t, fset, file)
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch name := calledName(c); {
			case name == "Wrap" && len(c.Args) == 3, name == "Unwrap" && len(c.Args) == 4:
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					t.Errorf("%s: %s calls %s of a key provider: only internal/kernel/vault wraps and unwraps", fset.Position(c.Pos()), rel, sel.Sel.Name)
				}
			}
			return true
		})
	}
	// The admin and worker roles are the only ones that call the two functions: the statements exist once.
	vault := read(t, "internal/kernel/store/queries/sql/vault.sql")
	for _, name := range []string{"ActivateKEKVersion", "RetireKEKVersions"} {
		if strings.Count(vault, "name: "+name+" ") != 1 {
			t.Errorf("vault.sql does not hold %s exactly once", name)
		}
	}
}

// TestLifecycleRecords is T-R79: the three decisions of sprint 6.3 exist and are indexed, the records they
// refine have a history line that names them, and VLT-11 is worded as section 5.18 words it.
func TestLifecycleRecords(t *testing.T) {
	index := read(t, "docs/adr/README.md")
	adrs := map[string]string{
		"0067": "0067-tenant-deletion-stages-closed-tenants-and-kept-records",
		"0068": "0068-key-encryption-key-versions-rotation-and-erasure-in-backups",
		"0069": "0069-tenant-data-export",
	}
	for n, name := range adrs {
		if _, err := os.Stat(filepath.Join(root(t), "docs", "adr", name+".md")); err != nil {
			t.Errorf("ADR %s: %v", n, err)
			continue
		}
		doc := read(t, "docs/adr/"+name+".md")
		if !regexp.MustCompile(`(?m)^- Status: (proposed|accepted)\s*$`).MatchString(doc) {
			t.Errorf("ADR %s has no status", n)
		}
		for _, section := range []string{"## Decision", "## Consequences", "## Alternatives considered", "## History"} {
			if !strings.Contains(doc, section) {
				t.Errorf("ADR %s has no section %q", n, section)
			}
		}
		if !strings.Contains(index, name+".md") {
			t.Errorf("docs/adr/README.md does not index ADR %s", n)
		}
	}
	history := map[string]string{
		"0008": "0068", "0033": "0068", "0013": "0067", "0027": "0067", "0054": "0067", "0065": "0067",
		"0023": "validator", "0062": "M47", "0063": "eight lines",
	}
	for adr, want := range history {
		matches, _ := filepath.Glob(filepath.Join(root(t), "docs", "adr", adr+"-*.md"))
		if len(matches) != 1 {
			t.Errorf("ADR %s: %d files", adr, len(matches))
			continue
		}
		doc := read(t, relPath(t, matches[0]))
		i := strings.Index(doc, "## History")
		if i < 0 {
			t.Errorf("ADR %s has no History", adr)
			continue
		}
		hist := doc[i:]
		if !regexp.MustCompile(`(?m)^- .*(sprint 6\.3|ADR 006[789]|0067|0068|0069)`).MatchString(hist) || !strings.Contains(hist, want) {
			t.Errorf("ADR %s: no history line of sprint 6.3 that names %q", adr, want)
		}
	}
	vlt := regexp.MustCompile(`(?m)^\| VLT-11 \|[^\n]*`).FindString(read(t, "docs/requirements/README.md"))
	for _, phrase := range []string{"in the database at once", "in backups once the key-encryption key version that wrapped the data key is retired"} {
		if !strings.Contains(vlt, phrase) {
			t.Errorf("VLT-11 is %q, want it to say %q", vlt, phrase)
		}
	}
	if strings.Contains(vlt, "including in backups") {
		t.Error("VLT-11 still promises erasure in backups unconditionally")
	}
}

// TestLifecycleDocuments is T-R80: the guides and references of sprint 6.3 say what the design says they
// say, and the failure reference cites only tests, log lines, instruments and keys that exist.
func TestLifecycleDocuments(t *testing.T) {
	has := func(t *testing.T, name, doc string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(strings.ToLower(doc), strings.ToLower(w)) {
				t.Errorf("%s does not mention %q", name, w)
			}
		}
	}
	t.Run("the deletion guide", func(t *testing.T) {
		doc := read(t, "docs/operations/tenant-deletion.md")
		has(t, "tenant-deletion.md", doc, "tenant:delete", "tenant_deletion.grace_period", "access", "secrets", "configuration", "usage", "audit",
			"pseudonym", "tenant deletion verify", "key rotation complete", "destroy", "backup", "kek-version list", "tenant-export", "residue")
	})
	t.Run("the vault guide", func(t *testing.T) {
		doc := read(t, "docs/operations/vault.md")
		if !regexp.MustCompile(`(?m)^#+ .*Rotating the key`).MatchString(doc) {
			t.Error("vault.md has no section \"Rotating the key\"")
		}
		has(t, "vault.md", doc, "unwrap_key_files", "one instance", "several instances", "key rotation complete", "kek-version list", "erasures_pending", "old backups")
	})
	t.Run("the backup guide", func(t *testing.T) {
		doc := read(t, "docs/operations/backup-and-restore.md")
		has(t, "backup-and-restore.md", doc, "what to back up", "what is not backed up", "restore", "after a restore", "the four cases", "recover-lost-kek.sql",
			"audit head", "tenant deletion list", "unwrap_key_files", "pg_dump")
		// Sprint 12.3 (the test is changed): "Drills" replaces "What sprint 12.3 adds", and the steps carry identifiers.
		has(t, "backup-and-restore.md", doc, "drills", `<a id="step-4-2"></a>`, `<a id="step-5-a"></a>`, `<a id="step-6-1s"></a>`)
		if strings.Contains(doc, "What sprint 12.3 adds") {
			t.Error(`backup-and-restore.md still has the section "What sprint 12.3 adds"`)
		}
	})
	t.Run("the export guide", func(t *testing.T) {
		doc := read(t, "docs/operations/tenant-export.md")
		has(t, "tenant-export.md", doc, "manifest.json", "tenant-export.v1.schema.json", "tenant-export schema", "JSON Schema", "2020-12")
		for _, k := range slices.Concat(tenantexport.Kinds, binaryExportKinds()) {
			has(t, "tenant-export.md", doc, k.File)
		}
	})
	t.Run("the configuration reference", func(t *testing.T) {
		doc := read(t, "docs/operations/configuration.md")
		has(t, "configuration.md", doc, "tenant_deletion.grace_period", "PANDOKOS_TENANT_DELETION_GRACE_PERIOD", "tenant_deletion.interval", "PANDOKOS_TENANT_DELETION_INTERVAL",
			"vault.kek.local.unwrap_key_files", "PANDOKOS_VAULT_KEK_LOCAL_UNWRAP_KEY_FILES")
	})
	t.Run("the release notes", func(t *testing.T) {
		doc := read(t, "docs/releases/v0.2.0.md")
		has(t, "v0.2.0.md", doc, "tenant:delete", "kek:read", "tenant_deletion.grace_period", "tenant_deletion.interval", "vault.kek.local.unwrap_key_files",
			"seven operations", "0016_tenant_deletion_kek_rotation", "VLT-11", "kek_activation", "pandokos tenant delete", "pandokos tenant-export", "M47")
	})
	t.Run("the failure reference", func(t *testing.T) {
		doc := read(t, "docs/reference/failure-behaviour.md")
		type row struct{ cells, header []string }
		var header, headers []string
		var rows []row
		for _, line := range strings.Split(doc, "\n") {
			if !strings.HasPrefix(line, "|") {
				header = nil
				continue
			}
			cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if strings.HasPrefix(strings.ReplaceAll(cells[0], "-", ""), ":") || strings.Trim(cells[0], "-: ") == "" {
				continue
			}
			if header == nil {
				header = cells
				headers = append(headers, cells...)
				continue
			}
			rows = append(rows, row{cells, header})
		}
		if len(rows) < 15 {
			t.Fatalf("the failure reference has %d rows", len(rows))
		}
		firstCells := strings.ToLower(strings.Join(func() []string {
			var out []string
			for _, r := range rows {
				out = append(out, r.cells[0])
			}
			return out
		}(), "\n"))
		for _, subject := range []string{"postgresql", "key file", "identity provider", "collector", "provider", "price dataset", // the dependencies
			"ledger writer", "partition", "rollup", "retention", "limit reconciler", "event writer", "deletion", "re-wrap", "price refresh", // the jobs
			"key service"} { // sprint 12.1: section 2a
			if !strings.Contains(firstCells, subject) {
				t.Errorf("the failure reference has no row for %q", subject)
			}
		}
		// Sprint 12.1: one more section, and the re-wrap and relay rows name the key service.
		if !regexp.MustCompile(`(?m)^## 2a\. The key service`).MatchString(doc) {
			t.Error("the failure reference has no section \"2a. The key service\"")
		}
		for _, r := range rows {
			switch strings.ToLower(r.cells[0]) {
			case "re-wrap":
				if line := strings.Join(r.cells, " | "); !strings.Contains(strings.ToLower(line), "key service") || !strings.Contains(line, "TestRewrapAcrossProviders") {
					t.Errorf("the re-wrap row does not name the key service and cite TestRewrapAcrossProviders: %s", line)
				}
			case "event relay":
				if line := strings.Join(r.cells, " | "); !strings.Contains(strings.ToLower(line), "key service") || !strings.Contains(line, "TestRelayUnwrapCache") {
					t.Errorf("the event relay row does not name the key service and cite TestRelayUnwrapCache: %s", line)
				}
			}
		}
		// What a row cites exists.
		tests := map[string]bool{}
		for _, f := range testFiles(t) {
			for _, m := range regexp.MustCompile(`(?m)^func (Test\w+)\(`).FindAllStringSubmatch(read(t, relPath(t, f)), -1) {
				tests[m[1]] = true
			}
		}
		logRows := read(t, "docs/reference/logs.md")
		keys := map[string]bool{}
		for _, k := range config.Keys() {
			keys[k.Name] = true
		}
		instruments := map[string]bool{}
		for _, s := range telemetry.Catalogue() {
			instruments[s.Name] = true
		}
		token := regexp.MustCompile("`([^`]+)`")
		for _, r := range rows {
			for _, cell := range r.cells {
				for _, m := range token.FindAllStringSubmatch(cell, -1) {
					tok := m[1]
					switch {
					case strings.HasPrefix(tok, "Test"):
						if !tests[tok] {
							t.Errorf("the failure reference cites the test %s, which does not exist (row %q)", tok, r.cells[0])
						}
					case strings.HasPrefix(tok, "pandokos."):
						if !instruments[tok] {
							t.Errorf("the failure reference cites the instrument %s, which does not exist (row %q)", tok, r.cells[0])
						}
					case regexp.MustCompile(`^(listeners|limits|upstream|shutdown|cache|database|vault|pricing|ledger|telemetry|tokens|auth|idempotency|support|tenant_deletion|reports|retention|log)\.[a-z_.]+$`).MatchString(tok):
						if !keys[tok] {
							t.Errorf("the failure reference cites the key %s, which does not exist (row %q)", tok, r.cells[0])
						}
					case strings.Contains(strings.ToLower(r.header[min(len(r.header)-1, indexOfCell(r.cells, cell))]), "log"):
						if !strings.Contains(logRows, "`"+tok+"`") {
							t.Errorf("the failure reference cites the log line %q, which is not in docs/reference/logs.md (row %q)", tok, r.cells[0])
						}
					}
				}
			}
		}
		// A row has the five things the design says: the caller's answer, what is kept or lost, the log line, the instrument and the test.
		joined := strings.ToLower(strings.Join(headers, " "))
		for _, col := range []string{"log", "instrument", "test", "recover"} {
			if !strings.Contains(joined, col) {
				t.Errorf("the table of the failure reference has no column about %q: %v", col, headers)
			}
		}
	})
	t.Run("the overview points to the failure reference", func(t *testing.T) {
		has(t, "docs/architecture/overview.md", read(t, "docs/architecture/overview.md"), "failure-behaviour.md")
	})
}

func indexOfCell(cells []string, cell string) int {
	for i, c := range cells {
		if c == cell {
			return i
		}
	}
	return 0
}

// testFiles lists the test files of the repository (the modules of the product and of the SDK tests).
func testFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range []string{"cmd", "internal", "test"} {
		err := filepath.WalkDir(filepath.Join(root(t), dir), func(path string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() && strings.HasSuffix(path, "_test.go") {
				out = append(out, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// isStatementCall reports whether c is a call of a generated statement: queries.New(tx).Name(...) or q.Name(...).
func isStatementCall(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch x := sel.X.(type) {
	case *ast.Ident:
		return x.Name == "q" && sel.Sel.Name != "New"
	case *ast.CallExpr:
		inner, ok := x.Fun.(*ast.SelectorExpr)
		if !ok || inner.Sel.Name != "New" {
			return false
		}
		id, ok := inner.X.(*ast.Ident)
		return ok && id.Name == "queries"
	}
	return false
}
