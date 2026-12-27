package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

const (
	cellsGuide    = "docs/operations/cells.md"
	moveGuide     = "docs/operations/organization-move.md"
	inventoryFile = "internal/kernel/move/inventory.go"
	// gatewayTables is the gateway's part of the inventory (sprint 14.3, section 5.10): its statements are
	// constants too, and T-R119 holds them as it holds the kernel's.
	gatewayTables = "internal/modules/llmgateway/gwmove/tables.go"
	// brokerTables is the file of the credential broker's part of the inventory (sprint 15.1).
	brokerTables = "internal/modules/credentialbroker/lifecycle.go"
	// pseudonymizationTables is the file of pseudonymization's part of the inventory (sprint 16.2).
	pseudonymizationTables = "internal/modules/pseudonymization/lifecycle.go"
	bridgeDir              = "deploy/compose/bridge"
)

// stringLiterals returns every string literal of the Go files that are not tests, with the file that holds it
// (relative to the root), for the files under dirs.
func stringLiterals(t *testing.T, dirs ...string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, rel := range rootGoFiles(t) {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		in := false
		for _, d := range dirs {
			in = in || strings.HasPrefix(rel, d)
		}
		if !in {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), rel), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil {
					out[s] = append(out[s], rel)
				}
			}
			return true
		})
	}
	return out
}

// TestCellsGuide is T-R117 (sprint 8.3): the cells guide names the key of the cell name and its environment variable, the four
// places of the pin and what a caller sees at each, the three log lines, the two metrics and the job, and each of
// those is a string the code has: a guide that names a line, a metric or a reason the code does not have is wrong.
func TestCellsGuide(t *testing.T) {
	guide := read(t, cellsGuide)
	literals := stringLiterals(t, "internal", "cmd")
	for _, c := range []struct{ what, name string }{
		{"key", "tenancy.cell_name"},
		{"environment variable", "PANDOKOS_TENANCY_CELL_NAME"},
		{"log line", "cell tier"}, {"log line", "pinned cell holds other tenants"}, {"log line", "tenant refused by the cell pin"},
		{"metric", "pandokos.cell.refusals"}, {"metric", "pandokos.cell.other_tenants"},
		{"job", "cell-pin-check"}, {"reason", "tenant_not_pinned"}, {"error code", "cell_pinned"},
		{"guard", "store"}, {"guard", "authn"}, {"guard", "admin"}, {"guard", "create"},
	} {
		if !strings.Contains(guide, "`"+c.name+"`") {
			t.Errorf("%s does not name the %s `%s`", cellsGuide, c.what, c.name)
		}
		// The key and the variable are in the code as a yaml tag or a name; the rest are literals.
		switch c.what {
		case "key":
			leaf := c.name[strings.LastIndexByte(c.name, '.')+1:]
			if !strings.Contains(read(t, "internal/config/config.go"), `yaml:"`+leaf+`"`) {
				t.Errorf("the guide names the key %s, which internal/config does not have", c.name)
			}
		case "environment variable":
			// The variable is the key in capitals, with underscores, under the prefix.
			key := strings.ToLower(strings.TrimPrefix(c.name, "PANDOKOS_"))
			found := false
			for _, k := range []string{"tenancy.cell_name"} {
				found = found || "pandokos_"+strings.ReplaceAll(k, ".", "_") == "pandokos_"+key
			}
			if !found {
				t.Errorf("the guide names the variable %s, which no key of the cell explains", c.name)
			}
		default:
			if len(literals[c.name]) == 0 {
				t.Errorf("the guide names the %s `%s`, which no string of the code is", c.what, c.name)
			}
		}
	}
	for _, h := range []string{"pool", "silo", "bridge"} {
		if !regexp.MustCompile(`(?mi)^#+ .*\b` + h + `\b`).MatchString(guide) {
			t.Errorf("%s has no heading about the %s", cellsGuide, h)
		}
	}
	// What a caller sees: 401 at the gateway and an unauthenticated error at the administration listener, and a
	// 409 for the creation of a tenant in a silo.
	for _, want := range []string{"401", "409"} {
		if !strings.Contains(guide, want) {
			t.Errorf("%s does not say what the caller sees (%s)", cellsGuide, want)
		}
	}
}

// TestMoveGuideInventory is T-R118: the table of the move guide that says what moves, in the order of the import, is
// the inventory of internal/kernel/move, table by table, class by class, and the guide says which tables are
// rebuilt and which stay with the cell.
func TestMoveGuideInventory(t *testing.T) {
	guide := read(t, moveGuide)
	_, rows := tableOf(guide, "Table", "Class")
	if len(rows) == 0 {
		t.Fatalf("%s has no table whose header starts with | Table | Class |", moveGuide)
	}
	inventory := move.Inventory(binaryMoveParts())
	if len(inventory) == 0 {
		t.Fatal("the inventory of internal/kernel/move is empty")
	}
	if len(rows) != len(inventory) {
		t.Errorf("the guide's table has %d rows, the inventory %d tables", len(rows), len(inventory))
	}
	for i, tb := range inventory {
		if i >= len(rows) {
			t.Errorf("the guide has no row for %s", tb.Name)
			continue
		}
		name := strings.TrimPrefix(strings.Trim(rows[i][0], "`"), "pandokos.")
		if name != strings.TrimPrefix(tb.Name, "pandokos.") || strings.Trim(rows[i][1], "` ") != string(tb.Class) {
			t.Errorf("row %d of the guide is %v, the inventory has %s as %s (the order is the import order)", i+1, rows[i][:2], tb.Name, tb.Class)
		}
	}
	for _, w := range []string{"rebuilt", "excluded"} {
		if !strings.Contains(guide, w) {
			t.Errorf("%s does not say what is %s", moveGuide, w)
		}
	}
}

