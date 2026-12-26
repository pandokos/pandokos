package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

const reloadTick = 20 * time.Millisecond

// certFiles is the pair of files of one listener and the authority that signs what is written to them.
type certFiles struct {
	t         *testing.T
	ca        *testcert.CA
	pool      *x509.CertPool
	cert, key string
}

func newCertFiles(t *testing.T) *certFiles {
	t.Helper()
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	f := &certFiles{t: t, ca: ca, pool: x509.NewCertPool(), cert: filepath.Join(dir, "tls.crt"), key: filepath.Join(dir, "tls.key")}
	f.pool.AppendCertsFromPEM(ca.CertPEM())
	return f
}

// issue returns a pair that is valid from an hour ago (or from two hours before a past end) until validFor from now.
func (f *certFiles) issue(validFor time.Duration) (certPEM, keyPEM []byte) {
	f.t.Helper()
	now := time.Now()
	certPEM, keyPEM, err := f.ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, now.Add(min(0, validFor)-time.Hour), now.Add(validFor))
	if err != nil {
		f.t.Fatal(err)
	}
	return certPEM, keyPEM
}

// put replaces a file by a rename, so that no reader sees half of it.
func (f *certFiles) put(path string, data []byte) {
	f.t.Helper()
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		f.t.Fatal(err)
	}
}

func (f *certFiles) putPair(certPEM, keyPEM []byte) {
	f.t.Helper()
	f.put(f.cert, certPEM)
	f.put(f.key, keyPEM)
}

// tls returns the settings of a listener with these files, loaded as the start loads them.
func (f *certFiles) tls() config.ListenerTLS {
	f.t.Helper()
	pair, err := tls.LoadX509KeyPair(f.cert, f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	return config.ListenerTLS{CertFile: f.cert, KeyFile: f.key, MinVersion: "TLS1.2", Certificate: &pair}
}

// setAdminTLS gives the administration listener the files, the version and the certificate of v.
func setAdminTLS(c *config.Config, v config.ListenerTLS) {
	t := &c.Listeners.Admin.TLS
	t.CertFile, t.KeyFile, t.MinVersion, t.Certificate = v.CertFile, v.KeyFile, v.MinVersion, v.Certificate
}

func leafOf(t *testing.T, certPEM []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("no PEM block")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

// startReloading starts a server that looks at the files of its listeners every reloadTick.
func startReloading(t *testing.T, mutate func(*config.Config)) (*Server, *testutil.LogBuffer, func()) {
	t.Helper()
	up := fakeprovider.New(t)
	cfg := testConfig(t)
	mutate(cfg)
	logs := &testutil.LogBuffer{}
	opts := newOptions(t, up, cfg, logs, &fakeAdmin{})
	opts.Logger = telemetry.NewLogger(logs, "info")
	srv, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []*listener{srv.inf, srv.adm} {
		if l.certs != nil {
			l.certs.every = reloadTick
		}
	}
	if err := srv.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the server did not stop")
		}
	}
	t.Cleanup(stop)
	return srv, logs, stop
}

// served returns the leaf that a new connection gets.
func served(t *testing.T, addr net.Addr, pool *x509.CertPool) *x509.Certificate {
	t.Helper()
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr.String(), &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates[0]
}

// ticks waits until the holder has looked at the files n more times.
func ticks(t *testing.T, h *certHolder, n int64) {
	t.Helper()
	from := h.looked.Load()
	testutil.Eventually(t, 10*time.Second, "the next looks at the files", func() bool { return h.looked.Load() >= from+n })
}

