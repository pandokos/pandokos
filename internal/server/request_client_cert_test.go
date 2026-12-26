package server

import (
	"context"
	"crypto/tls"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// peerRecord is what the handler under test saw of the TLS connection of one request.
type peerRecord struct {
	peers, chains int
	resumed       bool
	leafRaw       []byte
}

type peerRecorder struct {
	mu   sync.Mutex
	seen []peerRecord
}

func (r *peerRecorder) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rec := peerRecord{}
		if req.TLS != nil {
			rec.peers, rec.chains, rec.resumed = len(req.TLS.PeerCertificates), len(req.TLS.VerifiedChains), req.TLS.DidResume
			if rec.peers > 0 {
				rec.leafRaw = req.TLS.PeerCertificates[0].Raw
			}
		}
		r.mu.Lock()
		r.seen = append(r.seen, rec)
		r.mu.Unlock()
		next.ServeHTTP(w, req)
	})
}

func (r *peerRecorder) last(t *testing.T) peerRecord {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.seen) == 0 {
		t.Fatal("the handler saw no request")
	}
	return r.seen[len(r.seen)-1]
}

// startRecording starts a server whose listeners record what their handlers see of the connection.
func startRecording(t *testing.T, mutate func(*config.Config)) (*Server, *peerRecorder, *peerRecorder) {
	t.Helper()
	up := fakeprovider.New(t)
	cfg := testConfig(t)
	mutate(cfg)
	opts := newOptions(t, up, cfg, &testutil.LogBuffer{}, &fakeAdmin{})
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	inf, adm := &peerRecorder{}, &peerRecorder{}
	srv.inf.srv.Handler = inf.wrap(srv.inf.srv.Handler)
	srv.adm.srv.Handler = adm.wrap(srv.adm.srv.Handler)
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return srv, inf, adm
}

