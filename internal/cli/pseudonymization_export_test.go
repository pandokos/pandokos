package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// The destination of the text export of an organization: the document of a change is read from a file, so that no
// header is an argument.
func TestOrganizationExportCommands(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		method, path, body = r.Method, r.URL.Path, string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	environ := []string{"PANDOKOS_CLI_SERVER=" + srv.URL, "PANDOKOS_CLI_KEY_FILE=" + testutil.WriteSecret(t, "key", testutil.NewKey(t))}
	base := "/v1/organizations/" + psTenant + "/pseudonymization/export"
	file := filepath.Join(t.TempDir(), "destination.json")
	const doc = `{"endpoint":"https://collector.example.com","headers":{"X-Key":"v"}}`
	if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args         []string
		method, body string
	}{
		{[]string{"get"}, http.MethodGet, ""},
		{[]string{"set", "--file", file}, http.MethodPut, doc},
		{[]string{"delete"}, http.MethodDelete, ""},
	} {
		args := append(append([]string{"organization", "pseudonymization-export"}, c.args...), "--organization", psTenant)
		code, _, errs := runWith(t, environ, args...)
		if code != 0 || method != c.method || path != base || c.body != "" && !sameJSON(body, c.body) {
			t.Errorf("%v: exit %d, %s %s %s", c.args, code, method, path, errs)
		}
	}
}
