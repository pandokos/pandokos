//go:build sprint134

package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// signinRig is a server that answers the three routes of the sign-in provider of an organization and records what it
// receives. Its provider holds a member that no response of the product has (a secret), to show that the CLI prints
// what the schema names and nothing else.
type signinRig struct {
	mu       sync.Mutex
	srv      *httptest.Server
	requests []signinCall
	status   int // the status of the next PUT, 200 when zero
	problem  string
	planted  string
	keyFile  string
}

type signinCall struct{ Method, Path, Body string }

func newSigninRig(t *testing.T) *signinRig {
	t.Helper()
	r := &signinRig{planted: "planted-" + testutil.NewKey(t)}
	provider := func(body map[string]any) map[string]any {
		out := map[string]any{
			"issuer": "https://idp.example.test", "client_id": "pandokos", "client_auth": "basic", "scopes": []string{"openid", "profile", "email"},
			"algorithms": []string{"RS256", "ES256"}, "name_claim": "name", "email_claim": "email", "groups_claim": "groups", "group_rules": []string{},
			"auto_provision": false, "display_name": "", "enabled": true, "client_secret_set_at": "2026-12-17T10:00:00Z",
			"redirect_uri": "https://admin.example.test/v1/auth/oidc/callback", "created_at": "2026-12-17T10:00:00Z", "updated_at": "2026-12-17T10:00:00Z",
			"client_secret": r.planted,
		}
		for k, v := range body {
			if k != "client_secret" {
				out[k] = v
			}
		}
		return out
	}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.requests = append(r.requests, signinCall{req.Method, req.URL.Path, string(b)})
		status, problem := r.status, r.problem
		r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(req.URL.Path, "/signin-provider") {
			w.WriteHeader(404)
			return
		}
		if req.Method == http.MethodPut && problem != "" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "urn:pandokos:problem:" + problem, "title": problem, "status": status, "code": problem, "detail": "fake", "request_id": strings.Repeat("0", 32)})
			return
		}
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		_ = json.NewEncoder(w).Encode(provider(body))
	}))
	t.Cleanup(r.srv.Close)
	r.keyFile = testutil.WriteSecret(t, "key", testutil.NewKey(t))
	return r
}

func (r *signinRig) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return runWith(t, []string{"PANDOKOS_CLI_SERVER=" + r.srv.URL, "PANDOKOS_CLI_KEY_FILE=" + r.keyFile}, args...)
}

func (r *signinRig) last(t *testing.T) signinCall {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.requests) == 0 {
		t.Fatal("the server saw no request")
	}
	return r.requests[len(r.requests)-1]
}