// TestRowRemovalOnlyInTenantMove is T-R119 (sprint 8.3, D-9): outside the code sqlc generates, a Go string that holds
// "DELETE FROM pandokos.", "COPY " or "session_replication_role" is a constant of internal/kernel/move/inventory.go
// (or of the file that sets the session); internal/kernel/move imports no HTTP server package and only cmd/pandokos
// imports it.
func TestRowRemovalOnlyInTenantMove(t *testing.T) {
	banned := []string{"DELETE FROM pandokos.", "COPY ", "session_replication_role"}
	for _, rel := range rootGoFiles(t) {
		if strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/kernel/store/queries/") || strings.HasPrefix(rel, "internal/modules/llmgateway/queries/") || strings.HasPrefix(rel, "internal/modules/credentialbroker/queries/") || strings.HasPrefix(rel, "internal/modules/pseudonymization/queries/") || strings.HasPrefix(rel, "test/") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), rel), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		isInventory := rel == inventoryFile || rel == gatewayTables || rel == brokerTables || rel == pseudonymizationTables
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, b := range banned {
				if strings.Contains(s, b) && !isInventory {
					t.Errorf("%s holds a string with %q: row removal and bulk copy belong to %s", rel, b, inventoryFile)
				}
			}
			return true
		})
		// In the inventory the statements are constants, never built at run time.
		if isInventory {
			ast.Inspect(file, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && (id.Name == "fmt" && strings.HasPrefix(sel.Sel.Name, "Sprint") || id.Name == "strings" && sel.Sel.Name == "Join") {
							t.Errorf("%s builds a string at run time (%s.%s): every statement is a constant", rel, id.Name, sel.Sel.Name)
						}
					}
				}
				return true
			})
		}
	}

	serverPackages := []string{`"net/http"`, `"github.com/pandokos/pandokos/internal/server"`, `"github.com/pandokos/pandokos/internal/kernel/admin"`,
		`"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"`, `"github.com/pandokos/pandokos/internal/kernel/adminapi"`}
	for _, rel := range rootGoFiles(t) {
		if strings.HasSuffix(rel, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root(t), rel))
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if strings.HasPrefix(rel, "internal/kernel/move/") {
			for _, p := range serverPackages {
				if strings.Contains(text, p) {
					t.Errorf("%s imports %s: the move is a command line tool, not a server", rel, p)
				}
			}
		}
		if strings.Contains(text, `"github.com/pandokos/pandokos/internal/kernel/move"`) && !strings.HasPrefix(rel, "cmd/pandokos/") && !strings.HasPrefix(rel, "internal/kernel/move/") &&
			// The contract names the move's part (sprint 14.3); the probe module of the tests fills it.
			!strings.HasPrefix(rel, "internal/kernel/module/") && !strings.HasPrefix(rel, "internal/modules/llmgateway/gwmove/") && rel != brokerTables && rel != pseudonymizationTables && rel != brokerMoveCheck && rel != pseudonymizationMoveCheck && !strings.HasPrefix(rel, "test/probe/") {
			t.Errorf("%s imports internal/kernel/move: only cmd/pandokos and the module contract may", rel)
		}
	}
}

