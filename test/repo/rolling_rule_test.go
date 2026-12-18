package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/ownership"
)

// migrationSQLFiles returns the migration files of every owner (the kernel's directory and each module's), as absolute paths.
func migrationSQLFiles(t *testing.T) []string {
	t.Helper()
	dirs, err := ownership.MigrationDirs(root(t))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, d := range dirs {
		m, err := filepath.Glob(filepath.Join(root(t), filepath.FromSlash(d), "*.sql"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	return files
}

// pinSchemaVersion is the schema version of the release pinned in test/upgrade/PREVIOUS: the number of
// migrations that release embeds, read from its commit (or from the schema version make previous-binary wrote).
func pinSchemaVersion(t *testing.T) int {
	t.Helper()
	m := regexp.MustCompile(`(?m)^commit=([0-9a-f]{40})$`).FindStringSubmatch(read(t, "test/upgrade/PREVIOUS"))
	if m == nil {
		t.Fatal("test/upgrade/PREVIOUS has no commit")
	}
	// The migrations of every owner (internal/store before epic 14, the kernel's and each module's after it).
	count := func(names []string) int {
		n := 0
		for _, l := range names {
			if regexp.MustCompile(`^internal/(?:.*/)?migrations/sql/\d{4}_[^/]+\.sql$`).MatchString(strings.TrimSpace(l)) {
				n++
			}
		}
		return n
	}
	tree := func() int {
		cmd := exec.Command("git", "ls-tree", "-r", "--name-only", m[1], "internal")
		cmd.Dir = root(t)
		if out, err := cmd.Output(); err == nil {
			return count(strings.Split(string(out), "\n"))
		}
		return 0
	}
	if n := tree(); n > 0 {
		return n
	}
	// A shallow checkout (CI) does not hold the commit: fetch it, as make previous-binary does.
	fetch := exec.Command("git", "fetch", "--quiet", "--depth=1", "origin", m[1])
	fetch.Dir = root(t)
	if out, err := fetch.CombinedOutput(); err != nil {
		t.Logf("git fetch of the pin's commit: %v\n%s", err, out)
	}
	if n := tree(); n > 0 {
		return n
	}
	if b, err := os.ReadFile(filepath.Join(root(t), "local", "previous", "schema-version")); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 {
			return n
		}
	}
	t.Fatalf("the commit %s of the pin is not in this checkout and make previous-binary has not run: cannot read the pin's schema version", m[1])
	return 0
}

// TestRollingRule is T-R114: every migration from 18 has the header; for one after the pin, K is its own version or at least the
// pin's schema version; each has its upgrade test; the upgrade guide's section 5 states the mechanism; the release
// notes of v0.4.0 say whether the upgrade rolls.
func TestRollingRule(t *testing.T) {
	// Every owner's directory; the upgrade test of a migration sits beside its owner's sql directory.
	files := migrationSQLFiles(t)
	if len(files) < 17 {
		t.Fatalf("migrations: %d files", len(files))
	}
	pin := pinSchemaVersion(t)
	if pin < 17 {
		t.Fatalf("the pin's schema version is %d", pin)
	}
	reHeader := regexp.MustCompile(`^-- pandokos:compatible-from (\d+)$`)
	seen := 0
	for _, f := range files {
		name := filepath.Base(f)
		version, err := strconv.Atoi(name[:4])
		if err != nil {
			t.Errorf("%s: no version in the name", name)
			continue
		}
		if version < 18 {
			continue
		}
		seen++
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		first := strings.SplitN(string(b), "\n", 2)[0]
		m := reHeader.FindStringSubmatch(first)
		if m == nil {
			t.Errorf("%s: the first line is %q, want -- pandokos:compatible-from <K>", name, first)
			continue
		}
		k, _ := strconv.Atoi(m[1])
		if k < 1 || k > version {
			t.Errorf("%s: K %d is outside 1 to %d", name, k, version)
		}
		// A migration released with the pin or before it was held to the promise when it was new.
		if version > pin && k != version && k < pin {
			t.Errorf("%s: K %d is neither the migration's own version %d nor at least the pin's schema version %d: a minor promises one release back", name, k, version, pin)
		}
		up := filepath.Join(filepath.Dir(filepath.Dir(f)), "upgrade_"+name[:4]+"_db_test.go")
		if _, err := os.Stat(up); err != nil {
			t.Errorf("%s has no upgrade test %s", name, filepath.Base(up))
		}
	}
	if seen == 0 {
		t.Error("no migration from 18 on: 0018_schema_compatibility.sql is missing")
	}

	guide := read(t, "docs/operations/upgrade.md")
	section := regexp.MustCompile(`(?ms)^## 5\..*?(?:^## 6\.|\z)`).FindString(guide)
	if section == "" {
		t.Fatal("docs/operations/upgrade.md has no section 5")
	}
	for _, want := range []string{"compatible-from", "--rolling-only", "migration refused", "schema ahead"} {
		if !strings.Contains(section, want) {
			t.Errorf("section 5 of the upgrade guide does not mention %q", want)
		}
	}

	notes := read(t, "docs/releases/v0.4.0.md")
	rolls := false
	for _, l := range strings.Split(notes, "\n") {
		low := strings.ToLower(l)
		if strings.Contains(low, "roll") && regexp.MustCompile(`(?i)(does not roll|cannot roll|can roll|does roll|rolls|rolling upgrade from v0\.3|may roll)`).MatchString(l) && strings.Contains(low, "v0.3") {
			rolls = true
		}
	}
	if !rolls {
		t.Error("the release notes of v0.4.0 do not say, with v0.3 named, whether the upgrade rolls")
	}
}