// TestListenerCertificateReload is T-2490: on both listeners a new valid pair is served to a new connection
// without a restart, an open connection keeps the certificate it began with, and each listener follows its own
// files.
func TestListenerCertificateReload(t *testing.T) {
	inf, adm := newCertFiles(t), newCertFiles(t)
	inf.putPair(inf.issue(time.Hour))
	adm.putPair(adm.issue(time.Hour))
	srv, logs, _ := startReloading(t, func(c *config.Config) {
		c.Listeners.Inference.TLS = inf.tls()
		setAdminTLS(c, adm.tls())
	})
	for _, l := range []struct {
		name  string
		files *certFiles
		addr  net.Addr
		h     *certHolder
	}{{"inference", inf, srv.InferenceAddr(), srv.inf.certs}, {"admin", adm, srv.AdminAddr(), srv.adm.certs}} {
		t.Run(l.name, func(t *testing.T) {
			before := served(t, l.addr, l.files.pool)
			open := tlsClient(l.files.pool, nil)
			first, err := getFrom(t, open, "https://"+l.addr.String(), "/healthz")
			if err != nil {
				t.Fatal(err)
			}
			certPEM, keyPEM := l.files.issue(2 * time.Hour)
			want := leafOf(t, certPEM)
			l.files.putPair(certPEM, keyPEM)
			testutil.Eventually(t, 10*time.Second, "the new certificate", func() bool { return served(t, l.addr, l.files.pool).Equal(want) })

			again, err := getFrom(t, open, "https://"+l.addr.String(), "/healthz")
			if err != nil {
				t.Fatal(err)
			}
			if !first.TLS.PeerCertificates[0].Equal(before) || !again.TLS.PeerCertificates[0].Equal(before) {
				t.Error("the open connection did not keep the certificate it began with")
			}
			ticks(t, l.h, 3)
			state := srv.Certificates()[l.name]
			if state.Reloaded != 1 || !state.NotAfter.Equal(want.NotAfter) {
				t.Errorf("state %+v, want one reload and the end %v", state, want.NotAfter)
			}
			var lines int
			for _, line := range logs.Find(t, "listener certificate reloaded") {
				if line["listener"] != l.name {
					continue
				}
				lines++
				if line["not_after"] != want.NotAfter.UTC().Format(time.RFC3339) {
					t.Errorf("not_after = %v, want %v", line["not_after"], want.NotAfter)
				}
			}
			if lines != 1 {
				t.Errorf("%d lines for one reload", lines)
			}
		})
	}
	if n := srv.Certificates()["inference"].Reloaded; n != 1 {
		t.Errorf("the reload of the administration listener changed the inference listener: %d reloads", n)
	}
}

