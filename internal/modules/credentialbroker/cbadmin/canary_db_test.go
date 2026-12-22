package cbadmin_test

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// canary is a value built at run time that is searched in every output; tail keeps the last four characters, the
// hint, apart from the part that must never show.
func canary(label string) (value, needle string) {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	needle = "canary-" + label + "-" + hex.EncodeToString(b)
	return needle + "-tail", needle
}

func forms(s string) []string {
	return []string{s, base64.StdEncoding.EncodeToString([]byte(s)), base64.RawURLEncoding.EncodeToString([]byte(s)),
		hex.EncodeToString([]byte(s)), url.QueryEscape(s)}
}

// T-1680: a canary secret per scheme through every operation, successes and failures, is in no response, problem,
// log line, audit row, idempotency record, outbox row, metric, nor in the text of any table.
func TestCanary(t *testing.T) {
	t.Parallel()
	w, _ := failingWorld(t, withIdempotency)
	var out, coldLogs strings.Builder
	// sealFailure writes the value through an instance that has opened no key and cannot open one.
	sealFailure := func(path, value string) {
		t.Helper()
		down := &atomic.Bool{}
		down.Store(true)
		cold := apitest.NewOn(t, w.api.DB, apitest.WithBrokerSealer(failingSealer(t, w.api.DB, down)))
		r := cold.Do(t, "PUT", path, w.owner, obj{"secret": value}, nil)
		if r.Status != 503 {
			t.Errorf("a write without the key: %d, want 503\n%s", r.Status, r.Body)
		}
		out.Write(r.Body)
		coldLogs.WriteString(cold.Logs.String())
	}
	do := func(method, path string, b any, want int, hdr ...http.Header) {
		t.Helper()
		r := w.do(t, method, path, b, hdr...)
		if r.Status != want {
			t.Errorf("%s %s: %d, want %d\n%s", method, path, r.Status, want, r.Body)
		}
		out.Write(r.Body)
		fmt.Fprintln(&out, r.Header)
	}
	var needles []string
	for name, scheme := range map[string]obj{
		"header": {"type": "api_key_header", "header_name": "x-api-key"},
		"bearer": {"type": "bearer"},
		"basic":  {"type": "basic", "username": "alice"},
	} {
		value, needle := canary(name)
		needles = append(needles, needle)
		// a basic password is base64 with its user name when presented; search that form too
		needles = append(needles, base64.StdEncoding.EncodeToString([]byte("alice:"+value)))
		do("POST", w.path(), body(name, obj{"scheme": scheme}), 201)
		do("PUT", w.path(name, "credential"), obj{"secret": value}, 200)
		do("PUT", w.path(name, "credential"), obj{"secret": value + "\nsecond line"}, 400)
		do("PUT", w.path(name, "credential"), obj{"secret": value, "extra": 1}, 400)
		do("PUT", w.path(name, "credential"), obj{"secret": []string{value}}, 400)
		do("PUT", w.path(name, "credential"), `{"secret": "`+value, 400)
		do("PUT", w.path("absent", "credential"), obj{"secret": value}, 404)
		idem := http.Header{"Idempotency-Key": {apitest.UniqueName("idem")}}
		do("POST", w.path(), body(name+"-replay", obj{"scheme": scheme}), 201, idem)
		do("POST", w.path(), body(name+"-replay", obj{"scheme": scheme}), 201, idem)
		do("POST", w.path(), body(name+"-replay", obj{"description": value + strings.Repeat("x", 500)}), 400)
		do("POST", w.path(), body(name+"x", obj{"scheme": scheme, "secret": value}), 400)
		do("GET", w.path(name), nil, 200)
		do("GET", w.path(), nil, 200)
		sealFailure(w.path(name, "credential"), value)
		do("PATCH", w.path(name), obj{"base_url": "https://moved.example.test"}, 200)
		do("PUT", w.path(name, "credential"), obj{"secret": value}, 200)
		do("DELETE", w.path(name, "credential"), nil, 200)
		do("DELETE", w.path(name, "credential"), nil, 409)
		do("PUT", w.path(name, "credential"), obj{"secret": value}, 200)
		do("DELETE", w.path(name), nil, 200)
		do("PUT", w.path(name+"-replay", "credential"), obj{"secret": value}, 200)
	}
	places := map[string]string{
		"a response": out.String(),
		"the log":    w.api.Logs.String() + coldLogs.String(),
		"a table":    w.api.Snapshot(t),
		"a metric":   fmt.Sprintf("%+v", w.api.AdminStats(t)),
	}
	for _, needle := range needles {
		for _, form := range forms(needle) {
			for place, text := range places {
				if strings.Contains(text, form) {
					t.Errorf("%s holds a canary secret", place)
				}
			}
		}
	}
}
