package pseudonymization_test

// The guide of the module is run as it is written: each request of its examples against the API, and each answer
// compared with what comes back.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// whatChanges are the members of an answer that are other at every run.
var whatChanges = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{32}|\d{4}-\d\d-\d\dT[0-9:.]+Z)$`)

func steady(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, y := range x {
			x[k] = steady(y)
		}
	case []any:
		for i, y := range x {
			x[i] = steady(y)
		}
	case string:
		if whatChanges.MatchString(x) {
			return "…"
		}
	}
	return v
}

func TestGuideExamples(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "operations", "pseudonymization.md"))
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	for _, m := range regexp.MustCompile("(?s)```json\n(.*?)```").FindAllStringSubmatch(string(raw), -1) {
		blocks = append(blocks, m[1])
	}
	w := newWorld(t).detecting(t)
	w.rec.people("Anna", "Luca", "Bianchi")
	next := func() string {
		t.Helper()
		if len(blocks) == 0 {
			t.Fatal("the guide has fewer examples than the test runs")
		}
		b := blocks[0]
		blocks = blocks[1:]
		return b
	}
	at := 0
	// call sends a request of the guide, or none, and compares the answer with the next example.
	call := func(method, path, request string, status int) {
		t.Helper()
		at++
		var body any
		if request != "" {
			body = request
		}
		r := w.send(t, method, path, body)
		if r.Status != status {
			t.Fatalf("example %d, %s %s: %d %q (fields %v)", at, method, path, r.Status, r.Problem(), fields(r))
		}
		var got, want any
		if err := json.Unmarshal(r.Body, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(next()), &want); err != nil {
			t.Fatalf("example %d: the answer in the guide is not JSON: %v", at, err)
		}
		if got, want = steady(got), steady(want); !reflect.DeepEqual(got, want) {
			g, _ := json.Marshal(got)
			t.Errorf("example %d, %s %s: the API answers %s", at, method, path, g)
		}
	}
	post := func(path string) { t.Helper(); call(http.MethodPost, path, next(), http.StatusOK) }

	post("/people/register")
	post("/protect")
	post("/restore")
	post("/check")
	post("/people/remove")
	post("/scopes/configure")
	post("/scopes/describe")
	call(http.MethodGet, "/scopes?limit=1", "", http.StatusOK)
	call(http.MethodGet, "/settings", "", http.StatusOK)
	call(http.MethodPatch, "/settings", next(), http.StatusOK)
	// The contact that turns out to be the same one.
	w.protected(t, "contact-1998", "Luca Bianchi")
	post("/scopes/retire")
	call(http.MethodPost, "/protect", `{"scope":"contact-1998","texts":[{"text":"Luca"}]}`, http.StatusConflict)
	post("/erase")
	if len(blocks) != 0 {
		t.Errorf("%d examples of the guide are not run", len(blocks))
	}
}
