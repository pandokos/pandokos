package repo

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/test/ownership"
)

// movedTop is the 32 directories directly under internal/ that sprint 14.2 moved: the 22 packages of the
// kernel, certbundle (marked internal), and the 9 packages of the gateway.
var movedTop = []string{
	"account", "admin", "adminapi", "audit", "auditchain", "authn", "authz", "declare", "egress", "idem", "jwks",
	"lifecycle", "oidc", "outbox", "password", "secret", "session", "store", "tenant", "tenantexport", "tenantmove", "vault",
	"certbundle",
	"catalog", "family", "gateway", "ledger", "limits", "pricing", "reports", "resolver", "usage",
}

// isDir reports whether rel, relative to the root, is a directory.
func isDir(t *testing.T, rel string) bool {
	t.Helper()
	fi, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(rel)))
	return err == nil && fi.IsDir()
}

// holdsGoFile reports whether the directory holds a Go file, itself or below.
func holdsGoFile(t *testing.T, rel string) bool {
	t.Helper()
	found := false
	_ = filepath.WalkDir(filepath.Join(root(t), filepath.FromSlash(rel)), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".go") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// goFileImports returns the import paths of a Go file.
func goFileImports(t *testing.T, path string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		t.Errorf("%s: %v", path, err)
		return nil
	}
	var out []string
	for _, spec := range f.Imports {
		if p, err := strconv.Unquote(spec.Path.Value); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// hasElement reports whether a slash-separated path has the element name.
func hasElement(path, name string) bool {
	for _, e := range strings.Split(path, "/") {
		if e == name {
			return true
		}
	}
	return false
}

// TestTreeMatchesOwners is T-R132: a package of the map is under internal/kernel/ exactly when its owner is the
// kernel, and under internal/modules/<package>/ exactly when its owner is the module with that Go package;
// nothing else is under internal/modules/; the directories directly under internal/ are kernel, modules and
// directories of shell packages; a package marked internal (an internal element below internal/kernel/) is
// imported by no non-test file outside internal/kernel/ and by no file under test/, and today exactly one is
// marked.
func TestTreeMatchesOwners(t *testing.T) {
	t.Parallel()
	r := root(t)
	m := loadOwnership(t)
	owners := m.PackageOwners()
	modPkg := map[string]string{}
	for _, mod := range m.Modules {
		modPkg[mod.Name] = mod.Package
	}

	for _, p := range sortedKeys(owners) {
		owner := owners[p]
		inKernel := strings.HasPrefix(p, "internal/kernel/")
		inModules := strings.HasPrefix(p, "internal/modules/")
		switch owner {
		case "kernel":
			if !inKernel {
				t.Errorf("%s is owned by the kernel and is not under internal/kernel/", p)
			}
		case "shell":
			if inKernel || inModules {
				t.Errorf("%s is owned by the shell and is under internal/kernel/ or internal/modules/", p)
			}
		default:
			if want := "internal/modules/" + modPkg[owner]; p != want && !strings.HasPrefix(p, want+"/") {
				t.Errorf("%s is owned by the module %s and is not under %s/", p, owner, want)
			}
		}
		if inKernel && owner != "kernel" {
			t.Errorf("%s is under internal/kernel/ and is owned by %s", p, owner)
		}
	}

	known := map[string]bool{}
	for _, p := range modPkg {
		known[p] = true
	}
	if entries, err := os.ReadDir(filepath.Join(r, "internal", "modules")); err != nil {
		t.Errorf("internal/modules: %v", err)
	} else {
		for _, e := range entries {
			if e.IsDir() && !known[e.Name()] {
				t.Errorf("internal/modules/%s is not the package of a module of the map", e.Name())
			}
		}
	}

	entries, err := os.ReadDir(filepath.Join(r, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "kernel" || e.Name() == "modules" {
			continue
		}
		for _, p := range sortedKeys(owners) {
			if (p == "internal/"+e.Name() || strings.HasPrefix(p, "internal/"+e.Name()+"/")) && owners[p] != "shell" {
				t.Errorf("internal/%s holds %s, owned by %s: only the kernel and the modules have their own directory", e.Name(), p, owners[p])
			}
		}
	}

	pkgs, err := ownership.GoPackages(r)
	if err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, p := range pkgs {
		if rest, ok := strings.CutPrefix(p, "internal/kernel/"); ok && hasElement(rest, "internal") {
			marked = append(marked, p)
		}
	}
	if want := []string{"internal/kernel/internal/certbundle"}; !reflect.DeepEqual(marked, want) {
		t.Errorf("packages marked internal: %v, want %v", marked, want)
	}
	// The compiler refuses such an import; the test names it, and covers what a build of the tree does not see.
	markedImport := func(path string) bool {
		rest, ok := strings.CutPrefix(path, ownership.ModulePath+"/internal/kernel/")
		return ok && hasElement(rest, "internal")
	}
	check := func(top string, withTests bool) {
		_ = filepath.WalkDir(filepath.Join(r, top), func(path string, d fs.DirEntry, err error) error {
			rel, _ := filepath.Rel(r, path)
			rel = filepath.ToSlash(rel)
			switch {
			case err != nil:
				return err
			case d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules" || rel == "internal/kernel"):
				return fs.SkipDir
			case d.IsDir() || !strings.HasSuffix(path, ".go") || (!withTests && strings.HasSuffix(path, "_test.go")):
				return nil
			}
			for _, imp := range goFileImports(t, path) {
				if markedImport(imp) {
					t.Errorf("%s imports %s, a package marked internal: only internal/kernel/ may", rel, imp)
				}
			}
			return nil
		})
	}
	check("cmd", false)
	check("internal", false)
	check("test", true)
}

// staleExceptions are the tracked files that may name a flat path of the moved packages, each with its reason.
// A file belongs here only when a test must name a path of the previous release's tree (T-R133), or when it reads the
// history of the repository.
var staleExceptions = map[string]string{
	".gitleaks.toml":                                                      "allows a synthetic value of an old commit, a package name of the flat tree: the scan reads the history",
	"test/repo/rolling_rule_test.go":                                      "reads the migrations of the previous release, which has the flat tree",
	"test/fixtures/vault/v0.4-sealed.json":                                "names the tree of v0.4.0",
	"internal/kernel/vault/golden_test.go":                                "names the tree of v0.4.0",
	"internal/modules/llmgateway/migrations/governance_events_db_test.go": "reads the queries of the previous release, which has the flat tree",
}

// TestNoStalePath is T-R133: no tracked file but those of sprint 14.2 (D-11) names internal/<name> for one of the
// 32 directories that moved, nor internal/valkey/limitsadapter, as a path or as the tail of an import path; and no
// directory of the list is left under internal/.
func TestNoStalePath(t *testing.T) {
	t.Parallel()
	r := root(t)
	re := regexp.MustCompile(`(?m)\binternal/((?:` + strings.Join(movedTop, "|") + `)|valkey/limitsadapter)(?:[^A-Za-z0-9_-]|$)`)

	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = r
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	prefixes := []string{"planning/", "docs/history/", "docs/releases/", "docs/adr/"}
	globs := []string{"docs/architecture/threat-model-review-*.md", "docs/operations/restore-drill-*.md", ".github/workflows/release*.yml"}
	exact := map[string]bool{"test/upgrade/PREVIOUS": true, "go.sum": true, "test/repo/move_test.go": true}
	for _, f := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		skip := exact[f] || staleExceptions[f] != ""
		for _, p := range prefixes {
			skip = skip || strings.HasPrefix(f, p)
		}
		for _, g := range globs {
			if ok, _ := filepath.Match(g, f); ok {
				skip = true
			}
		}
		if skip {
			continue
		}
		b, err := os.ReadFile(filepath.Join(r, f))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Errorf("%s: %v", f, err)
			continue
		}
		if bytes.IndexByte(b, 0) >= 0 {
			continue // a binary file
		}
		for _, loc := range re.FindAllSubmatchIndex(b, -1) {
			name := string(b[loc[2]:loc[3]])
			if name == "certbundle" && bytes.HasSuffix(b[:loc[0]], []byte("kernel/")) {
				continue // internal/kernel/internal/certbundle is where it moved to
			}
			line := 1 + bytes.Count(b[:loc[0]], []byte("\n"))
			t.Errorf("%s:%d names %q, a path that moved in sprint 14.2", f, line, strings.TrimSpace(string(b[loc[0]:loc[1]])))
		}
	}

	for _, name := range movedTop {
		if isDir(t, "internal/"+name) {
			t.Errorf("internal/%s exists: it moved in sprint 14.2", name)
		}
	}
	if isDir(t, "internal/valkey/limitsadapter") {
		t.Error("internal/valkey/limitsadapter exists: it moved in sprint 14.2")
	}
}

// denyOf returns the denied packages of a depguard rule with their texts.
func denyOf(rule map[string]any) map[string]string {
	out := map[string]string{}
	deny, _ := rule["deny"].([]any)
	for _, d := range deny {
		e, _ := d.(map[string]any)
		pkg, _ := e["pkg"].(string)
		desc, _ := e["desc"].(string)
		out[pkg] = desc
	}
	return out
}

// TestNoDeadLinterRule is T-R134: every depguard rule of .golangci.yml names directories that exist: each files
// entry of the form [!]**/<dir>/** a directory that holds a Go file, each pkg and allow entry inside the module a
// directory (a package or a prefix of packages). The rules of the credentials and of the encryption libraries
// have the content of the design, and the kernel rule excludes internal/kernel/admin.
func TestNoDeadLinterRule(t *testing.T) {
	t.Parallel()
	var cfg map[string]any
	if err := yaml.Unmarshal([]byte(read(t, ".golangci.yml")), &cfg); err != nil {
		t.Fatalf(".golangci.yml: %v", err)
	}
	rules, _ := walk(cfg, "linters", "settings", "depguard", "rules").(map[string]any)
	if rules == nil {
		t.Fatal(".golangci.yml has no depguard rules")
	}
	globRE := regexp.MustCompile(`^\*\*/(.+)/\*\*$`)
	accepted := map[string]bool{"$all": true, "$test": true, "**/cmd/**": true, "**/internal/**": true, "**/test/**": true}
	const module = ownership.ModulePath
	for _, name := range sortedKeys(rules) {
		rule, _ := rules[name].(map[string]any)
		for _, f := range stringList(rule["files"]) {
			entry := strings.TrimPrefix(f, "!")
			if accepted[entry] {
				continue
			}
			g := globRE.FindStringSubmatch(entry)
			switch {
			case g == nil:
				t.Errorf("rule %s: files entry %q has no form this test knows", name, f)
			case !isDir(t, g[1]):
				t.Errorf("rule %s: files entry %q names %s, which is not a directory", name, f, g[1])
			case !holdsGoFile(t, g[1]):
				t.Errorf("rule %s: files entry %q names %s, which holds no Go file", name, f, g[1])
			}
		}
		pkgs := stringList(rule["allow"])
		for pkg := range denyOf(rule) {
			pkgs = append(pkgs, pkg)
		}
		sort.Strings(pkgs)
		for _, pkg := range pkgs {
			rest, ok := strings.CutPrefix(pkg, module)
			if !ok || rest == "" {
				continue
			}
			if rest = strings.TrimPrefix(rest, "/"); !isDir(t, rest) {
				t.Errorf("rule %s: %s is not a directory of the tree", name, pkg)
			}
		}
	}

	rule := func(name string) map[string]any {
		r, _ := rules[name].(map[string]any)
		if r == nil {
			t.Errorf(".golangci.yml has no depguard rule %q", name)
			return map[string]any{}
		}
		return r
	}

	// The four known exceptions of internal/kernel/admin ended with the split of part C4: the rule has no exclusion.
	if got := stringList(rule("kernel-never-imports-a-module")["files"]); listHas(got, "!**/internal/kernel/admin/**") {
		t.Errorf("kernel-never-imports-a-module: files = %v, want no exclusion of internal/kernel/admin: its exceptions are gone", got)
	}

	enc := rule("encryption-only-in-vault")
	if got, want := stringList(enc["files"]), []string{"$all", "!**/internal/kernel/vault/**"}; !reflect.DeepEqual(got, want) {
		t.Errorf("encryption-only-in-vault: files = %v, want %v", got, want)
	}
	encDeny := denyOf(enc)
	for _, pkg := range []string{"crypto/aes", "crypto/cipher", "crypto/hkdf"} {
		desc, ok := encDeny[pkg]
		if !ok || !strings.Contains(desc, "internal/kernel/vault") {
			t.Errorf("encryption-only-in-vault: %s is denied with %q, want a text that names internal/kernel/vault", pkg, desc)
		}
	}
	if len(encDeny) != 3 {
		t.Errorf("encryption-only-in-vault denies %d packages, want 3", len(encDeny))
	}

	const (
		kernel  = module + "/internal/kernel/"
		gateway = module + "/internal/modules/llmgateway/"
		planes  = "the provider credentials are used by the planes and do not know them"
	)
	cred := rule("credentials-is-below-the-planes")
	if got := cred["list-mode"]; got != "lax" {
		t.Errorf("credentials-is-below-the-planes: list-mode = %v, want lax", got)
	}
	if got, want := stringList(cred["files"]), []string{"**/internal/modules/llmgateway/credentials/**"}; !reflect.DeepEqual(got, want) {
		t.Errorf("credentials-is-below-the-planes: files = %v, want %v", got, want)
	}
	wantCred := map[string]string{
		kernel + "admin":            planes,
		kernel + "adminapi":         planes,
		gateway + "gateway":         planes,
		gateway + "gwadmin":         planes,
		module + "/internal/server": "the provider credentials do not know the server",
		module + "/internal/cli":    "the provider credentials do not know the CLI",
		module + "/internal/config": "the provider credentials receive plain values",
	}
	if got := denyOf(cred); !reflect.DeepEqual(got, wantCred) {
		t.Errorf("credentials-is-below-the-planes: deny = %v, want %v", got, wantCred)
	}

	for rname, desc := range map[string]string{
		"gateway-takes-plain-values":  "the gateway sees credentials through gateway.Credentials",
		"catalog-is-below-the-planes": "the catalogue holds no secret",
	} {
		deny := denyOf(rule(rname))
		for _, pkg := range []string{kernel + "vault", gateway + "credentials"} {
			if deny[pkg] != desc {
				t.Errorf("%s: %s is denied with %q, want %q", rname, pkg, deny[pkg], desc)
			}
		}
	}
}

func listHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// parseDir parses the non-test Go files of a directory of the repository, comments included.
func parseDir(t *testing.T, rel string) (map[string]*ast.File, map[string][]byte) {
	t.Helper()
	dir := filepath.Join(root(t), filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Errorf("%s: %v", rel, err)
		return nil, nil
	}
	files, texts := map[string]*ast.File{}, map[string][]byte{}
	fset := token.NewFileSet()
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, n, b, parser.ParseComments)
		if err != nil {
			t.Errorf("%s/%s: %v", rel, n, err)
			continue
		}
		files[n], texts[n] = f, b
	}
	return files, texts
}

