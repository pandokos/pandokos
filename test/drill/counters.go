//go:build drill

package drill

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limitsadapter"
	"github.com/pandokos/pandokos/internal/valkey"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// The counter store of the drill (sprint 8.1, section 5.21, case R1). With Options.Counters the world starts a
// Valkey of its own in the case's Compose project (service valkey, profile counters, TLS, the product's user)
// and every instance of the world keeps its counters there, under the default prefix. The disaster of the case
// removes the PostgreSQL server and not the counter store: it keeps its data, which is the case.

const (
	// Valkey is the Compose service of the counter store.
	Valkey = "valkey"
	// counterPrefix is the key prefix of the instances: limits.store.valkey.key_prefix, which the product's own
	// default is; the keys of the store carry the layout version after it.
	counterPrefix = "pandokos"
	counterUser   = "pandokos"
)

// writeValkeyFiles makes what the counter store of a case needs in the secrets directory: the password of the
// product's user, and a certificate authority with a server certificate for the loopback address. They are
// generated here, belong to the case and are read by the server's user in its container.
func (p *Project) writeValkeyFiles(tb testing.TB) {
	tb.Helper()
	dir := filepath.Join(p.Secrets, "valkey")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // read by the server's user in its container
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Secrets, "valkey_password"), []byte(randomHex(tb, 16)), 0o644); err != nil { //nolint:gosec // as postgres_password: a generated, case-local value
		tb.Fatal(err)
	}
	ca, err := testcert.NewCA(2 * time.Hour)
	if err != nil {
		tb.Fatal(err)
	}
	now := time.Now()
	certPEM, keyPEM, err := ca.Issue([]string{"localhost", Valkey}, []net.IP{net.ParseIP("127.0.0.1")}, now.Add(-time.Minute), now.Add(2*time.Hour))
	if err != nil {
		tb.Fatal(err)
	}
	if _, _, _, err := testcert.WriteFiles(dir, ca, certPEM, keyPEM); err != nil {
		tb.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "server.key"), 0o644); err != nil { //nolint:gosec // the server runs as another user than the test; the key is generated for the case
		tb.Fatal(err)
	}
}

// startCounters starts the counter store of the case and remembers where it is.
func (w *World) startCounters() {
	w.T.Helper()
	w.P.Up(w.T, nil, Valkey)
	w.valkeyAddr = w.P.Port(w.T, Valkey, "6379")
	w.reg(w.valkeyPassword())
}

