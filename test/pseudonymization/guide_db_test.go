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
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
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
	w := newWorld(t)
	// The guide protects under a policy that lists person and phone.
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{"person", "phone"}})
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
	// The list of the kinds is shortened in the guide: each kind it shows is as the answer has it, for a tenant with
	// no country and a catalogue of what the guide says.
	c := &w.rec.catalogue.Value
	c.Countries = []string{"DE", "ES", "FR", "GB", "IT", "US"}
	c.Kinds["person"] = recognizer.KindInfo{Level: "measured",
		Measured: []recognizer.Pair{{Language: "it", Country: "IT"}, {Language: "en", Country: "GB"}}}
	c.Kinds["vat"] = recognizer.KindInfo{Level: "measured", Countries: []string{"DE", "ES", "FR", "GB", "IT"}}
	kinds := worldOn(t, w.d, w.server).send(t, http.MethodGet, "/kinds", nil)
	type listed struct {
		Recognizer string           `json:"recognizer"`
		Languages  []string         `json:"languages"`
		Countries  []string         `json:"countries"`
		Kinds      []map[string]any `json:"kinds"`
	}
	var got, want listed
	kinds.JSON(t, &got)
	if err := json.Unmarshal([]byte(next()), &want); err != nil || len(want.Kinds) == 0 {
		t.Fatalf("the example of the kinds: %d kinds, %v", len(want.Kinds), err)
	}
	if got.Recognizer != want.Recognizer || !reflect.DeepEqual(got.Languages, want.Languages) || !reflect.DeepEqual(got.Countries, want.Countries) {
		t.Errorf("GET /kinds: %q %v %v", got.Recognizer, got.Languages, got.Countries)
	}
	for _, k := range want.Kinds {
		if !slices.ContainsFunc(got.Kinds, func(g map[string]any) bool { return reflect.DeepEqual(g, k) }) {
			t.Errorf("GET /kinds does not answer the kind %v as the guide shows it", k["kind"])
		}
	}
	if len(blocks) != 0 {
		t.Errorf("%d examples of the guide are not run", len(blocks))
	}
}