// TestBridgeReference is T-R121: the files the bridge guide names exist, the reference has the three files of its
// contract, and none of them holds a secret (a private key, a Pandokos key, a password).
func TestBridgeReference(t *testing.T) {
	guide := read(t, cellsGuide)
	named := map[string]bool{}
	for _, m := range regexp.MustCompile("`("+regexp.QuoteMeta(bridgeDir)+`/[A-Za-z0-9._-]+)`+"`").FindAllStringSubmatch(guide, -1) {
		named[m[1]] = true
	}
	for _, f := range []string{"haproxy.cfg", "hosts.map", "README.md"} {
		if !named[bridgeDir+"/"+f] {
			t.Errorf("%s does not name %s/%s", cellsGuide, bridgeDir, f)
		}
	}
	secret := regexp.MustCompile(`-----` + `BEGIN [A-Z ]*PRIVATE KEY-----|\bpdk_[a-z]_[A-Za-z0-9]|(?i)\bpassword\s*[:=]\s*[^\s<$]`)
	for f := range named {
		b, err := os.ReadFile(filepath.Join(root(t), filepath.FromSlash(f)))
		if err != nil {
			t.Errorf("the guide names %s, which does not exist: %v", f, err)
			continue
		}
		if m := secret.Find(b); m != nil {
			t.Errorf("%s holds what looks like a secret: %q", f, m)
		}
	}
	// The two frontends reach the inference entry point of a cell: the guide and the three files say that administration
	// has an entry of its own, on port 8081 of the cell.
	for _, f := range []string{cellsGuide, bridgeDir + "/haproxy.cfg", bridgeDir + "/hosts.map", bridgeDir + "/README.md"} {
		text := strings.Join(strings.Fields(strings.ReplaceAll(read(t, f), "\n#", "\n")), " ")
		if !strings.Contains(text, "carry inference only") || !strings.Contains(text, "8081") {
			t.Errorf("%s does not say that the frontends of the reference carry inference only and that administration enters a cell at 8081", f)
		}
	}
	// Behind the edge there are two proxies: a cell believes both, or each person has the address of the edge.
	for f, want := range map[string]string{
		cellsGuide:                         "`listeners.admin.trusted_proxies` names the network of the cell's load balancer **and** the address of the edge",
		"docs/operations/load-balancer.md": "with more than one proxy in a row, name every proxy in the chain",
	} {
		if !strings.Contains(strings.Join(strings.Fields(read(t, f)), " "), want) {
			t.Errorf("%s does not say %q", f, want)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root(t), bridgeDir))
	if err != nil {
		t.Fatalf("%s: %v", bridgeDir, err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".pem") || strings.HasSuffix(e.Name(), ".key") || strings.HasSuffix(e.Name(), ".crt") {
			t.Errorf("%s/%s: a certificate or a key does not belong in the reference (the configuration names paths)", bridgeDir, e.Name())
		}
	}
}

// proofsOfSprint84 are the rows of the security model that sprints 8.3 and 8.4 add or rewrite and, for each, the
// tests that the row's Proof must include (sprint 8.4 changes the proofs of TB-11, TM-71 to TM-73 and TM-80 and adds
// TM-81 to TM-85).
var proofsOfSprint84 = map[string][]string{
	"TB-11": {"server.TestClientCertificateRequested", "gateway.TestPeerCertificates"},
	"TM-71": {"authn.TestTokenBinding"},
	"TM-72": {"gateway.TestPeerCertificates"},
	"TM-73": {"gateway.TestPeerCertificates"},
	"TM-74": {"main.TestPinnedStartRefusesOtherTenants", "main.TestPinCheckWhileRunning", "cells.TestSiloRejectsAnotherTenantsCredential"},
	"TM-75": {"move.TestOrganizationExport", "cells.TestMoveCanary"},
	"TM-76": {"move.TestOrganizationExportPreconditions", "main.TestOrganizationMoveCommand"},
	"TM-77": {"move.TestOrganizationReleaseGuards", "move.TestOrganizationRelease"},
	"TM-78": {"move.TestOrganizationRewrap"},
	"TM-79": {"move.TestOrganizationImportPreflight"},
	"TM-80": {"authn.TestTokenBinding"},
	"TM-81": {"authn.TestTokenBinding", "authn.TestBoundTokenWithoutConnection", "e2e.TestCertificateBoundToken"},
	"TM-82": {"authn.TestConfirmationClaim", "authn.TestTokenBinding"},
	"TM-83": {"idp.TestKeycloakCertificateBoundToken"},
	"TM-84": {"authn.TestVerifyClientCertificate"},
	"TM-85": {"admin.TestIssuerCertificateBinding"},
}

// TestThreatModelRows is T-R120 (sprint 8.3, changed by sprint 8.4): the security model has TB-11 and TM-71 to TM-85, each with code and
// tests that exist (T-R89 checks all rows; this one checks that these are there and rest on the tests of the
// sprint), and says in prose that the certificate path is the sender-constrained one.
func TestThreatModelRows(t *testing.T) {
	boundaries, _, threats, text := modelIdentifiers(t)
	rows := map[string][]string{}
	for _, r := range append(append([][]string{}, boundaries...), threats...) {
		if len(r) == 5 {
			rows[r[0]] = r
		}
	}
	tests := testFunctions(t)
	for id, want := range proofsOfSprint84 {
		r, ok := rows[id]
		if !ok {
			t.Errorf("the security model has no row %s", id)
			continue
		}
		code, proof := backticked(r[3]), backticked(r[4])
		if len(code) == 0 {
			t.Errorf("%s names no code", id)
		}
		for _, p := range code {
			if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(p))); err != nil {
				t.Errorf("%s: the code %s does not exist", id, p)
			}
		}
		have := map[string]bool{}
		for _, p := range proof {
			have[p] = true
			if len(tests[p]) != 1 {
				t.Errorf("%s: the proof %s resolves to %d test functions, want 1", id, p, len(tests[p]))
			}
		}
		for _, w := range want {
			if !have[w] {
				t.Errorf("%s: the proof lacks %s", id, w)
			}
		}
	}
	if !strings.Contains(text, "sender-constrained") {
		t.Error("the security model does not say that the certificate path is sender-constrained")
	}
}
