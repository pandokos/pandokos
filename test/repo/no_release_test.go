package repo

import (
	"regexp"
	"strings"
	"testing"
)

// TestNothingTags is T-R286: a tag and a release are made by the maintainer. No Makefile, script or workflow creates
// or pushes a tag, or creates or edits a release, but the step of the release workflow that runs on a tag of the
// maintainer and publishes its release.
func TestNothingTags(t *testing.T) {
	// git tag with --list, -l, --points-at, --contains or -v reads tags and makes none.
	tags := regexp.MustCompile(`\bgit( +-[cC] +\S+)* +tag\b`)
	reads := regexp.MustCompile(`\btag +(--list|-l|--points-at|--contains|--verify|-v)\b`)
	forbidden := regexp.MustCompile(`\bgit\b.*\bpush\b.*(--tags|--follow-tags|--mirror|refs/tags/)` +
		`|\bgh +release +(create|edit|upload|delete)` +
		`|\bgh +api\b.*(-X|--method|-f|-F|--field|--input)[ =].*(releases|git/refs|git/tags)` +
		`|\bgh +api\b.*(releases|git/refs|git/tags).* (-X|--method|-f|-F|--field|--input)[ =]`)
	of := regexp.MustCompile(`(^|/)Makefile$|\.mk$|\.sh$|^\.github/`)
	published := 0
	seen := 0
	for _, f := range tracked(t) {
		if !of.MatchString(f) {
			continue
		}
		seen++
		// A command continued on the next line is one command.
		for _, line := range strings.Split(strings.ReplaceAll(read(t, f), "\\\n", " "), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if f == ".github/workflows/release.yml" && strings.Contains(line, `gh release create "$TAG"`) {
				published++
				continue
			}
			if forbidden.MatchString(line) || tags.MatchString(line) && !reads.MatchString(line) {
				t.Errorf("%s: %s", f, strings.TrimSpace(line))
			}
		}
	}
	if seen < 10 || published != 1 {
		t.Errorf("%d files read and %d publishing steps: the check does not see what it checks", seen, published)
	}
}
