package topology

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
)

// TestBindingChangeAcrossProcesses is T-1359: two gateways with the key set and warm caches (60 s) stop
// accepting a token when the administration process sets the flag of its registration, or removes the authority
// the certificate chains to, within a few seconds: only the notification to the other processes can explain a
// refusal within 5 s, expiry cannot. A removed authority is refused as well on a connection that resumes the TLS
// session of an earlier one, whose handshake sends no certificate.
func TestBindingChangeAcrossProcesses(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"the flag set", "the authority removed", "the authority removed, resumed sessions"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			authority, err := testcert.NewCA(time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
			certPEM, keyPEM, err := authority.IssueClient([]string{"spiffe://cluster.example.test/ns/bound/sa/one"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			pair, err := tls.X509KeyPair(certPEM, keyPEM)
			if err != nil {
				t.Fatal(err)
			}
			thumbprint, err := testcert.Thumbprint(certPEM)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			pem, _ := os.ReadFile(serverCA)
			roots.AppendCertsFromPEM(pem)
			removed, resumes := how != "the flag set", how == "the authority removed, resumed sessions"
			client := NewSchemeClient(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}})

			idp := fakeidp.Start(t, fakeidp.Options{})
			env := []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=60s", "PANDOKOS_CACHE_CREDENTIAL_TTL=60s", "PANDOKOS_CACHE_CATALOG_TTL=60s", "PANDOKOS_CACHE_LIMITS_TTL=60s",
				"PANDOKOS_UPSTREAM_TLS_CA_FILE=" + idp.CAFile()}
			w := New(t)
			w.ProcessClient = client
			w.Start("admin", env...)
			w.Catalogue()
			w.Start("worker", env...)
			gwEnv := append(append([]string(nil), env...),
				"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+serverKey,
				"PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE=true")
			w.Start("gateway", gwEnv...)
			w.Start("gateway", gwEnv...)
			gws := w.Gateways()
			tn := w.AddTenant("bound")
			w.Inst.Canaries.Add(string(keyPEM))

			api := func(key, method, path string, body any) (int, map[string]any) {
				t.Helper()
				k, _ := os.ReadFile(key)
				var rd io.Reader
				if body != nil {
					b, _ := json.Marshal(body)
					rd = bytes.NewReader(b)
				}
				req, _ := http.NewRequestWithContext(context.Background(), method, "http://"+w.Admin().Admin+path, rd)
				req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(k)))
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				b, _ := io.ReadAll(resp.Body)
				var out map[string]any
				_ = json.Unmarshal(b, &out)
				return resp.StatusCode, out
			}
			sa := reUUID.FindString(w.CLI(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "inference", "bound-caller"))
			if sa == "" {
				t.Fatal("no service account ID")
			}
			const audience = "pandokos-topology-bound"
			code, issuer := api(tn.OrgKey, http.MethodPost, "/v1/organizations/"+tn.Organization+"/token-issuers", map[string]any{
				"name": "idp", "issuer": idp.Issuer(), "audience": audience, "client_certificate_authorities": string(authority.CertPEM())})
			if code != 201 {
				t.Fatalf("POST token-issuers: %d %v", code, issuer)
			}
			issuerID, _ := issuer["id"].(string)
			w.CLI(tn.Admin, "subject-mapping", "create", "--tenant", tn.ID, "--issuer", issuerID, "--subject", "workload", "--service-account", sa)

			// The token of the test: bound to the certificate in the second case, unbound in the first.
			claims := idp.Standard("workload", audience, 30*time.Minute)
			if removed {
				claims = claims.WithConfirmation(thumbprint)
			}
			token := idp.Sign("ES256", claims)
			callers := map[*instance.Process]*http.Client{}
			for _, g := range gws {
				callers[g] = client
				if resumes { // sessions are kept by the name of the server, which the two gateways share
					callers[g] = NewSchemeClient(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, ClientSessionCache: tls.NewLRUClientSessionCache(8)})
				}
			}
			var resumed bool // whether the connection of the last call resumed a session
			call := func(g *instance.Process) (int, error) {
				req, _ := http.NewRequest(http.MethodPost, "https://"+g.Inference+"/openai/v1/chat/completions",
					strings.NewReader(`{"model":"`+fakeprovider.ModelBasic+`","messages":[{"role":"user","content":"call"}]}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				req.Close = resumes // each call on a connection of its own
				resp, err := callers[g].Do(req)
				if err != nil {
					return 0, err
				}
				resumed = resp.TLS.DidResume
				defer resp.Body.Close()
				_, _ = io.Copy(io.Discard, resp.Body)
				return resp.StatusCode, nil
			}
			for i, g := range gws {
				if code, err := call(g); err != nil || code != http.StatusOK {
					t.Fatalf("warm-up call on gateway %d: %d %v", i, code, err)
				}
			}
			start := time.Now()
			change := map[string]any{"require_certificate_binding": true}
			if removed {
				change = map[string]any{"client_certificate_authorities": ""}
			}
			if code, body := api(tn.OrgKey, http.MethodPatch, "/v1/organizations/"+tn.Organization+"/token-issuers/"+issuerID, change); code != 200 {
				t.Fatalf("PATCH token-issuer: %d %v", code, body)
			}
			for i, g := range gws {
				var took time.Duration
				for {
					code, err := call(g)
					if err == nil && code != http.StatusOK {
						took = time.Since(start)
						if code != http.StatusUnauthorized {
							t.Errorf("gateway %d refused with %d, want 401", i, code)
						}
						if resumes && !resumed {
							t.Errorf("gateway %d: the refused call did not resume a session, so the case proves nothing", i)
						}
						break
					}
					if time.Since(start) > 15*time.Second {
						t.Fatalf("gateway %d still serves the token after 15 s (%s)", i, how)
					}
					time.Sleep(50 * time.Millisecond)
				}
				t.Logf("%s: refused on gateway %d after %v", how, i, took)
				if took > 5*time.Second {
					t.Errorf("gateway %d refused after %v, want within 5 s", i, took)
				}
			}
		})
	}
}
