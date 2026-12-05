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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
)

const certIdentity = "spiffe://cluster.example.test/ns/payments/sa/checkout"

// TestCertificateRevocationAcrossProcesses is T-1332: a client certificate that two gateways serve stops being
// served by both within the bound of ADR 0030 (the cache lifetimes, 60 s here; the notification makes it a few seconds) when its mapping is
// deleted, or when its scope is disabled, through the administration process. The caches live 60 s, so only
// the notification to the other processes can explain a refusal within 5 s: expiry cannot.
func TestCertificateRevocationAcrossProcesses(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"mapping deleted", "scope disabled"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			clientCA, err := testcert.NewCA(time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			caFile := filepath.Join(dir, "client-ca.pem")
			if err := os.WriteFile(caFile, clientCA.CertPEM(), 0o600); err != nil {
				t.Fatal(err)
			}
			serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
			certPEM, keyPEM, err := clientCA.IssueClient([]string{certIdentity}, nil)
			if err != nil {
				t.Fatal(err)
			}
			pair, err := tls.X509KeyPair(certPEM, keyPEM)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			pem, _ := os.ReadFile(serverCA)
			roots.AppendCertsFromPEM(pem)
			client := NewSchemeClient(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}})

			env := []string{"PANDOKOS_CACHE_PRINCIPAL_TTL=60s", "PANDOKOS_CACHE_CREDENTIAL_TTL=60s", "PANDOKOS_CACHE_CATALOG_TTL=60s", "PANDOKOS_CACHE_LIMITS_TTL=60s"}
			w := New(t)
			w.ProcessClient = client
			w.Start("admin", env...)
			w.Catalogue()
			w.Start("worker", env...)
			gwEnv := append(append([]string(nil), env...),
				"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+serverKey,
				"PANDOKOS_LISTENERS_INFERENCE_TLS_CLIENT_CA_FILE="+caFile)
			w.Start("gateway", gwEnv...)
			w.Start("gateway", gwEnv...)
			gws := w.Gateways()
			tn := w.AddTenant("certs")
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
			out := w.CLI(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "inference", "cert-caller")
			sa := reUUID.FindString(out)
			if sa == "" {
				t.Fatalf("no service account ID in %q", out)
			}
			code, scope := api(w.Inst.PlatformKey, http.MethodPost, "/v1/certificate-scopes",
				map[string]any{"tenant_id": tn.ID, "kind": "uri", "pattern": "spiffe://cluster.example.test/ns/payments/"})
			if code != 201 {
				t.Fatalf("POST /v1/certificate-scopes: %d %v", code, scope)
			}
			code, mapping := api(tn.Admin, http.MethodPost, "/v1/tenants/"+tn.ID+"/certificate-mappings",
				map[string]any{"scope_id": scope["id"], "identity": certIdentity, "service_account_id": sa})
			if code != 201 {
				t.Fatalf("POST certificate-mappings: %d %v", code, mapping)
			}

			call := func(g *instance.Process) (int, error) {
				req, _ := http.NewRequest(http.MethodPost, "https://"+g.Inference+"/openai/v1/chat/completions",
					strings.NewReader(`{"model":"`+fakeprovider.ModelBasic+`","messages":[{"role":"user","content":"call"}]}`))
				req.Header.Set("Content-Type", "application/json")
				resp, err := client.Do(req)
				if err != nil {
					return 0, err
				}
				defer resp.Body.Close()
				_, _ = io.Copy(io.Discard, resp.Body)
				return resp.StatusCode, nil
			}
			for i, g := range gws {
				if code, err := call(g); err != nil || code != http.StatusOK {
					t.Fatalf("warm-up call with the certificate on gateway %d: %d %v", i, code, err)
				}
			}
			start := time.Now()
			if how == "mapping deleted" {
				if code, _ := api(tn.Admin, http.MethodDelete, "/v1/tenants/"+tn.ID+"/certificate-mappings/"+mapping["id"].(string), nil); code != 204 {
					t.Fatalf("DELETE mapping: %d", code)
				}
			} else if code, _ := api(w.Inst.PlatformKey, http.MethodPatch, "/v1/certificate-scopes/"+scope["id"].(string), map[string]any{"enabled": false}); code != 200 {
				t.Fatalf("PATCH scope: %d", code)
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
						break
					}
					if time.Since(start) > 15*time.Second {
						t.Fatalf("gateway %d still serves the certificate after 15 s (%s)", i, how)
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
