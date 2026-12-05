// Command testclient writes a throw-away client certificate authority and client certificates into a
// directory, for test/idp/up.sh. The key of the authority stays in memory; the client keys are written
// with mode 0600. It prints no key material. One run makes one authority.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
)

func main() {
	dir := flag.String("dir", "", "directory for NAME-ca.pem, CLIENT.pem and CLIENT.key (required)")
	ca := flag.String("ca", "", "name of the authority: NAME-ca.pem is written (required)")
	clients := flag.String("client", "", "comma-separated client names: NAME.pem and NAME.key are written, with NAME as common name")
	days := flag.Int("days", 30, "validity in days")
	flag.Parse()
	if *dir == "" || *ca == "" || *days < 1 {
		fmt.Fprintln(os.Stderr, "usage: testclient -dir DIR -ca NAME [-client NAME,...] [-days N]")
		os.Exit(2)
	}
	if err := run(*dir, *ca, split(*clients), time.Duration(*days)*24*time.Hour); err != nil {
		fmt.Fprintln(os.Stderr, "testclient:", err)
		os.Exit(1)
	}
}

func run(dir, caName string, clients []string, validFor time.Duration) error {
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a certificate directory is read by containers
		return err
	}
	ca, err := testcert.NewCA(validFor)
	if err != nil {
		return err
	}
	caFile := filepath.Join(dir, caName+"-ca.pem")
	if err := write(caFile, ca.CertPEM(), 0o644); err != nil {
		return err
	}
	now := time.Now()
	for _, name := range clients {
		certPEM, keyPEM, err := ca.IssueClient(nil, nil,
			testcert.WithCommonName(name), testcert.WithValidity(now.Add(-time.Minute), now.Add(validFor)))
		if err != nil {
			return err
		}
		if err := write(filepath.Join(dir, name+".pem"), certPEM, 0o600); err != nil {
			return err
		}
		if err := write(filepath.Join(dir, name+".key"), keyPEM, 0o600); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stdout, "wrote %s and %d client certificate(s)\n", caFile, len(clients))
	return nil
}

func write(path string, data []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
