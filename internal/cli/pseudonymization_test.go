package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

const psTenant = "0190b3a0-0000-7000-8000-000000001964"

type psCall struct{ Method, Path, Body string }

// psServer answers every operation of the module and keeps the requests.
type psServer struct {
	mu      sync.Mutex
	calls   []psCall
	retired bool
	environ []string
}

func newPSServer(t *testing.T) *psServer {
	t.Helper()
	s := &psServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, psCall{r.Method, r.URL.Path, string(b)})
		retired := s.retired
		s.mu.Unlock()
		if retired {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:pandokos:problem:scope_retired", "title": "scope_retired", "status": 409,
				"code": "scope_retired", "detail": "fake", "request_id": strings.Repeat("0", 32), "successor": "contact-new"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	s.environ = []string{"PANDOKOS_CLI_SERVER=" + srv.URL, "PANDOKOS_CLI_KEY_FILE=" + testutil.WriteSecret(t, "key", testutil.NewKey(t))}
	return s
}

func (s *psServer) last() (psCall, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		return psCall{}, 0
	}
	return s.calls[len(s.calls)-1], len(s.calls)
}

// TestPseudonymizationCommands is T-1964: one command for each operation; the texts and the people come from a
// file or from standard input; no flag takes a person's value; a retired scope prints the successor.
func TestPseudonymizationCommands(t *testing.T) {
	s := newPSServer(t)
	for _, words := range []string{"protect", "restore", "check", "register", "remove", "erase", "retire",
		"scope list", "scope describe", "scope configure", "settings get", "settings update", "kinds"} {
		args := append(append([]string{"pseudonymization"}, strings.Fields(words)...), "--help")
		code, out, errs := runWith(t, s.environ, args...)
		if code != 0 {
			t.Errorf("pseudonymization %s --help: exit %d %s", words, code, errs)
		}
		for _, flag := range []string{"-text ", "-name ", "-phone ", "-email ", "-value ", "-person "} {
			if strings.Contains(out+errs, "  "+flag) || strings.Contains(out+errs, "-"+flag) {
				t.Errorf("pseudonymization %s takes a value by the flag %s", words, strings.TrimSpace(flag))
			}
		}
	}

	name := "Qq" + "personname"
	phone := "39" + "0000000000"
	base := "/v1/tenants/" + psTenant + "/pseudonymization"
	documents := map[string]struct{ path, body string }{
		"protect":  {"/protect", `{"scope":"contact-1","texts":[{"text":"` + name + `"}]}`},
		"restore":  {"/restore", `{"scope":"contact-1","texts":["<NAME_1>"],"strict":true}`},
		"check":    {"/check", `{"scope":"contact-1","texts":["<NAME_1>"]}`},
		"register": {"/people/register", `{"scope":"contact-1","people":[{"id":"person-1","phones":["` + phone + `"]}]}`},
	}
	same := func(a, b string) bool {
		var x, y any
		if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
			return false
		}
		l, _ := json.Marshal(x)
		r, _ := json.Marshal(y)
		return string(l) == string(r)
	}
	for command, d := range documents {
		file := filepath.Join(t.TempDir(), "request.json")
		if err := os.WriteFile(file, []byte(d.body), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, from := range []string{file, "-"} {
			if from == "-" {
				rd, wr, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				_, _ = wr.WriteString(d.body)
				wr.Close()
				saved := os.Stdin
				os.Stdin = rd
				t.Cleanup(func() { os.Stdin = saved; _ = rd.Close() })
			}
			_, before := s.last()
			code, _, errs := runWith(t, s.environ, "pseudonymization", command, "--tenant", psTenant, "--file", from)
			call, n := s.last()
			if code != 0 || n != before+1 {
				t.Errorf("%s --file %s: exit %d, %d requests %s", command, filepath.Base(from), code, n-before, errs)
				continue
			}
			if call.Method != http.MethodPost || call.Path != base+d.path || !same(call.Body, d.body) {
				t.Errorf("%s: %s %s, or another document", command, call.Method, call.Path)
			}
		}
	}

	s.mu.Lock()
	s.retired = true
	s.mu.Unlock()
	file := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(file, []byte(documents["protect"].body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runWith(t, s.environ, "pseudonymization", "protect", "--tenant", psTenant, "--file", file)
	if code == 0 || !strings.Contains(out, "contact-new") {
		t.Errorf("a retired scope: exit %d, the successor on standard output: %v", code, strings.Contains(out, "contact-new"))
	}
	if strings.Contains(out+errs, name) {
		t.Error("the refused call prints what it sent")
	}
}