// TestVaultSplit is T-R135: the kernel's vault holds the keys and the sealed-value library and nothing of the
// provider credentials; the package credentials holds the credentials and no key.
func TestVaultSplit(t *testing.T) {
	t.Parallel()
	const (
		kvault = "internal/kernel/vault"
		creds  = "internal/modules/llmgateway/credentials"
	)
	m := loadOwnership(t)
	owners := m.PackageOwners()

	kfiles, ktexts := parseDir(t, kvault)
	for _, n := range []string{"opener.go", "validate.go"} {
		if _, ok := kfiles[n]; ok {
			t.Errorf("%s/%s exists: it belongs to credentials", kvault, n)
		}
	}
	for n, b := range ktexts {
		for _, name := range []string{"GetCredentialForUse", "GetDefaultCredentialForUse", "provider_credential", "Validator", "ValidationTarget"} {
			if bytes.Contains(b, []byte(name)) {
				t.Errorf("%s/%s names %s: the kernel's vault knows no provider credential", kvault, n, name)
			}
		}
	}
	for n, f := range kfiles {
		for _, spec := range f.Imports {
			p, _ := strconv.Unquote(spec.Path.Value)
			rel, ok := strings.CutPrefix(p, ownership.ModulePath+"/")
			if !ok {
				continue
			}
			switch {
			case rel == "internal/kernel/authz":
				t.Errorf("%s/%s imports %s: the kernel's vault is below the permissions", kvault, n, rel)
			case strings.HasPrefix(rel, "internal/modules/"):
				t.Errorf("%s/%s imports %s, a module", kvault, n, rel)
			case owners[rel] == "shell":
				t.Errorf("%s/%s imports %s, a package of the runtime shell", kvault, n, rel)
			}
		}
	}

	cfiles, ctexts := parseDir(t, creds)
	wantImports := []string{
		"internal/kernel/authz", "internal/kernel/lookup", "internal/kernel/secret", "internal/kernel/store",
		"internal/kernel/tenant", "internal/kernel/vault", "internal/modules/llmgateway/perm", "internal/modules/llmgateway/queries",
	}
	product := map[string]bool{}
	forbiddenSel := map[string]bool{"GetDataKey": true, "CreateDataKey": true, "NewDataKey": true, "UnwrapDataKey": true, "RewrapDataKey": true, "DataAAD": true, "DataKey": true}
	for n, f := range cfiles {
		for _, spec := range f.Imports {
			p, _ := strconv.Unquote(spec.Path.Value)
			if rel, ok := strings.CutPrefix(p, ownership.ModulePath+"/"); ok {
				product[rel] = true
			}
			switch p {
			case "crypto/aes", "crypto/cipher", "crypto/hkdf":
				t.Errorf("%s/%s imports %s: only the kernel's vault encrypts", creds, n, p)
			}
		}
		ast.Inspect(f, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.SelectorExpr:
				if forbiddenSel[x.Sel.Name] {
					t.Errorf("%s/%s uses the selector %s: credentials receives secrets and never a key", creds, n, x.Sel.Name)
				}
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Wrap" || sel.Sel.Name == "Unwrap") {
					if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "errors" {
						t.Errorf("%s/%s calls %s: credentials never wraps or unwraps a key", creds, n, sel.Sel.Name)
					}
				}
			}
			return true
		})
	}
	if len(cfiles) > 0 {
		if got := sortedKeys(product); !reflect.DeepEqual(got, wantImports) {
			t.Errorf("%s imports %v of the product, want exactly %v", creds, got, wantImports)
		}
	}

	count := func(texts map[string][]byte, s string) int {
		n := 0
		for _, b := range texts {
			n += bytes.Count(b, []byte(s))
		}
		return n
	}
	if n := count(ctexts, `"credential cannot be opened"`); n != 1 {
		t.Errorf(`%s has the text "credential cannot be opened" %d times, want once`, creds, n)
	}
	if n := count(ktexts, `"credential cannot be opened"`); n != 0 {
		t.Errorf(`%s has the text "credential cannot be opened" %d times, want never: the log line is the opener's`, kvault, n)
	}
	for dir, texts := range map[string]map[string][]byte{kvault: ktexts, creds: ctexts} {
		if count(texts, `"vault cache flushed"`) == 0 {
			t.Errorf(`%s lacks the text "vault cache flushed": each cache writes its own line`, dir)
		}
	}
}