// TestSigninProviderCommands is T-1637, the commands: show, set (the secret from a file or from standard input) and delete.
func TestSigninProviderCommands(t *testing.T) {
	r := newSigninRig(t)
	secretValue := "secret-" + testutil.NewKey(t)
	secretFile := testutil.WriteSecret(t, "client", secretValue)
	const path = "/v1/organizations/acme/signin-provider"

	t.Run("show", func(t *testing.T) {
		code, out, errs := r.run(t, "organization", "signin-provider", "show", "acme")
		if got := r.last(t); code != 0 || got.Method != "GET" || got.Path != path {
			t.Fatalf("show: %d %+v %s", code, got, errs)
		}
		if !strings.Contains(out, "https://idp.example.test") || !strings.Contains(out, "client_secret_set_at") {
			t.Errorf("show prints %q", out)
		}
		if strings.Contains(out+errs, r.planted) {
			t.Error("show prints a member that the schema does not name")
		}
	})

	t.Run("set with a secret file", func(t *testing.T) {
		code, out, errs := r.run(t, "organization", "signin-provider", "set", "acme", "--issuer", "https://login.example.test", "--client-id", "pandokos-cli",
			"--client-secret-file", secretFile, "--client-auth", "post", "--scope", "openid", "--scope", "email", "--algorithm", "ES256",
			"--name-claim", "nick", "--email-claim", "mail", "--groups-claim", "roles",
			"--rule", "organization:organization-admin=admins", "--rule", "tenant:alpha:tenant-admin=alpha", "--auto-provision", "--display-name", "Acme", "--disabled")
		got := r.last(t)
		if code != 0 || got.Method != "PUT" || got.Path != path {
			t.Fatalf("set: %d %+v %s", code, got, errs)
		}
		var body map[string]any
		if err := json.Unmarshal([]byte(got.Body), &body); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"issuer": "https://login.example.test", "client_id": "pandokos-cli", "client_secret": secretValue, "client_auth": "post",
			"name_claim": "nick", "email_claim": "mail", "groups_claim": "roles", "auto_provision": true, "display_name": "Acme", "enabled": false}
		for k, v := range want {
			if body[k] != v {
				t.Errorf("body %s = %v, want %v", k, body[k], v)
			}
		}
		if s, _ := body["scopes"].([]any); len(s) != 2 || s[0] != "openid" || s[1] != "email" {
			t.Errorf("scopes %v", body["scopes"])
		}
		if a, _ := body["algorithms"].([]any); len(a) != 1 || a[0] != "ES256" {
			t.Errorf("algorithms %v", body["algorithms"])
		}
		if g, _ := body["group_rules"].([]any); len(g) != 2 || g[1] != "tenant:alpha:tenant-admin=alpha" {
			t.Errorf("group_rules %v", body["group_rules"])
		}
		if strings.Contains(out+errs, secretValue) || strings.Contains(out+errs, r.planted) {
			t.Error("set prints a secret")
		}
	})

	t.Run("set without a secret keeps it", func(t *testing.T) {
		if code, _, errs := r.run(t, "organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test", "--client-id", "pandokos"); code != 0 {
			t.Fatalf("set: %d %s", code, errs)
		}
		var body map[string]any
		_ = json.Unmarshal([]byte(r.last(t).Body), &body)
		if _, has := body["client_secret"]; has {
			t.Errorf("a secret is sent although none was given: %v", body)
		}
	})

	t.Run("set with the secret on standard input", func(t *testing.T) {
		rd, wr, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = wr.WriteString(secretValue + "-stdin\n")
		wr.Close()
		saved := os.Stdin
		os.Stdin = rd
		defer func() { os.Stdin = saved; rd.Close() }()
		if code, _, errs := r.run(t, "organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test", "--client-id", "pandokos", "--client-secret-file", "-"); code != 0 {
			t.Fatalf("set: %d %s", code, errs)
		}
		var body map[string]any
		_ = json.Unmarshal([]byte(r.last(t).Body), &body)
		if body["client_secret"] != secretValue+"-stdin" {
			t.Errorf("the secret read from standard input: %v", body["client_secret"])
		}
	})

	t.Run("there is no flag for the secret itself", func(t *testing.T) {
		code, _, errs := r.run(t, "organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test", "--client-id", "pandokos", "--client-secret", secretValue)
		if code != 2 || strings.Contains(errs, secretValue) {
			t.Errorf("--client-secret: exit %d, %q", code, errs)
		}
	})

	t.Run("usage", func(t *testing.T) {
		for _, args := range [][]string{
			{"organization", "signin-provider", "set", "acme"},
			{"organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test"},
			{"organization", "signin-provider", "set", "--issuer", "https://idp.example.test", "--client-id", "x"},
			{"organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test", "--client-id", "x", "--client-secret-file", "/no/such/file"},
			{"organization", "signin-provider", "show"},
			{"organization", "signin-provider", "delete"},
		} {
			if code, _, _ := r.run(t, args...); code != 2 && code != 1 {
				t.Errorf("%v: exit %d, want a refusal", args, code)
			}
		}
	})

	t.Run("a refusal of the API", func(t *testing.T) {
		r.mu.Lock()
		r.status, r.problem = 409, "upgrade_pending"
		r.mu.Unlock()
		code, _, errs := r.run(t, "organization", "signin-provider", "set", "acme", "--issuer", "https://idp.example.test", "--client-id", "pandokos", "--client-secret-file", secretFile)
		if code != 1 || !strings.Contains(errs, "upgrade_pending") || strings.Contains(errs, secretValue) {
			t.Errorf("exit %d, %q", code, errs)
		}
	})

	t.Run("delete", func(t *testing.T) {
		code, out, errs := r.run(t, "organization", "signin-provider", "delete", "acme")
		if got := r.last(t); code != 0 || got.Method != "DELETE" || got.Path != path {
			t.Fatalf("delete: %d %+v %s", code, got, errs)
		}
		if strings.Contains(out, r.planted) {
			t.Error("delete prints a secret")
		}
	})
}
