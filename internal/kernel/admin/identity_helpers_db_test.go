package admin_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// The API tests of sprint 13.2 skip, through apitest.Need, until the part that adds their operations has landed;
// with PANDOKOS_STRICT_13_2=1 they run and fail for the missing operation. They follow the document of part C3.

// status fails unless the response has the status; with a code it fails unless the problem has it too.
func status(t *testing.T, what string, r *apitest.Response, want int, code ...string) {
	t.Helper()
	if r.Status != want {
		t.Errorf("%s: status %d (%s), want %d\n%s", what, r.Status, r.Problem(), want, r.Body)
		return
	}
	if len(code) > 0 && r.Problem() != code[0] {
		t.Errorf("%s: problem %q, want %q", what, r.Problem(), code[0])
	}
}

// object decodes the JSON object of a response that must have the status.
func object(t *testing.T, what string, r *apitest.Response, want int) map[string]any {
	t.Helper()
	if r.Status != want {
		t.Fatalf("%s: status %d (%s), want %d\n%s", what, r.Status, r.Problem(), want, r.Body)
	}
	var m map[string]any
	r.JSON(t, &m)
	return m
}

// text reads a string member of an object, "" when it is not one.
func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// items reads the list of a page: the "items" member.
func items(t *testing.T, what string, r *apitest.Response) []map[string]any {
	t.Helper()
	m := object(t, what, r, http.StatusOK)
	raw, _ := m["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		o, _ := v.(map[string]any)
		out = append(out, o)
	}
	return out
}

func hasItem(list []map[string]any, key, value string) bool {
	for _, o := range list {
		if text(o, key) == value {
			return true
		}
	}
	return false
}

// newIdem is a header with an idempotency key that no other request has.
func newIdem() http.Header { return http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}} }

// noSecret fails if the body of a response holds any of the values.
func noSecret(t *testing.T, what string, r *apitest.Response, values ...string) {
	t.Helper()
	for _, v := range values {
		if v != "" && strings.Contains(string(r.Body), v) {
			t.Errorf("%s: the response holds a secret", what)
		}
	}
}

func mustTenantID(t *testing.T, id string) tenant.ID {
	t.Helper()
	tid, err := tenant.ParseID(id)
	if err != nil {
		t.Fatal(err)
	}
	return tid
}

// member reads an object member of an object; empty when it is not one.
func member(m map[string]any, key string) map[string]any {
	o, _ := m[key].(map[string]any)
	return o
}