func (w *World) valkeyPassword() string {
	w.T.Helper()
	b, err := os.ReadFile(filepath.Join(w.P.Secrets, "valkey_password"))
	if err != nil {
		w.T.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// counterEnv is the configuration of the counter store of every instance of the case.
func (w *World) counterEnv() []string {
	return []string{
		"PANDOKOS_LIMITS_STORE_KIND=valkey",
		"PANDOKOS_LIMITS_STORE_VALKEY_ADDRESSES=" + w.valkeyAddr,
		"PANDOKOS_LIMITS_STORE_VALKEY_USERNAME=" + counterUser,
		"PANDOKOS_LIMITS_STORE_VALKEY_PASSWORD_FILE=" + filepath.Join(w.P.Secrets, "valkey_password"),
		"PANDOKOS_LIMITS_STORE_VALKEY_TLS_CA_FILE=" + filepath.Join(w.P.Secrets, "valkey", "ca.pem"),
		"PANDOKOS_LIMITS_STORE_VALKEY_KEY_PREFIX=" + counterPrefix,
	}
}

// counterClient is a client of the counter store as the product's user.
func (w *World) counterClient() *valkey.Client {
	w.T.Helper()
	pem, err := os.ReadFile(filepath.Join(w.P.Secrets, "valkey", "ca.pem"))
	if err != nil {
		w.T.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	host, _, err := net.SplitHostPort(w.valkeyAddr)
	if err != nil {
		w.T.Fatal(err)
	}
	c, err := valkey.New(valkey.Options{Addresses: []string{w.valkeyAddr}, Username: counterUser, Password: secret.New(w.valkeyPassword()),
		TLS:     &tls.Config{RootCAs: pool, ServerName: host, MinVersion: tls.VersionTLS12},
		Timeout: 5 * time.Second, ConnectTimeout: 5 * time.Second, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		w.T.Fatal(err)
	}
	w.T.Cleanup(c.Close)
	return c
}

// CounterCount returns what the counter store counts for the requests-per-day quota of the tenant, read from
// the store directly, as the tenant's day is now.
func (w *World) CounterCount(name string) int64 {
	w.T.Helper()
	tn := w.Tenants[name]
	id, err := tenant.ParseID(tn.ID)
	if err != nil {
		w.T.Fatal(err)
	}
	loc, err := time.LoadLocation(w.zone)
	if err != nil {
		w.T.Fatal(err)
	}
	now := time.Now().In(loc)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	l := limits.Limit{Tenant: id, Subject: limits.SubjectTenant, Metric: limits.RequestsPerDay, Max: int64(tn.Quota), Level: limits.LevelTenant,
		Period: limits.Period{Start: day, End: day.AddDate(0, 0, 1)}}
	sh, err := limits.NewShared(limits.SharedOptions{Conn: limitsadapter.Scripter(w.counterClient()), Prefix: counterPrefix + ":1", Instance: "drill-reader",
		Logger: slog.New(slog.DiscardHandler), Horizon: time.Minute, Timeout: 5 * time.Second, Info: "1 drill"})
	if err != nil {
		w.T.Fatal(err)
	}
	var n int64
	testutil.Eventually(w.T, 30*time.Second, "the counter store to hold the counter of the tenant", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		a, ok, err := sh.Counted(ctx, l)
		n = a.N
		return err == nil && ok
	})
	return n
}

// KeepCounterGeneration gives the generation of the counter store ten minutes to live; call it with no instance
// running. The instances renew the generation for 15 s (beat.lua), so once none runs it expires 15 s later, and a
// store without it is as good as empty: the counters are loaded again from the ledger. The case under test is a
// store that kept its data, and a restore on a loaded machine takes longer than that.
func (w *World) KeepCounterGeneration() {
	w.T.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := w.counterClient().Do(ctx, "PEXPIRE", counterPrefix+":1:gen", "600000")
	if err != nil || r.Int != 1 {
		w.T.Fatalf("the generation of the counter store is not there to keep: %v", err)
	}
}

// DropCounterGeneration is step 4.4a of the backup guide (sprint 8.1, section 5.21): the generation key of the
// counter store is deleted, which makes every instance reload its counters from the ledger at its first
// request. It runs the command of the guide in the container of the store.
func (w *World) DropCounterGeneration() {
	w.T.Helper()
	w.dropCounterGeneration("1")
}

// dropCounterGenerationIfAny is the same step for a restore that follows another: the guide says that an answer of 0
// means that there is nothing to do, the instances of the restore before having stopped long enough ago.
func (w *World) dropCounterGenerationIfAny() {
	w.T.Helper()
	w.dropCounterGeneration("0", "1")
}

func (w *World) dropCounterGeneration(answers ...string) {
	w.T.Helper()
	w.Step(Step44a, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := strings.NewReplacer("<CA file>", "/tls/ca.pem", "<host>", "127.0.0.1", "<port>", "6379", "<user>", counterUser, "<prefix>", counterPrefix).Replace(Cmd44a)
		out, err := w.P.Exec(ctx, Valkey, "", "", "sh", "-c", `VALKEYCLI_AUTH="$(cat /run/secrets/valkey_password)" `+cmd)
		if err != nil {
			w.T.Fatalf("step %s: %v\n%s", Step44a, err, w.redact(out))
		}
		if got := strings.TrimSpace(out); !slices.Contains(answers, got) {
			w.T.Fatalf("step %s deleted %q keys, want %s: the store holds no generation", Step44a, got, strings.Join(answers, " or "))
		}
	})
}
