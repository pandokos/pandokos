package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// The CLI talks to the address it was given and to no other: a redirect is an error that names the address it points to,
// and nothing is sent there.
func TestRedirectsAreNotFollowed(t *testing.T) {
	var mu sync.Mutex
	var reached []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		reached = append(reached, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(b))
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer other.Close()
	labelled := testutil.WriteSecret(t, "value", testutil.NewKey(t))
	for _, status := range []int{301, 302, 303, 307, 308} {
		environ := boundsEnviron(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+r.URL.Path+"?state=not-shown", status)
		})
		for name, args := range map[string][]string{
			"a read":   {"tenant", "list"},
			"a write":  {"credential", "create", "--tenant", tid, "--provider", "openai", "--secret-file", labelled, "label"},
			"a stream": {"audit", "export", "--tenant", tid},
		} {
			t.Run(name+" "+strconv.Itoa(status), func(t *testing.T) {
				code, errs := runTo(t, environ, io.Discard, args...)
				if code != 1 || !strings.Contains(errs, "redirect to "+other.URL+"/") || strings.Contains(errs, "not-shown") {
					t.Errorf("exit %d, want 1 and the address of the redirect\n%s", code, errs)
				}
			})
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, r := range reached {
		t.Errorf("the address of the redirect was sent %q", r)
	}
}