// historyLine returns the lines of the History section of an ADR that name sprint 14.2.
func historyLines(doc string) []string {
	_, history, ok := strings.Cut(doc, "\n## History")
	if !ok {
		return nil
	}
	var out []string
	for _, l := range strings.Split(history, "\n") {
		if strings.HasPrefix(l, "- ") && strings.Contains(l, "sprint 14.2") {
			out = append(out, l)
		}
	}
	return out
}

// layoutDirs returns the directories the layout block of the overview names under internal/, as paths of the
// repository, and the names it uses. Names on one line are siblings; a line is the child of the nearest line
// above it that is less indented, under that line's first name.
func layoutDirs(t *testing.T, block string) (dirs []string, names map[string]bool) {
	t.Helper()
	names = map[string]bool{}
	type frame struct {
		indent int
		dir    string
	}
	var stack []frame
	token := regexp.MustCompile(`(?:^|\s)([a-z0-9]+(?:/[a-z0-9]+)*)/(?:\s|$)`)
	inside := false
	for _, line := range strings.Split(block, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if !inside {
			if strings.HasPrefix(line, "internal/") {
				inside = true
				stack = []frame{{0, "internal"}}
			}
			continue
		}
		if indent == 0 {
			break
		}
		for len(stack) > 1 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1].dir
		var first string
		for _, mt := range token.FindAllStringSubmatch(line, -1) {
			dir := parent + "/" + mt[1]
			dirs = append(dirs, dir)
			names[mt[1]] = true
			if first == "" {
				first = dir
			}
		}
		if first != "" {
			stack = append(stack, frame{indent, first})
		}
	}
	return dirs, names
}

