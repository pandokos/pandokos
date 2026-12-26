package repo

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const performanceGuide = "docs/operations/performance.md"

// loadExperiments returns the names of the experiments of the load harness, which its table lists.
func loadExperiments(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z-]+)` \\| X-[0-9]+\\. ").FindAllStringSubmatch(read(t, "test/load/README.md"), -1) {
		names[m[1]] = true
	}
	if len(names) < 10 {
		t.Fatalf("read %d experiments in test/load/README.md", len(names))
	}
	return names
}

// TestPerformanceGuide is T-R230: the guide has a verdict for each target of GW-17, the machine, the date and the commit of
// its figures, names only experiments and Makefile targets that exist, and says what was not measured.
func TestPerformanceGuide(t *testing.T) {
	doc := read(t, performanceGuide)
	for what, re := range map[string]string{
		"the processor": `(?m)^.*Processor @ .*, [0-9]+ CPUs, .*kernel `, "the commit": `commit [0-9a-f]{40}\b`, "the date": `\b[0-9]{1,2} December 2026`,
	} {
		if !regexp.MustCompile(re).MatchString(doc) {
			t.Errorf("the guide does not name %s of its figures", what)
		}
	}
	intro, _, _ := strings.Cut(doc, "\n## ")
	mentionsAll(t, "the introduction of the guide", intro, "shared", "all on it", "not as a promise")

	targets := section(doc, regexp.MustCompile(`(?m)^## 1\. The targets`))
	_, rows := markdownTable(t, targets, "Target", "Load", "Measured", "Verdict")
	verdicts := map[string]bool{"p99 at most 20 ms": false, "5,000 streams": false}
	experiments := loadExperiments(t)
	for _, r := range rows {
		if !regexp.MustCompile(`\b(met|missed)\b`).MatchString(r[3]) {
			t.Errorf("the target %q has no verdict: %q", r[0], r[3])
		}
		if m := regexp.MustCompile(`\(([a-z-]+)\)`).FindStringSubmatch(r[1]); m == nil || !experiments[m[1]] {
			t.Errorf("the target %q (%s) names no experiment that exists", r[0], r[1])
		}
		for w := range verdicts {
			if strings.Contains(r[0], w) {
				verdicts[w] = true
			}
		}
	}
	for w, found := range verdicts {
		if !found {
			t.Errorf("no row of the targets for %q", w)
		}
	}
	if !regexp.MustCompile(`(?m)^## [0-9]+\. What was not measured`).MatchString(doc) {
		t.Error("the guide has no section on what was not measured")
	}

	// Each of the experiments with a figure is named, so that a reader can repeat it, and nothing else is.
	for name := range experiments {
		// The cost of the tool is the direct column of the others; the start with many calls has no figure yet.
		if name != "harness" && name != "cold-start" && !strings.Contains(doc, "`"+name+"`") {
			t.Errorf("the guide does not name the experiment %s", name)
		}
	}
	for _, m := range regexp.MustCompile("\\bX=([a-z,-]+)").FindAllStringSubmatch(doc, -1) {
		for name := range strings.SplitSeq(m[1], ",") {
			if !experiments[name] {
				t.Errorf("X=%s names no experiment", name)
			}
		}
	}
	mk := read(t, "Makefile")
	commands := regexp.MustCompile("(?m)(?:^|`)make ([a-z][a-z-]+)").FindAllStringSubmatch(doc, -1)
	if len(commands) < 4 {
		t.Errorf("the guide names %d commands", len(commands))
	}
	for _, m := range commands {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(m[1]) + `:`).MatchString(mk) {
			t.Errorf("make %s is no target of the Makefile", m[1])
		}
	}
	if !strings.Contains(read(t, "README.md"), performanceGuide) {
		t.Error("README.md does not link the performance guide")
	}
}

// TestFailureSuiteIsCited is T-R231: the failure reference has a row for each dependency, with a test that fails it, and
// cites every test of the failure suite.
func TestFailureSuiteIsCited(t *testing.T) {
	doc := read(t, "docs/reference/failure-behaviour.md")
	rows := map[string]string{ // what a first cell starts with, and a test that its rows must cite
		"PostgreSQL: inference": "TestDatabaseSilent", "PostgreSQL: slow": "TestDatabaseSlow", "PostgreSQL: administration": "TestDatabaseRefusedAdministration",
		"PostgreSQL: brokered calls": "TestBrokeredCallFails", "Slow or silent": "TestCounterStoreSilentAndSlow",
		"Key service: inference, nothing cached": "TestKeyServiceSilent", "Identity provider: token keys": "TestIdentityProviderSilent",
		"Collector": "TestCollectorSlow", "Provider": "TestProviderFails", "Event destination": "TestEventReceiverSilent",
		"External API of a brokered call: refused": "TestBrokeredCallFails", "External API of a brokered call: silent or slow": "TestBrokeredCallFails",
		"External API of a brokered call: cut": "TestBrokeredCallFails",
		"Recognizer: down":                     "TestRecognizerStopped", "Recognizer: slow or silent": "TestRecognizerSlowAndSilent",
		"Worker not running: counters in the store": "TestNoWorkerWithOrganizationCeilings",
	}
	for subject, test := range rows {
		found := false
		for line := range strings.SplitSeq(doc, "\n") {
			if strings.HasPrefix(line, "| "+subject) {
				found = true
				if !strings.Contains(line, "`"+test+"`") {
					t.Errorf("the row %q does not cite %s", subject, test)
				}
			}
		}
		if !found {
			t.Errorf("the failure reference has no row %q", subject)
		}
	}
	files, err := filepath.Glob(filepath.Join(root(t), "test/failures/*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		for _, m := range regexp.MustCompile(`(?m)^func (Test\w+)\(`).FindAllStringSubmatch(read(t, relPath(t, f)), -1) {
			n++
			// It counts the round trips of a call, and nothing fails in it.
			if m[1] != "TestColdCallRoundTrips" && !strings.Contains(doc, "`"+m[1]+"`") {
				t.Errorf("no row of the failure reference cites %s", m[1])
			}
		}
	}
	if n < 15 {
		t.Errorf("read %d tests in test/failures", n)
	}
}

// TestLoadAndFailuresInCI is T-R233: the CI runs the smoke test of the load harness and the failure suite once each, in one
// job, and never makes a figure.
func TestLoadAndFailuresInCI(t *testing.T) {
	ci := read(t, ".github/workflows/ci.yml")
	job := jobBlock(t, "ci.yml", ci, "sentinel")
	for _, command := range []string{"make load-smoke", "make test-failures"} {
		re := regexp.MustCompile(`(?m)^\s+run: ` + command + `$`)
		if n := len(re.FindAllString(ci, -1)); n != 1 || !re.MatchString(job) {
			t.Errorf("ci.yml runs %q %d times, want once, in the job sentinel", command, n)
		}
	}
	if !strings.Contains(job, "test/valkey/up.sh") {
		t.Error("the job sentinel does not start the Valkey that the failure suite needs")
	}
	for name, text := range workflows(t) {
		if regexp.MustCompile(`make load(-data|-up)?(\s|$)`).MatchString(text) {
			t.Errorf("%s makes figures: the machine of the CI is shared", name)
		}
	}
}
