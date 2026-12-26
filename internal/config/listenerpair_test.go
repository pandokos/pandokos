package config

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

// TestReadListenerPair covers the reading of the files of a listener by a running process: it accepts what the
// start accepts, and names each refusal by a class.
func TestReadListenerPair(t *testing.T) {
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	issue := func(from, to time.Duration) (certPEM, keyPEM []byte) {
		t.Helper()
		certPEM, keyPEM, err := ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, now.Add(from), now.Add(to))
		if err != nil {
			t.Fatal(err)
		}
		return certPEM, keyPEM
	}
	cert, private := issue(-time.Minute, time.Hour)
	_, stranger := issue(-time.Minute, time.Hour)
	oldCert, oldPrivate := issue(-2*time.Hour, -time.Hour)
	earlyCert, earlyPrivate := issue(time.Hour, 2*time.Hour)
	for _, c := range []struct {
		name       string
		cert, key  []byte // nil: no file
		wantReason string
	}{
		{"a valid pair", cert, private, ""},
		{"the key of another certificate", cert, stranger, ListenerPairInvalid},
		{"a truncated certificate", cert[:len(cert)/2], private, ListenerPairInvalid},
		{"a truncated key", cert, private[:len(private)/2], ListenerPairInvalid},
		{"an empty certificate", []byte{}, private, ListenerPairInvalid},
		{"no certificate file", nil, private, ListenerPairUnreadable},
		{"no key file", cert, nil, ListenerPairUnreadable},
		{"a file over the bound", make([]byte, maxCAFileBytes+1), private, ListenerPairUnreadable},
		{"an expired certificate", oldCert, oldPrivate, ListenerPairExpired},
		{"a certificate of the future", earlyCert, earlyPrivate, ListenerPairNotYetValid},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			tl := &ListenerTLS{CertFile: filepath.Join(dir, "tls.crt"), KeyFile: filepath.Join(dir, "tls.key")}
			for path, data := range map[string][]byte{tl.CertFile: c.cert, tl.KeyFile: c.key} {
				if data == nil {
					continue
				}
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			pair, reason := Defaults().ReadListenerPair(tl)
			if reason != c.wantReason {
				t.Fatalf("reason %q, want %q", reason, c.wantReason)
			}
			if (pair != nil) != (reason == "") {
				t.Fatalf("a pair (%v) with the reason %q", pair != nil, reason)
			}
			if pair != nil && pair.Leaf == nil {
				t.Error("the pair has no parsed leaf")
			}
		})
	}
}