// TestTheMoveRecord is T-R136: ADR 0088 records sprint 14.2, ADR 0008 and 0033 have a history line that names
// it, the layout of the overview lists directories that exist, and CONTRIBUTING names the two areas.
func TestTheMoveRecord(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(root(t), "docs", "adr", "0088-*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("docs/adr/0088-*.md: found %v (error %v), want exactly one file", files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	adr := string(b)
	mentionsAll(t, "ADR 0088", adr, "sprint 14.2", "internal/kernel/internal/certbundle", "credentials", "Unsealer", "P-8", "KRN-08", "KRN-10",
		"the fourth exception", "Before 14.2", "Since 14.2", "internal/kernel/<package>", "internal/modules/llmgateway/<package>")
	if !regexp.MustCompile(`(?m)^- \d{4}-\d{2}-\d{2}: amended by sprint 14\.2`).MatchString(adr) {
		t.Error("ADR 0088 has no history line `- <date>: amended by sprint 14.2 ...`")
	}
	for _, name := range []string{"0008-vault-envelope-encryption", "0033-vault-formats-and-key-identifiers"} {
		ok := false
		for _, l := range historyLines(read(t, "docs/adr/"+name+".md")) {
			ok = ok || (strings.Contains(l, "ADR 0088") && strings.Contains(l, "internal/kernel/vault"))
		}
		if !ok {
			t.Errorf("docs/adr/%s.md has no history line of sprint 14.2 that names ADR 0088 and internal/kernel/vault", name)
		}
	}

	overview := read(t, "docs/architecture/overview.md")
	_, section, ok := strings.Cut(overview, "\n## 11. Repository layout")
	if !ok {
		t.Fatal("docs/architecture/overview.md has no section 11, Repository layout")
	}
	if i := strings.Index(section, "\n## "); i >= 0 {
		section = section[:i]
	}
	_, rest, ok := strings.Cut(section, "```\n")
	block, _, ok2 := strings.Cut(rest, "```")
	if !ok || !ok2 {
		t.Fatal("section 11 of the overview has no layout block")
	}
	dirs, names := layoutDirs(t, block)
	if len(dirs) == 0 {
		t.Error("the layout block of the overview names no directory under internal/")
	}
	got := map[string]bool{}
	for _, d := range dirs {
		got[d] = true
		if !isDir(t, d) {
			t.Errorf("the layout block of the overview names %s, which is not a directory", d)
		}
	}
	for _, d := range []string{"internal/kernel", "internal/modules/llmgateway", "internal/modules/llmgateway/credentials"} {
		if !got[d] {
			t.Errorf("the layout block of the overview does not name %s", d)
		}
	}
	for _, stale := range []string{"identity", "worker"} {
		if names[stale] {
			t.Errorf("the layout block of the overview names %s/", stale)
		}
	}
	if strings.Contains(strings.Join(strings.Fields(section), " "), "still sit in the flat tree") {
		t.Error("section 11 of the overview still says the packages sit in the flat tree")
	}
	mentionsAll(t, "CONTRIBUTING.md", read(t, "CONTRIBUTING.md"), "internal/kernel/", "internal/modules/llmgateway/")
}
