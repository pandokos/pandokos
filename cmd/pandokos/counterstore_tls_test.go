package main

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/testcert"
)

// TestValkeyTLS is the proof of TB-9 and TM-61 that the threat model review of December 2026 added: the TLS
// configuration serve builds for the counter store (valkeyTLS, mode verify-full) verifies the chain against
// limits.store.valkey.tls.ca_file and the name against the host of the address dialled. The server is a plain
// TLS listener that reports whether the handshake completed: the password is sent only after it does.
func TestValkeyTLS(t *testing.T) {
	t.Parallel()
	ca, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	other, err := testcert.NewCA(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	caFile := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caFile, ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	loopback := []net.IP{net.ParseIP("127.0.0.1")}

	// handshake starts a TLS server with a certificate of issuer for dns and ips, makes one call to it with a
	// client of the configuration conf, and returns whether the server completed a handshake.
	handshake := func(t *testing.T, issuer *testcert.CA, dns []string, ips []net.IP, conf *tls.Config) bool {
		t.Helper()
		certPEM, keyPEM, err := issuer.Issue(dns, ips, now.Add(-time.Minute), now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatal(err)
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		done := make(chan bool, 1)
		go func() {
			c, err := ln.Accept()
			if err != nil {
				done <- false
				return
			}
			defer c.Close()
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
			_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
			done <- tc.Handshake() == nil
		}()
		client, err := valkey.New(valkey.Options{Addresses: []string{ln.Addr().String()}, Username: "pandokos", Password: secret.New("not-a-password"),
			TLS: conf, Timeout: 2 * time.Second, ConnectTimeout: 2 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = client.Do(ctx, "PING") // fails in every case: the server says nothing after the handshake
		select {
		case ok := <-done:
			return ok
		case <-time.After(5 * time.Second):
			t.Fatal("the client never connected")
			return false
		}
	}

	conf, err := valkeyTLS(config.LimitsStoreValkey{TLS: config.LimitsStoreTLS{Mode: "verify-full", CAFile: caFile}})
	if err != nil || conf == nil {
		t.Fatalf("verify-full: %v %v", conf, err)
	}
	if conf.InsecureSkipVerify || conf.RootCAs == nil || conf.ServerName != "" || conf.MinVersion < tls.VersionTLS12 {
		t.Errorf("verify-full: insecure %v, roots %v, server name %q, minimum version %x", conf.InsecureSkipVerify, conf.RootCAs != nil, conf.ServerName, conf.MinVersion)
	}
	t.Run("the authority of the file and the address's name", func(t *testing.T) {
		if !handshake(t, ca, nil, loopback, conf.Clone()) {
			t.Error("the handshake with a certificate of the authority, for the address dialled, failed")
		}
	})
	t.Run("another authority", func(t *testing.T) {
		if handshake(t, other, nil, loopback, conf.Clone()) {
			t.Error("a certificate of another authority was accepted")
		}
	})
	t.Run("another name", func(t *testing.T) {
		if handshake(t, ca, []string{"valkey.example.test"}, nil, conf.Clone()) {
			t.Error("a certificate that does not name the address dialled was accepted")
		}
	})
	t.Run("disable is no TLS, and an unknown mode is refused", func(t *testing.T) {
		if c, err := valkeyTLS(config.LimitsStoreValkey{TLS: config.LimitsStoreTLS{Mode: "disable"}}); c != nil || err != nil {
			t.Errorf("disable: %v %v", c, err)
		}
		if c, err := valkeyTLS(config.LimitsStoreValkey{TLS: config.LimitsStoreTLS{Mode: "verify-ca", CAFile: caFile}}); c != nil || err == nil {
			t.Errorf("an unknown mode: %v %v", c, err)
		}
	})
}
