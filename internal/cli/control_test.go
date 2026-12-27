package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode"
)

// A text that the server sends may hold a control character. In the text output each one is written as an escape, so that a value
// stays one value on its line and in its cell; -o json writes a JSON escape for it, and the value that a program reads is the same.
func TestControlCharactersAreEscaped(t *testing.T) {
	const text, shown = "a\x1b[2J\x07\u009b31m\x7f\r\nstate: active\tend", `a\x1b[2J\a\u009b31m\x7f\r\nstate: active\tend`
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	q := string(quoted)
	account := `{"id":"` + sid + `","tenant_id":"` + tid + `","name":"billing","description":` + q + `,"state":"active","roles":[` + q + `]}`
	environ := boundsEnviron(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/tenants/" + tid + "/service-accounts":
			sendNow(w, `{"items":[`+account+`],"next_cursor":`+q+`}`)
		case "/v1/tenants/" + tid + "/service-accounts/" + sid:
			sendNow(w, account)
		default:
			w.WriteHeader(http.StatusNotFound)
			sendNow(w, `{"code":"not_found","detail":`+q+`,"request_id":`+q+`,"successor":`+q+`,"errors":[{"field":`+q+`,"message":`+q+`}]}`)
		}
	})
	run := func(args ...string) (string, string) {
		t.Helper()
		var out bytes.Buffer
		_, errs := runTo(t, environ, &out, args...)
		for name, s := range map[string]string{"standard output": out.String(), "standard error": errs} {
			for _, c := range s {
				if unicode.IsControl(c) && c != '\n' {
					t.Errorf("%v: %s holds the control character %U:\n%q", args, name, c, s)
					break
				}
			}
		}
		return out.String(), errs
	}

	for name, args := range map[string][]string{
		"a table":    {"service-account", "list", "--tenant", tid},
		"a resource": {"service-account", "get", "--tenant", tid, sid},
	} {
		if out, _ := run(args...); strings.Count(out, shown) != 2 {
			t.Errorf("%s does not show the escapes:\n%q", name, out)
		}
	}
	if out, _ := run("service-account", "list", "--tenant", tid); strings.Count(out, "\n") != 2 {
		t.Errorf("a table of one item has %d lines, want 2:\n%s", strings.Count(out, "\n"), out)
	}
	if _, errs := run("service-account", "list", "--tenant", tid, "--limit", "1"); !strings.Contains(errs, "more: --cursor "+shown) {
		t.Errorf("the next cursor: %q", errs)
	}
	out, errs := run("service-account", "get", "--tenant", tid, sid2)
	if want := "error: not_found: " + shown + " (request " + shown + ")\n  " + shown + ": " + shown + "\n"; errs != want {
		t.Errorf("a problem prints\n%q, want\n%q", errs, want)
	}
	if want := "successor: " + shown + "\n"; out != want {
		t.Errorf("the successor prints %q, want %q", out, want)
	}

	out, _ = run("service-account", "get", "--tenant", tid, sid, "-o", "json")
	var got struct{ Description string }
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Description != text {
		t.Errorf("-o json gives the description %q (%v), want %q", got.Description, err, text)
	}
}
