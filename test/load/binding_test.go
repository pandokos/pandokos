//go:build load

package load_test

// Calls whose token is bound to the client certificate of the connection (RFC 8705), beside calls with a token that is
// not, on connections that are kept and on one new connection, and so one handshake, for every call. One token is used
// for all calls of a run.

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/testcert"
)

func certificateBinding(t *testing.T, x *experiment) {
	const audience, subject = "pandokos-load", "bound-workload"
	idp := fakeidp.Start(t, fakeidp.Options{})
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	w := x.world(t, worldOptions{env: []string{"PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost", "PANDOKOS_UPSTREAM_TLS_CA_FILE=" + idp.CAFile()}})

	authority, err := testcert.NewCA(2 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	certificate, private, err := authority.IssueClient([]string{"spiffe://load.example.test/workload"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	thumbprint, err := testcert.Thumbprint(certificate)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := func(name string, content []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	authorityFile, certFile, keyFile := file("authority.pem", authority.CertPEM()), file("client.pem", certificate), file("client.key", private)

	tn := w.tenants.Add("bound")
	issuer := fixture.IDOf(t, w.cli(t, tn.OrgKey, "organization-issuer", "create", "--organization", tn.Organization, "--name", "idp",
		"--issuer", idp.Issuer(), "--audience", audience, "--client-ca-file", authorityFile))
	w.cli(t, tn.Admin, "subject-mapping", "create", "--tenant", tn.ID, "--issuer", issuer, "--subject", subject, "--service-account", tn.SA)

	// Both listeners serve TLS from here on, and the inference listener asks for a client certificate.
	pem, err := os.ReadFile(serverCA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	w.proc.Stop(t)
	w.inst.Env = append(w.inst.Env,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+serverKey,
		"PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+serverKey,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE=true")
	w.proc = w.inst.Serve(t)
	w.proc.Scheme, w.proc.CAFile = "https", serverCA
	w.proc.Client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	w.proc.Ready(t)
	// The first call with a token fetches the keys of the issuer.
	w.awaitStatus(t, w.through(), idp.Sign("ES256", idp.Standard(subject, audience, time.Hour)))

	body := chat(text2KB, false)
	var setups []setup
	for _, fresh := range []bool{false, true} {
		for _, bound := range []bool{false, true} {
			name, connections := "token not bound, no certificate", "connections kept"
			flags := []string{"-tls-ca", serverCA}
			if bound {
				name = "token bound to the certificate"
				flags = append(flags, "-tls-cert", certFile, "-tls-key", keyFile)
			}
			if fresh {
				connections = "a new connection for every call"
				flags = append(flags, "-new-connections")
			}
			setups = append(setups, setup{variant: name + ", " + connections, driver: flags,
				config: map[string]string{"listeners.inference.tls.request_client_certificate": "true"},
				callers: func(int) []drive.Caller {
					claims := idp.Standard(subject, audience, 30*time.Minute)
					if bound {
						claims = claims.WithConfirmation(thumbprint)
					}
					return []drive.Caller{caller(w.through(), idp.Sign("ES256", claims), body)}
				}})
		}
	}
	w.measure(t, calls(200, 20*time.Second), setups...)
}