// TestListenerCertificateNotReloaded is T-2491: files that do not hold a pair that is valid now leave the served
// certificate in place, are counted at each look and logged once for each change after three looks, with a class and nothing
// of the files; the pair that follows is served.
func TestListenerCertificateNotReloaded(t *testing.T) {
	for _, c := range []struct {
		name, class string
		write       func(f *certFiles)
	}{
		{"a key that does not match", config.ListenerPairInvalid, func(f *certFiles) { _, k := f.issue(time.Hour); f.put(f.key, k) }},
		{"a certificate whose key is not there yet", config.ListenerPairInvalid, func(f *certFiles) { c, _ := f.issue(time.Hour); f.put(f.cert, c) }},
		{"an expired leaf", config.ListenerPairExpired, func(f *certFiles) { f.putPair(f.issue(-time.Minute)) }},
		{"a truncated certificate", config.ListenerPairInvalid, func(f *certFiles) {
			c, k := f.issue(time.Hour)
			f.putPair(c[:len(c)/2], k)
		}},
		{"a truncated key", config.ListenerPairInvalid, func(f *certFiles) {
			c, k := f.issue(time.Hour)
			f.putPair(c, k[:len(k)/2])
		}},
		{"a file that is gone", config.ListenerPairUnreadable, func(f *certFiles) {
			if err := os.Remove(f.key); err != nil {
				f.t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newCertFiles(t)
			f.putPair(f.issue(time.Hour))
			srv, logs, _ := startReloading(t, func(cfg *config.Config) { cfg.Listeners.Inference.TLS = f.tls() })
			h := srv.inf.certs
			before := served(t, srv.InferenceAddr(), f.pool)
			ticks(t, h, 2)
			if state := srv.Certificates()["inference"]; state.Failed != 0 || state.Reloaded != 0 {
				t.Fatalf("files that did not change: %+v", state)
			}

			c.write(f)
			testutil.Eventually(t, 10*time.Second, "the warning", func() bool { return len(logs.Find(t, "listener certificate not reloaded")) > 0 })
			ticks(t, h, 4)
			lines := logs.Find(t, "listener certificate not reloaded")
			if len(lines) != 1 {
				t.Errorf("%d lines for one change", len(lines))
			}
			if lines[0]["listener"] != "inference" || lines[0]["error_class"] != c.class || lines[0]["level"] != "WARN" {
				t.Errorf("line %v, want the class %q", lines[0], c.class)
			}
			for _, part := range []string{f.cert, f.key, "BEGIN"} {
				if strings.Contains(logs.String(), part) {
					t.Errorf("the log holds %q", part)
				}
			}
			if !served(t, srv.InferenceAddr(), f.pool).Equal(before) {
				t.Error("the served certificate changed")
			}
			state := srv.Certificates()["inference"]
			if state.Failed < 3 || state.Reloaded != 0 || !state.NotAfter.Equal(before.NotAfter) {
				t.Errorf("state %+v, want at least three failures, no reload and the end of the served certificate", state)
			}

			certPEM, keyPEM := f.issue(3 * time.Hour)
			f.putPair(certPEM, keyPEM)
			want := leafOf(t, certPEM)
			testutil.Eventually(t, 10*time.Second, "the pair that follows", func() bool { return served(t, srv.InferenceAddr(), f.pool).Equal(want) })
		})
	}
}

// TestListenerCertificateFailuresByLook drives the looks one by one: a pair whose second file comes a look later
// is served and never logged; the third look in a row that fails is logged; a new change that fails is counted
// from one again and logged again; files put back as they were are no reload; the same content written again is
// no reload either.
func TestListenerCertificateFailuresByLook(t *testing.T) {
	f := newCertFiles(t)
	firstCert, firstKey := f.issue(time.Hour)
	f.putPair(firstCert, firstKey)
	settings := f.tls()
	logs := &testutil.LogBuffer{}
	h := newCertHolder(config.Defaults(), "admin", &settings, telemetry.NewLogger(logs, "info"))
	expect := func(step string, reloaded, failed int64, warnings int) {
		t.Helper()
		if s := h.state(); s.Reloaded != reloaded || s.Failed != failed {
			t.Errorf("%s: %d reloads and %d failures, want %d and %d", step, s.Reloaded, s.Failed, reloaded, failed)
		}
		if n := len(logs.Find(t, "listener certificate not reloaded")); n != warnings {
			t.Errorf("%s: %d warnings, want %d", step, n, warnings)
		}
	}
	h.look()
	h.look()
	expect("no change", 0, 0, 0)

	certPEM, keyPEM := f.issue(2 * time.Hour)
	f.put(f.cert, certPEM)
	h.look()
	expect("half of a pair", 0, 1, 0)
	f.put(f.key, keyPEM)
	h.look()
	expect("the other half", 1, 1, 0)

	f.putPair(certPEM, keyPEM)
	h.look()
	expect("the same content again", 1, 1, 0)

	f.put(f.cert, firstCert)
	h.look()
	h.look()
	expect("two failures", 1, 3, 0)
	h.look()
	h.look()
	expect("four failures", 1, 5, 1)
	f.put(f.cert, []byte("not a certificate"))
	h.look()
	h.look()
	expect("another change, two failures", 1, 7, 1)
	h.look()
	expect("another change, three failures", 1, 8, 2)
	f.put(f.cert, certPEM)
	h.look()
	expect("the served pair put back", 1, 8, 2)
	if got := h.current().Leaf; !got.Equal(leafOf(t, certPEM)) {
		t.Error("the served certificate is not the last valid one")
	}
}

// TestListenerCertificateChangedBeforeTheFirstLook: the files that change between the start's reading of them and
// the first look are seen.
func TestListenerCertificateChangedBeforeTheFirstLook(t *testing.T) {
	f := newCertFiles(t)
	f.putPair(f.issue(time.Hour))
	settings := f.tls()
	certPEM, keyPEM := f.issue(2 * time.Hour)
	f.putPair(certPEM, keyPEM)
	h := newCertHolder(config.Defaults(), "inference", &settings, telemetry.NewLogger(&testutil.LogBuffer{}, "info"))
	h.look()
	if !h.current().Leaf.Equal(leafOf(t, certPEM)) {
		t.Error("the change before the first look was not seen")
	}
}

// TestListenerCertificateLinkSwap is T-2492: the files of a mounted Kubernetes Secret are links through a
// directory link that is replaced as a whole; the new pair is seen, also when its files have the size and the
// time of the old ones.
func TestListenerCertificateLinkSwap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	f := newCertFiles(t)
	dir := t.TempDir()
	at := time.Now().Add(-time.Hour)
	version := func(name string, certPEM, keyPEM []byte) {
		t.Helper()
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
		for file, data := range map[string][]byte{"tls.crt": certPEM, "tls.key": keyPEM} {
			p := filepath.Join(dir, name, file)
			if err := os.WriteFile(p, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(name, filepath.Join(dir, "..data_tmp")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")); err != nil {
			t.Fatal(err)
		}
	}
	oldCert, oldKey := f.issue(time.Hour)
	// The new pair is padded to the size of the old one, or the old one to that of the new: blank lines after a PEM block mean nothing.
	newCert, newKey := f.issue(2 * time.Hour)
	pad := func(a, b []byte) ([]byte, []byte) {
		n := max(len(a), len(b))
		return append(a, bytes.Repeat([]byte("\n"), n-len(a))...), append(b, bytes.Repeat([]byte("\n"), n-len(b))...)
	}
	oldCert, newCert = pad(oldCert, newCert)
	oldKey, newKey = pad(oldKey, newKey)

	version("..1", oldCert, oldKey)
	for _, file := range []string{"tls.crt", "tls.key"} {
		if err := os.Symlink(filepath.Join("..data", file), filepath.Join(dir, file)); err != nil {
			t.Fatal(err)
		}
	}
	f.cert, f.key = filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	srv, _, _ := startReloading(t, func(c *config.Config) { setAdminTLS(c, f.tls()) })
	ticks(t, srv.adm.certs, 2)
	version("..2", newCert, newKey)
	want := leafOf(t, newCert)
	testutil.Eventually(t, 10*time.Second, "the new version", func() bool { return served(t, srv.AdminAddr(), f.pool).Equal(want) })
	if s := srv.Certificates()["admin"]; s.Failed != 0 || s.Reloaded != 1 {
		t.Errorf("state %+v, want one reload and no failure", s)
	}
}

// TestHandshakesDuringReloads opens connections while the pair is replaced again and again: every handshake
// succeeds with one whole pair, and a client whose session began under an earlier certificate still connects.
func TestHandshakesDuringReloads(t *testing.T) {
	f := newCertFiles(t)
	f.putPair(f.issue(time.Hour))
	srv, _, _ := startReloading(t, func(c *config.Config) { c.Listeners.Inference.TLS = f.tls() })
	base := "https://" + srv.InferenceAddr().String()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		client := tlsClient(f.pool, func(c *tls.Config) { c.ClientSessionCache = tls.NewLRUClientSessionCache(4) })
		client.Transport.(*http.Transport).DisableKeepAlives = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if r, err := client.Get(base + "/healthz"); err != nil {
					t.Errorf("a connection during a reload: %v", err)
					return
				} else {
					_ = r.Body.Close()
				}
			}
		}()
	}
	for i := range 10 {
		n := srv.Certificates()["inference"].Reloaded
		f.putPair(f.issue(time.Duration(i+2) * time.Hour))
		testutil.Eventually(t, 10*time.Second, "a reload", func() bool { return srv.Certificates()["inference"].Reloaded > n })
	}
	close(stop)
	wg.Wait()
}