// TestClientCertificateRequested is T-1339: with listeners.inference.tls.request_client_certificate set the
// inference listener asks for a client certificate, with an empty list of authorities, and requires none; what
// a client sends reaches the handler as PeerCertificates, unverified (VerifiedChains empty), whatever its
// authority, validity or usage; a certificate without its key fails the handshake; a resumed session keeps the
// leaf. With the key unset the listener never asks. The administration and health listeners never ask.
func TestClientCertificateRequested(t *testing.T) {
	cert, serverPool := tlsFor(t)
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	pair := func(c *testcert.CA, opts ...testcert.ClientOption) tls.Certificate {
		t.Helper()
		certPEM, keyPEM, err := c.IssueClient(nil, []string{"workload.example.test"}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		kp, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatal(err)
		}
		return kp
	}
	now := time.Now()
	good := pair(ca)
	stranger := pair(other)
	noUsage := pair(ca, testcert.WithoutClientAuth())
	expired := pair(ca, testcert.WithValidity(now.Add(-2*time.Hour), now.Add(-time.Hour)))
	// A certificate whose private key is that of another certificate: the proof of possession fails.
	stolen := tls.Certificate{Certificate: good.Certificate, PrivateKey: stranger.PrivateKey}

	for _, version := range []struct {
		name string
		v    uint16
	}{{"TLS 1.2", tls.VersionTLS12}, {"TLS 1.3", tls.VersionTLS13}} {
		t.Run(version.name+", key set", func(t *testing.T) {
			srv, inf, adm := startRecording(t, func(c *config.Config) {
				c.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert, RequestClientCertificate: true}
				c.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
				c.Listeners.Health.Address = "127.0.0.1:0"
			})
			base := "https://" + srv.InferenceAddr().String()
			// client builds a client that sends c (nil: none) when asked and counts the asks and the
			// authorities the request named.
			var asked, named atomic.Int64
			client := func(c *tls.Certificate, mutate func(*tls.Config)) *http.Client {
				return tlsClient(serverPool, func(cfg *tls.Config) {
					cfg.MinVersion, cfg.MaxVersion = version.v, version.v
					cfg.GetClientCertificate = func(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
						asked.Add(1)
						named.Add(int64(len(info.AcceptableCAs)))
						if c == nil {
							return &tls.Certificate{}, nil
						}
						return c, nil
					}
					if mutate != nil {
						mutate(cfg)
					}
				})
			}
			testutil.Eventually(t, 5*time.Second, "the inference listener", func() bool {
				r, err := getFrom(t, client(nil, nil), base, "/readyz")
				return err == nil && r.StatusCode == 200
			})

			t.Run("no certificate connects", func(t *testing.T) {
				before := asked.Load()
				r, err := getFrom(t, client(nil, nil), base, "/readyz")
				if err != nil || r.StatusCode != 200 {
					t.Fatalf("a client with no certificate: %v %v", r, err)
				}
				if asked.Load() == before {
					t.Error("the listener did not ask for a certificate")
				}
				if rec := inf.last(t); rec.peers != 0 || rec.chains != 0 {
					t.Errorf("handler saw %d peer certificates, %d chains, want none", rec.peers, rec.chains)
				}
			})
			t.Run("a client that has none configured connects", func(t *testing.T) {
				cl := tlsClient(serverPool, func(cfg *tls.Config) { cfg.MinVersion, cfg.MaxVersion = version.v, version.v })
				if r, err := getFrom(t, cl, base, "/readyz"); err != nil || r.StatusCode != 200 {
					t.Fatalf("%v %v", r, err)
				}
			})
			for name, c := range map[string]tls.Certificate{
				"a certificate of the right authority": good,
				"a certificate of any other authority": stranger,
				"a certificate without client usage":   noUsage,
				"an expired certificate":               expired,
			} {
				t.Run("connects with "+name, func(t *testing.T) {
					c := c
					r, err := getFrom(t, client(&c, nil), base, "/readyz")
					if err != nil || r.StatusCode != 200 {
						t.Fatalf("the handshake or the request failed: %v %v", r, err)
					}
					rec := inf.last(t)
					if rec.peers != 1 {
						t.Errorf("PeerCertificates = %d, want 1", rec.peers)
					}
					if rec.chains != 0 {
						t.Errorf("VerifiedChains = %d: the listener verified a chain, and it has no authority to verify against", rec.chains)
					}
					if string(rec.leafRaw) != string(c.Certificate[0]) {
						t.Error("the leaf the handler saw is not the one the client sent")
					}
				})
			}
			t.Run("a certificate without its key fails the handshake", func(t *testing.T) {
				c := stolen
				if _, err := getFrom(t, client(&c, nil), base, "/readyz"); err == nil {
					t.Fatal("the handshake succeeded with a certificate whose key is another's")
				}
			})
			t.Run("no authority names in the request", func(t *testing.T) {
				if named.Load() != 0 {
					t.Errorf("the certificate request named %d authorities, want none", named.Load())
				}
				if asked.Load() == 0 {
					t.Error("the listener never asked")
				}
			})
			t.Run("a resumed session keeps the leaf", func(t *testing.T) {
				c := good
				cl := client(&c, func(cfg *tls.Config) { cfg.ClientSessionCache = tls.NewLRUClientSessionCache(4) })
				cl.Transport.(*http.Transport).DisableKeepAlives = true
				resumed := false
				for i := 0; i < 3; i++ {
					r, err := getFrom(t, cl, base, "/readyz")
					if err != nil || r.StatusCode != 200 {
						t.Fatalf("request %d: %v %v", i, r, err)
					}
					rec := inf.last(t)
					if rec.peers != 1 || string(rec.leafRaw) != string(good.Certificate[0]) {
						t.Errorf("request %d: %d peer certificates: a resumed session lost the leaf", i, rec.peers)
					}
					if rec.resumed {
						resumed = true
					}
				}
				if !resumed {
					t.Fatal("no connection resumed a session: the case does not test resumption")
				}
			})
			t.Run("the administration and health listeners never ask", func(t *testing.T) {
				before := asked.Load()
				c := good
				if r, err := getFrom(t, client(&c, nil), "https://"+srv.AdminAddr().String(), "/healthz"); err != nil || r.StatusCode != 200 {
					t.Fatalf("admin: %v %v", r, err)
				}
				if rec := adm.last(t); rec.peers != 0 {
					t.Errorf("the administration handler saw %d peer certificates", rec.peers)
				}
				if h := srv.HealthAddr(); h != nil {
					if r, err := getFrom(t, client(&c, nil), "http://"+h.String(), "/healthz"); err != nil || r.StatusCode != 200 {
						t.Fatalf("health: %v %v", r, err)
					}
				}
				if asked.Load() != before {
					t.Error("a listener other than the inference listener asked for a client certificate")
				}
			})
		})

		t.Run(version.name+", key unset", func(t *testing.T) {
			srv, inf, _ := startRecording(t, func(c *config.Config) {
				c.Listeners.Inference.TLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
				c.Listeners.Admin.TLS.ListenerTLS = config.ListenerTLS{MinVersion: "TLS1.2", Certificate: cert}
			})
			base := "https://" + srv.InferenceAddr().String()
			var asked atomic.Int64
			c := good
			cl := tlsClient(serverPool, func(cfg *tls.Config) {
				cfg.MinVersion, cfg.MaxVersion = version.v, version.v
				cfg.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
					asked.Add(1)
					return &c, nil
				}
			})
			testutil.Eventually(t, 5*time.Second, "the inference listener", func() bool {
				r, err := getFrom(t, cl, base, "/readyz")
				return err == nil && r.StatusCode == 200
			})
			if asked.Load() != 0 {
				t.Errorf("the client's certificate callback was called %d times: the listener asked with the key unset", asked.Load())
			}
			if rec := inf.last(t); rec.peers != 0 {
				t.Errorf("the handler saw %d peer certificates", rec.peers)
			}
		})
	}
}
