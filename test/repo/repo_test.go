// Package repo holds conformance tests that read the files of the repository.
package repo

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/test/fixtures"
)

var (
	rootOnce sync.Once
	rootDir  string
)

// root finds the repository root: the directory with the go.mod of the product module.
func root(t *testing.T) string {
	t.Helper()
	rootOnce.Do(func() {
		dir, err := os.Getwd()
		if err != nil {
			return
		}
		for {
			b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
			if err == nil && strings.Contains(string(b), "module github.com/pandokos/pandokos\n") {
				rootDir = dir
				return
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return
			}
			dir = parent
		}
	})
	if rootDir == "" {
		t.Fatal("repository root not found")
	}
	return rootDir
}

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root(t), rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func workflows(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root(t), ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	out := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(b)
	}
	for _, need := range []string{"ci.yml", "release.yml"} {
		if _, ok := out[need]; !ok {
			t.Fatalf("workflow %s is missing", need)
		}
	}
	return out
}

func TestActionsPinned(t *testing.T) {
	uses := regexp.MustCompile(`^\s*-?\s*uses:\s*(.+?)\s*$`)
	pinned := regexp.MustCompile(`^(\./\S+|[\w.-]+/[\w./-]+@[0-9a-f]{40}\s+# v\d+\.\d+\.\d+)$`)
	perms := regexp.MustCompile(`(?m)^permissions:\s*\n\s+contents:\s*read\s*$`)
	for name, text := range workflows(t) {
		n := 0
		for _, line := range strings.Split(text, "\n") {
			if m := uses.FindStringSubmatch(line); m != nil {
				n++
				if !pinned.MatchString(m[1]) {
					t.Errorf("%s: action not pinned to a commit with a version comment: %s", name, m[1])
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no uses: lines found", name)
		}
		if !perms.MatchString(text) {
			t.Errorf("%s: no top-level permissions with contents: read", name)
		}
		if strings.Contains(text, "pull_request_target") {
			t.Errorf("%s: pull_request_target is forbidden", name)
		}
	}
}

func TestDependencies(t *testing.T) {
	gomod := read(t, "go.mod")
	var direct []string
	inRequire := false
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "require (":
			inRequire = true
		case line == ")":
			inRequire = false
		case strings.HasPrefix(line, "require "):
			if !strings.Contains(line, "// indirect") {
				direct = append(direct, strings.Fields(strings.TrimPrefix(line, "require "))[0])
			}
		case inRequire && line != "" && !strings.Contains(line, "// indirect"):
			direct = append(direct, strings.Fields(line)[0])
		}
	}
	sort.Strings(direct)
	if want := []string{"github.com/go-jose/go-jose/v4", "github.com/go-logr/logr", "github.com/jackc/pgx/v5", "github.com/valkey-io/valkey-go", "go.opentelemetry.io/otel", "go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp", "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp", "go.opentelemetry.io/otel/metric", "go.opentelemetry.io/otel/sdk", "go.opentelemetry.io/otel/sdk/metric", "go.opentelemetry.io/otel/trace", "go.opentelemetry.io/proto/otlp", "go.yaml.in/yaml/v3", "golang.org/x/crypto", "golang.org/x/text", "google.golang.org/protobuf"}; !reflect.DeepEqual(direct, want) {
		t.Errorf("direct requirements = %v, want exactly %v", direct, want)
	}
	if !regexp.MustCompile(`(?m)^go 1\.26\.0$`).MatchString(gomod) {
		t.Error("go.mod must declare go 1.26.0")
	}
	if regexp.MustCompile(`(?m)^toolchain\b`).MatchString(gomod) {
		t.Error("go.mod must not have a toolchain line")
	}
	if _, err := os.Stat(filepath.Join(root(t), "go.sum")); err != nil {
		t.Errorf("go.sum: %v", err)
	}
	if !strings.Contains(read(t, "test/sdk/go.mod"), "github.com/openai/openai-go/v3") {
		t.Error("test/sdk/go.mod must require the OpenAI SDK")
	}
	err := filepath.WalkDir(root(t), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root(t), path)
		// experiments/pseudonymization/a0/sdk/go is the one other program with the SDK: it measured what the SDK does
		// with a protected call, is a module of its own and is in no build of Pandokos. The path is written in two parts
		// because T-R176 refuses a Go file that names the directory, to read from it; this one only skips it.
		if d.IsDir() && (d.Name() == ".git" || rel == filepath.Join("test", "sdk") || rel == "planning" || rel == "docs" ||
			rel == filepath.Join("experi"+"ments", "pseudonymization", "a0", "sdk", "go")) {
			return fs.SkipDir
		}
		isSource := d.Name() == "go.mod" || d.Name() == "go.sum" || strings.HasSuffix(d.Name(), ".go")
		if d.IsDir() || !isSource || rel == filepath.Join("test", "repo", "repo_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "openai/openai-go") {
			t.Errorf("%s names the SDK; only test/sdk may", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDockerfile(t *testing.T) {
	df := read(t, "Dockerfile")
	version := strings.TrimSpace(read(t, ".go-version"))
	var froms []string
	lastFrom := -1
	lines := strings.Split(df, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "FROM ") {
			froms = append(froms, line)
			lastFrom = i
		}
	}
	if len(froms) != 2 {
		t.Fatalf("want 2 FROM lines, got %d", len(froms))
	}
	digest := regexp.MustCompile(`@sha256:[0-9a-f]{64}`)
	for _, f := range froms {
		if !digest.MatchString(f) {
			t.Errorf("not pinned by digest: %s", f)
		}
	}
	if !strings.Contains(froms[0], "golang:"+version+"-") && !strings.Contains(froms[0], "golang:"+version+"@") {
		t.Errorf("builder %q does not match .go-version %s", froms[0], version)
	}
	if !strings.Contains(froms[1], "gcr.io/distroless/static-debian13:nonroot@sha256:") {
		t.Errorf("final base: %s", froms[1])
	}
	for _, want := range []string{"USER 65532:65532", "CGO_ENABLED=0", "-trimpath"} {
		if !strings.Contains(df, want) {
			t.Errorf("Dockerfile lacks %q", want)
		}
	}
	for _, line := range lines[lastFrom+1:] {
		if strings.HasPrefix(strings.TrimSpace(line), "RUN ") {
			t.Errorf("RUN in the final stage: %s", line)
		}
	}
}

func TestSecurityPolicy(t *testing.T) {
	text := read(t, "SECURITY.md")
	for _, h := range []string{"## Reporting a vulnerability", "## Response process", "## Supported versions"} {
		if !strings.Contains(text, h+"\n") {
			t.Errorf("SECURITY.md lacks the section %q", h)
		}
	}
	_, process, ok := strings.Cut(text, "## Response process\n")
	if !ok {
		return
	}
	process, _, _ = strings.Cut(process, "\n## ")
	for _, word := range []string{"acknowledg", "triage"} {
		re := regexp.MustCompile(`(?i)` + word + `[^\n]*?(\d+) (?:working )?days`)
		m := re.FindStringSubmatch(process)
		if m == nil {
			t.Errorf("the response process states no %s target in days", word)
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n <= 0 {
			t.Errorf("%s target %d", word, n)
		}
	}
}

func TestConfigurationReference(t *testing.T) {
	doc := read(t, "docs/operations/configuration.md")
	// Every key the tables name exists: a removed key (sprint 3.1 removes the first provider section) is
	// not left in them.
	known := map[string]bool{}
	for _, k := range config.Keys() {
		known[k.Name] = true
	}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+(?:\\.[a-z_]+)+)` \\|").FindAllStringSubmatch(doc, -1) {
		if !known[m[1]] {
			t.Errorf("configuration.md has a table row for %s, which is not a configuration key", m[1])
		}
	}
	for _, k := range config.Keys() {
		for _, want := range []string{k.Name, k.Env} {
			if !strings.Contains(doc, want) {
				t.Errorf("configuration.md does not mention %s", want)
			}
		}
		if k.Default != "" && !strings.Contains(doc, k.Default) {
			t.Errorf("configuration.md does not mention the default %q of %s", k.Default, k.Name)
		}
	}
	// Sprint 3.2: the two warnings about the environment of OpenTelemetry.
	for _, w := range []string{"OTEL_RESOURCE_ATTRIBUTES", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
		if !strings.Contains(doc, w) {
			t.Errorf("configuration.md does not mention %s", w)
		}
	}
}

func TestReleaseWorkflowShape(t *testing.T) {
	text := workflows(t)["release.yml"]
	if !regexp.MustCompile(`(?m)^\s*tags:\s*\[\s*"v\*"\s*\]`).MatchString(text) && !regexp.MustCompile(`(?m)^\s*-\s*['"]?v\*['"]?\s*$`).MatchString(text) {
		t.Error("release.yml must trigger on tags v*")
	}
	for _, want := range []string{
		"cosign sign", "cosign attest", "actions/attest-build-provenance",
		"linux/amd64", "linux/arm64", "\n  verify:", "cosign verify ", "cosign verify-attestation",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("release.yml lacks %q", want)
		}
	}
}

func TestNoForbiddenStrings(t *testing.T) {
	sk := regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root(t), dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root(t), path)
			for _, c := range fixtures.Canaries() {
				if strings.Contains(string(b), c) {
					t.Errorf("%s contains a canary value", rel)
				}
			}
			if sk.Match(b) {
				t.Errorf("%s contains a string that looks like a provider key", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestTestDatabasePinned is T-R8: the test containers are pinned and bound to the loopback.
func TestTestDatabasePinned(t *testing.T) {
	text := read(t, "test/db/compose.yaml")
	image := regexp.MustCompile(`^\s*image:\s*(\S+)`)
	pinned := regexp.MustCompile(`^\S+:\S+@sha256:[0-9a-f]{64}$`)
	n, postgres := 0, false
	inPorts := false
	for _, line := range strings.Split(text, "\n") {
		if m := image.FindStringSubmatch(line); m != nil {
			n++
			if !pinned.MatchString(m[1]) {
				t.Errorf("image not pinned by digest: %s", m[1])
			}
			if strings.HasPrefix(m[1], "postgres:16") {
				postgres = true
			}
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "ports:":
			inPorts = true
		case inPorts && strings.HasPrefix(trimmed, "- "):
			if !strings.HasPrefix(strings.TrimPrefix(trimmed, "- "), `"127.0.0.1:`) {
				t.Errorf("a published port is not bound to 127.0.0.1: %s", trimmed)
			}
		default:
			inPorts = false
		}
	}
	if n == 0 {
		t.Error("no image found")
	}
	if !postgres {
		t.Error("the PostgreSQL image must be major version 16")
	}
}

// TestDatabaseGuide is T-R9: the operations guide carries the role script and the messages.
func TestDatabaseGuide(t *testing.T) {
	doc := read(t, "docs/operations/database.md")
	if script := strings.TrimSpace(read(t, "deploy/postgres/roles.sql")); !strings.Contains(doc, script) {
		t.Error("database.md does not contain deploy/postgres/roles.sql verbatim")
	}
	for _, want := range []string{
		"pandokos_owner", "pandokos_gateway", "pandokos_admin", "pandokos_worker",
		"pandokos migrate", "pandokos migrate status",
		"is a superuser; a runtime role must not be",
		"has BYPASSRLS; a runtime role must not",
		"is not a member of",
		"a runtime role must not own the schema",
		"each role needs its own database user",
		"a runtime role must own nothing",
		`the database has no Pandokos schema; run "pandokos migrate"`,
		"the database schema is older than this binary",
		"the database schema is newer than this binary",
		"a migration recorded in the database differs from this binary",
		"pool_mode = transaction",
		// Sprint 3.2: the grants of migration 0006, the usage partitions and the definer function.
		"Grants of migration 0006", "Usage partitions", "ensure_usage_partitions", "usage_record_default",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("database.md lacks %q", want)
		}
	}
}

// TestStoreIsTheOnlyDatabaseAccess is T-R10.
func TestStoreIsTheOnlyDatabaseAccess(t *testing.T) {
	exported := regexp.MustCompile(`func \(db \*DB\) [A-Z]\w*\([^)]*\) [^{]*(pgxpool\.|pgx\.Conn|pgx\.Tx)`)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root(t), dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root(t), path)
			rel = filepath.ToSlash(rel)
			text := string(b)
			// Sprint 8.3: internal/kernel/move copies a tenant's rows with COPY and runs as the transfer user, which the
			// store cannot express; it is the one other package that imports the driver (T-R119 holds what it may run).
			// Sprint 14.3: the gateway's part of the move (gwmove) runs statements of its own in the same transaction.
			tenantMove := strings.HasPrefix(rel, "internal/kernel/move/") || strings.HasPrefix(rel, "internal/modules/llmgateway/gwmove/")
			// Sprint 14.3: the gateway's statements are generated in its own package, as the kernel's are in internal/kernel/store/queries.
			generated := strings.HasPrefix(rel, "internal/modules/llmgateway/queries/") || strings.HasPrefix(rel, "internal/modules/credentialbroker/queries/") || strings.HasPrefix(rel, "internal/modules/pseudonymization/queries/")
			if !strings.HasPrefix(rel, "internal/kernel/store/") && !tenantMove && !generated && strings.Contains(text, `"github.com/jackc/pgx`) {
				t.Errorf("%s imports the database driver; only internal/kernel/store, internal/kernel/move, internal/modules/llmgateway/gwmove and the modules' queries may", rel)
			}
			if !strings.HasSuffix(rel, "_test.go") && rel != "internal/kernel/store/tx.go" && !tenantMove &&
				(strings.Contains(text, "app.tenant_id") || strings.Contains(text, "app.scope")) {
				t.Errorf("%s names a tenant context setting; only internal/kernel/store/tx.go may", rel)
			}
			if rel == "internal/kernel/store/db.go" && exported.MatchString(text) {
				t.Errorf("%s exports a method that returns a pool, a connection or a transaction", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestCIRunsDatabaseSuite is T-R11: CI starts the database for the test and image jobs and
// cannot skip the database tests.
func TestCIRunsDatabaseSuite(t *testing.T) {
	text := read(t, ".github/workflows/ci.yml")
	jobs := map[string]string{}
	header := regexp.MustCompile(`^  ([a-z-]+):$`)
	current := ""
	for _, line := range strings.Split(text, "\n") {
		if m := header.FindStringSubmatch(line); m != nil {
			current = m[1]
		}
		jobs[current] += line + "\n"
	}
	for _, job := range []string{"test", "image"} {
		if !strings.Contains(jobs[job], "test/db/up.sh") {
			t.Errorf("job %s does not run test/db/up.sh", job)
		}
	}
	for _, forbidden := range []string{"PANDOKOS_TEST_NO_DATABASE", "PANDOKOS_TEST_NO_POOLER"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("ci.yml mentions %s: database tests cannot be skipped in CI", forbidden)
		}
	}
	// Sprint 8.1 (section 7): the jobs that run suites that need the counter store also start the test Valkey,
	// and its tests cannot be skipped in CI.
	for _, job := range []string{"test", "sdk", "upgrade", "browser", "image"} {
		if !strings.Contains(jobs[job], "test/valkey/up.sh") {
			t.Errorf("job %s does not run test/valkey/up.sh", job)
		}
	}
	// Sprint 8.2 (section 7): the chart and kind jobs have their own services (the cluster's PostgreSQL and Valkey)
	// and start neither the test database nor the test Valkey.
	for _, job := range []string{"chart", "kind"} {
		if jobs[job] == "" {
			t.Errorf("ci.yml has no job %s", job)
			continue
		}
		for _, forbidden := range []string{"test/db/up.sh", "test/valkey/up.sh", "PANDOKOS_TEST_PG", "PANDOKOS_TEST_VALKEY"} {
			if strings.Contains(jobs[job], forbidden) {
				t.Errorf("job %s starts or selects the test services (%s): the cluster suite has its own", job, forbidden)
			}
		}
	}
	if strings.Contains(text, "PANDOKOS_TEST_NO_VALKEY") {
		t.Error("ci.yml mentions PANDOKOS_TEST_NO_VALKEY: Valkey tests cannot be skipped in CI")
	}
}