// TestReloadKeepsClientCertificateRequest: after a reload the listener still asks for a client certificate, and a
// session resumed across the reload hands over the client's leaf, unverified, for the check that every request
// makes against the authorities of the token's issuer.
func TestReloadKeepsClientCertificateRequest(t *testing.T) {
	f := newCertFiles(t)
	f.putPair(f.issue(time.Hour))
	certPEM, keyPEM, err := f.ca.IssueClient(nil, []string{"workload.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	srv, inf, _ := startRecording(t, func(c *config.Config) {
		c.Listeners.Inference.TLS = f.tls()
		c.Listeners.Inference.TLS.RequestClientCertificate = true
	})
	base := "https://" + srv.InferenceAddr().String()
	resuming := tlsClient(f.pool, func(c *tls.Config) {
		c.Certificates, c.ClientSessionCache = []tls.Certificate{pair}, tls.NewLRUClientSessionCache(4)
	})
	resuming.Transport.(*http.Transport).DisableKeepAlives = true
	fresh := tlsClient(f.pool, func(c *tls.Config) { c.Certificates = []tls.Certificate{pair} })
	if _, err := getFrom(t, resuming, base, "/healthz"); err != nil {
		t.Fatal(err)
	}
	f.putPair(f.issue(2 * time.Hour))
	srv.inf.certs.look() // the loop of this server looks once a minute
	if n := srv.Certificates()["inference"].Reloaded; n != 1 {
		t.Fatalf("%d reloads, want 1", n)
	}
	for name, client := range map[string]*http.Client{"resumed": resuming, "new": fresh} {
		if _, err := getFrom(t, client, base, "/healthz"); err != nil {
			t.Fatal(err)
		}
		rec := inf.last(t)
		if rec.resumed != (name == "resumed") {
			t.Errorf("%s: resumed = %v", name, rec.resumed)
		}
		if rec.peers != 1 || rec.chains != 0 || !bytes.Equal(rec.leafRaw, pair.Certificate[0]) {
			t.Errorf("%s: the handler saw %d certificates and %d chains, want the client's leaf, unverified", name, rec.peers, rec.chains)
		}
	}
}

