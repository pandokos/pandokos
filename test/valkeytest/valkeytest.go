package valkeytest

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/valkey"
)

// layout is the version of the key layout under the prefix (sprint 8.1, section 5.3: P is <prefix>:1).
const layout = "1"

// Server is the test Valkey seen by one test: a key prefix of its own, and clients that talk to the
// server as the product would (the user "pandokos"). Nothing here flushes the server or touches a
// key outside the prefix.
type Server struct {
	prefix string
	opts   valkey.Options
	admin  valkey.Options
	caFile string
	pwFile string
}

// New returns the test Valkey for tb with a fresh prefix, whose keys are deleted when tb ends. It fails
// the test when the server is not configured, and skips it when PANDOKOS_TEST_NO_VALKEY is set outside CI.
func New(tb testing.TB) *Server {
	tb.Helper()
	addr := os.Getenv(EnvAddr)
	switch act, msg := gate(addr, os.Getenv(EnvNoValkey), os.Getenv("CI")); act {
	case skip:
		tb.Skip(msg)
	case fail:
		tb.Fatal(msg)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		tb.Fatalf("%s is not host:port", EnvAddr)
	}
	caFile, user := os.Getenv(EnvCAFile), os.Getenv(EnvUser)
	if caFile == "" || user == "" || os.Getenv(EnvPasswordFile) == "" || os.Getenv(EnvAdminPasswordFile) == "" {
		tb.Fatalf("%s, %s, %s and %s must be set with %s: run make valkey-up", EnvCAFile, EnvUser, EnvPasswordFile, EnvAdminPasswordFile, EnvAddr)
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		tb.Fatalf("cannot read the CA file of the test Valkey: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		tb.Fatal("the CA file of the test Valkey holds no certificate")
	}
	conf := &tls.Config{RootCAs: pool, ServerName: host, MinVersion: tls.VersionTLS12}
	read := func(env string) secret.Secret {
		s, err := secret.ReadFile(os.Getenv(env))
		if err != nil {
			tb.Fatalf("%s: %v", env, err)
		}
		return s
	}
	quiet := slog.New(slog.DiscardHandler)
	s := &Server{
		prefix: "t" + randHex(tb, 6),
		caFile: caFile,
		pwFile: os.Getenv(EnvPasswordFile),
		opts: valkey.Options{Addresses: []string{addr}, Username: user, Password: read(EnvPasswordFile), TLS: conf,
			Timeout: 5 * time.Second, ConnectTimeout: 5 * time.Second, Logger: quiet},
		admin: valkey.Options{Addresses: []string{addr}, Username: "test-admin", Password: read(EnvAdminPasswordFile), TLS: conf,
			Timeout: 5 * time.Second, ConnectTimeout: 5 * time.Second, Logger: quiet},
	}
	tb.Cleanup(func() { s.wipe(tb) })
	return s
}

func randHex(tb testing.TB, n int) string {
	tb.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// Options returns what a client needs to reach the server as the product's user: address, TLS from the
// CA file, user and password. The caller may change the copy.
func (s *Server) Options() valkey.Options {
	o := s.opts
	o.Addresses = slices.Clone(o.Addresses)
	return o
}

// Client returns a client of the product's user, closed when tb ends.
func (s *Server) Client(tb testing.TB) *valkey.Client {
	tb.Helper()
	c, err := valkey.New(s.Options())
	if err != nil {
		tb.Fatalf("cannot make a client of the test Valkey: %v", err)
	}
	tb.Cleanup(c.Close)
	return c
}

// Env returns the configuration keys that make a process of the product use this server with this test's
// prefix and the address addr (the server's, or a proxy's), as environment variables: the product's user, its
// password file and the CA file, by path. Nothing in it is a secret.
func (s *Server) Env(addr string) []string {
	return []string{
		"PANDOKOS_LIMITS_STORE_KIND=valkey",
		"PANDOKOS_LIMITS_STORE_VALKEY_ADDRESSES=" + addr,
		"PANDOKOS_LIMITS_STORE_VALKEY_USERNAME=" + s.opts.Username,
		"PANDOKOS_LIMITS_STORE_VALKEY_PASSWORD_FILE=" + s.pwFile,
		"PANDOKOS_LIMITS_STORE_VALKEY_TLS_CA_FILE=" + s.caFile,
		"PANDOKOS_LIMITS_STORE_VALKEY_KEY_PREFIX=" + s.prefix,
	}
}

// Addr returns the address of the server.
func (s *Server) Addr() string { return s.opts.Addresses[0] }

// Prefix returns the key prefix of this test: "t" and twelve hexadecimal characters, which is a valid
// limits.store.valkey.key_prefix.
func (s *Server) Prefix() string { return s.prefix }

// adminClient returns a client of the administrator of the test server, used for what the product's
// user may not do: listing, dumping and deleting keys.
func (s *Server) adminClient(tb testing.TB) *valkey.Client {
	tb.Helper()
	c, err := valkey.New(s.admin)
	if err != nil {
		tb.Fatalf("cannot make an administrator client of the test Valkey: %v", err)
	}
	tb.Cleanup(c.Close)
	return c
}

func ctx10() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

// scan returns every key of the prefix.
func (s *Server) scan(ctx context.Context, c *valkey.Client) ([]string, error) {
	var keys []string
	cursor := "0"
	for {
		r, err := c.Do(ctx, "SCAN", cursor, "MATCH", s.prefix+":*", "COUNT", "500")
		if err != nil {
			return nil, err
		}
		if r.Kind != valkey.KindArray || len(r.Array) != 2 {
			return nil, fmt.Errorf("unexpected SCAN reply")
		}
		cursor = r.Array[0].Str
		for _, k := range r.Array[1].Array {
			keys = append(keys, k.Str)
		}
		if cursor == "0" {
			return keys, nil
		}
	}
}

func (s *Server) unlinkAll(ctx context.Context, c *valkey.Client) error {
	keys, err := s.scan(ctx, c)
	if err != nil {
		return err
	}
	for len(keys) > 0 {
		n := min(len(keys), 200)
		cmd := append([]string{"UNLINK"}, keys[:n]...)
		if _, err := c.Do(ctx, cmd...); err != nil {
			return err
		}
		keys = keys[n:]
	}
	return nil
}

// wipe deletes the keys of the prefix at cleanup; a failure is reported but does not fail the test.
func (s *Server) wipe(tb testing.TB) {
	c, err := valkey.New(s.admin)
	if err != nil {
		tb.Logf("cannot clean the keys of the prefix %s: %v", s.prefix, err)
		return
	}
	defer c.Close()
	ctx, cancel := ctx10()
	defer cancel()
	if err := s.unlinkAll(ctx, c); err != nil {
		tb.Logf("cannot clean the keys of the prefix %s: %v", s.prefix, err)
	}
}

// Wipe deletes every key of the prefix, the generation included: the store "restarted empty".
func (s *Server) Wipe(tb testing.TB) {
	tb.Helper()
	ctx, cancel := ctx10()
	defer cancel()
	if err := s.unlinkAll(ctx, s.adminClient(tb)); err != nil {
		tb.Fatalf("cannot wipe the prefix %s: %v", s.prefix, err)
	}
}

// DropGeneration deletes the generation key alone: the store "lost its generation".
func (s *Server) DropGeneration(tb testing.TB) {
	tb.Helper()
	ctx, cancel := ctx10()
	defer cancel()
	if _, err := s.adminClient(tb).Do(ctx, "UNLINK", s.prefix+":"+layout+":gen"); err != nil {
		tb.Fatalf("cannot drop the generation of %s: %v", s.prefix, err)
	}
}

// Keys returns every key of the prefix with a printable dump of its value: the type, then the content
// in a fixed order (hash fields and set members sorted, sorted sets by score). Lifetimes are not part of
// the dump, so that two calls give the same answer when nothing was written. For canaries and for
// "nothing changed".
func (s *Server) Keys(tb testing.TB) map[string]string {
	tb.Helper()
	ctx, cancel := ctx10()
	defer cancel()
	c := s.adminClient(tb)
	names, err := s.scan(ctx, c)
	if err != nil {
		tb.Fatalf("cannot list the keys of %s: %v", s.prefix, err)
	}
	out := make(map[string]string, len(names))
	for _, k := range names {
		t, err := c.Do(ctx, "TYPE", k)
		if err != nil {
			tb.Fatalf("cannot read the type of a key: %v", err)
		}
		var v valkey.Reply
		switch t.Str {
		case "string":
			v, err = c.Do(ctx, "GET", k)
		case "hash":
			v, err = c.Do(ctx, "HGETALL", k)
		case "zset":
			v, err = c.Do(ctx, "ZRANGE", k, "0", "-1", "WITHSCORES")
		case "set":
			v, err = c.Do(ctx, "SMEMBERS", k)
		case "list":
			v, err = c.Do(ctx, "LRANGE", k, "0", "-1") // the load queue of sprint 8.2
		case "none":
			continue // expired between the scan and the read
		default:
			tb.Fatalf("a key of the type %q", t.Str)
		}
		if err != nil {
			tb.Fatalf("cannot read a key: %v", err)
		}
		out[k] = t.Str + " " + dump(t.Str, v)
	}
	return out
}

// dump prints a reply: the elements of a hash as sorted field=value pairs, of a set sorted, of a sorted
// set in the order the server gave them.
func dump(typ string, r valkey.Reply) string {
	flat := func(x valkey.Reply) string {
		if x.Kind == valkey.KindInt {
			return strconv.FormatInt(x.Int, 10)
		}
		return x.Str
	}
	switch typ {
	case "hash":
		pairs := make([]string, 0, len(r.Array)/2)
		for i := 0; i+1 < len(r.Array); i += 2 {
			pairs = append(pairs, flat(r.Array[i])+"="+flat(r.Array[i+1]))
		}
		slices.Sort(pairs)
		return strings.Join(pairs, " ")
	case "set":
		m := make([]string, 0, len(r.Array))
		for _, x := range r.Array {
			m = append(m, flat(x))
		}
		slices.Sort(m)
		return strings.Join(m, " ")
	case "list":
		m := make([]string, 0, len(r.Array))
		for _, x := range r.Array {
			m = append(m, flat(x))
		}
		return strings.Join(m, " ") // in queue order
	case "zset":
		if len(r.Array) > 0 && r.Array[0].Kind == valkey.KindArray {
			// RESP3 answers WITHSCORES with [member, score] pairs.
			pairs := make([]string, 0, len(r.Array))
			for _, e := range r.Array {
				if len(e.Array) == 2 {
					pairs = append(pairs, flat(e.Array[0])+"@"+flat(e.Array[1]))
				}
			}
			return strings.Join(pairs, " ")
		}
		pairs := make([]string, 0, len(r.Array)/2)
		for i := 0; i+1 < len(r.Array); i += 2 {
			pairs = append(pairs, flat(r.Array[i])+"@"+flat(r.Array[i+1]))
		}
		return strings.Join(pairs, " ")
	default:
		return flat(r)
	}
}

// ScopedClient returns a client of a user made for this test with the commands of the product's user and
// only the keys of this test's prefix: the ACL of the guide (sprint 8.1, section 5.2). A command outside
// the list, or a key outside the prefix, is denied. The user is deleted when tb ends.
func (s *Server) ScopedClient(tb testing.TB) *valkey.Client {
	tb.Helper()
	ctx, cancel := ctx10()
	defer cancel()
	admin := s.adminClient(tb)
	list, err := admin.Do(ctx, "ACL", "LIST")
	if err != nil {
		tb.Fatalf("cannot read the ACL of the test Valkey: %v", err)
	}
	var cmds []string
	for _, line := range list.Array {
		f := strings.Fields(line.Str)
		if len(f) > 2 && f[0] == "user" && f[1] == s.opts.Username {
			for _, tok := range f[2:] {
				if strings.HasPrefix(tok, "+") || strings.HasPrefix(tok, "-") {
					cmds = append(cmds, tok)
				}
			}
		}
	}
	if len(cmds) == 0 {
		tb.Fatalf("the ACL of the user %q has no command rules", s.opts.Username)
	}
	name, pw := "scoped-"+randHex(tb, 6), randHex(tb, 16)
	setuser := append([]string{"ACL", "SETUSER", name, "on", ">" + pw, "~" + s.prefix + ":*", "resetchannels"}, cmds...)
	if _, err := admin.Do(ctx, setuser...); err != nil {
		tb.Fatalf("cannot make the scoped user: %v", err)
	}
	tb.Cleanup(func() {
		c, cancel := ctx10()
		defer cancel()
		_, _ = s.adminClient(tb).Do(c, "ACL", "DELUSER", name)
	})
	o := s.Options()
	o.Username, o.Password = name, secret.New(pw)
	c, err := valkey.New(o)
	if err != nil {
		tb.Fatalf("cannot make a client of the scoped user: %v", err)
	}
	tb.Cleanup(c.Close)
	return c
}

// Admin returns a client of the administrator of the test server, for what a test does "by hand" to the keys
// of its own prefix (a wrong base, a stale counter). It must not touch a key outside the prefix.
func (s *Server) Admin(tb testing.TB) *valkey.Client {
	tb.Helper()
	return s.adminClient(tb)
}