// TestCertificateLoopStops: the files are not looked at any more once the server has stopped.
func TestCertificateLoopStops(t *testing.T) {
	f := newCertFiles(t)
	f.putPair(f.issue(time.Hour))
	srv, _, stop := startReloading(t, func(c *config.Config) { c.Listeners.Inference.TLS = f.tls() })
	ticks(t, srv.inf.certs, 1)
	stop()
	time.Sleep(3 * reloadTick) // a look that had begun ends
	n := srv.inf.certs.looked.Load()
	time.Sleep(5 * reloadTick)
	if got := srv.inf.certs.looked.Load(); got != n {
		t.Errorf("%d looks after the stop", got-n)
	}
}

// TestCertificatesOfPlaintextListeners: a listener in clear text has no state.
func TestCertificatesOfPlaintextListeners(t *testing.T) {
	srv, _, _ := startReloading(t, func(*config.Config) {})
	if got := srv.Certificates(); len(got) != 0 {
		t.Errorf("%v, want nothing", got)
	}
}

// TestListenerKeyOpenToOthersIsNotReloaded: with security.strict_secret_files on, a new key file that others can
// access is not loaded, and is once its mode is right, with no other change; with the setting off it is loaded.
func TestListenerKeyOpenToOthersIsNotReloaded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("files have no such mode on Windows")
	}
	for _, strict := range []bool{true, false} {
		f := newCertFiles(t)
		f.putPair(f.issue(time.Hour))
		settings := f.tls()
		cfg := config.Defaults()
		cfg.Security.StrictSecretFiles = strict
		logs := &testutil.LogBuffer{}
		h := newCertHolder(cfg, "admin", &settings, telemetry.NewLogger(logs, "info"))
		h.look()
		f.putPair(f.issue(2 * time.Hour))
		if err := os.Chmod(f.key, 0o644); err != nil {
			t.Fatal(err)
		}
		for range certificateWarnAfter {
			h.look()
		}
		if !strict {
			if s := h.state(); s.Reloaded != 1 || s.Failed != 0 {
				t.Errorf("the setting off: %+v, want one reload", s)
			}
			continue
		}
		lines := logs.Find(t, "listener certificate not reloaded")
		if s := h.state(); s.Reloaded != 0 || s.Failed != certificateWarnAfter || len(lines) != 1 || lines[0]["error_class"] != config.ListenerPairOpen {
			t.Fatalf("the setting on: %+v, %v: want no reload and one line of the class %q", s, lines, config.ListenerPairOpen)
		}
		if err := os.Chmod(f.key, 0o640); err != nil {
			t.Fatal(err)
		}
		h.look()
		if s := h.state(); s.Reloaded != 1 {
			t.Errorf("after chmod 0640: %+v, want one reload", s)
		}
	}
}
