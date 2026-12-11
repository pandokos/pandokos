package valkey

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/testcert"
)

// fakeServer speaks enough RESP for the client to connect and for a test to see what it sends and to answer
// as it likes: it is the counter store of a test that needs no Valkey.
type fakeServer struct {
	ln     net.Listener
	mu     sync.Mutex
	seen   [][]string
	handle func(cmd []string) string // the raw RESP reply; "" is no reply at all
}

func (f *fakeServer) commands() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.seen...)
}

func (f *fakeServer) saw(first string) [][]string {
	var out [][]string
	for _, c := range f.commands() {
		if len(c) > 0 && strings.EqualFold(c[0], first) {
			out = append(out, c)
		}
	}
	return out
}

const helloReply = "%7\r\n+server\r\n+valkey\r\n+version\r\n+8.0.0\r\n+proto\r\n:3\r\n+id\r\n:1\r\n+mode\r\n+standalone\r\n+role\r\n+master\r\n+modules\r\n*0\r\n"

func newFake(t *testing.T, conf *tls.Config, handle func(cmd []string) string) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if conf != nil {
		ln = tls.NewListener(ln, conf)
	}
	f := &fakeServer{ln: ln, handle: handle}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeServer) addr() string { return f.ln.Addr().String() }

func (f *fakeServer) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	for {
		cmd, err := readCommand(r)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.seen = append(f.seen, cmd)
		h := f.handle
		f.mu.Unlock()
		reply := ""
		switch strings.ToUpper(cmd[0]) {
		case "HELLO":
			reply = helloReply
			if h != nil {
				// A handler overrides the greeting only to refuse it (-WRONGPASS ...): a handler that
				// answers +OK to everything still leaves the client a greeting it can parse.
				if v := h(cmd); strings.HasPrefix(v, "-") {
					reply = v
				}
			}
		case "CLIENT", "SELECT":
			reply = "+OK\r\n"
		default:
			if h != nil {
				reply = h(cmd)
			} else {
				reply = "+OK\r\n"
			}
		}
		if reply == "" {
			continue
		}
		if _, err := io.WriteString(c, reply); err != nil {
			return
		}
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("not an array: %q", line)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
	out := make([]string, 0, n)
	for range n {
		l, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, _ := strconv.Atoi(strings.TrimSpace(l[1:]))
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:size]))
	}
	return out, nil
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func tlsPair(t *testing.T) (server *tls.Config, client *tls.Config, caFile string) {
	t.Helper()
	ca, cert, key := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12}, ca
}

func ping(t *testing.T, o Options) (Reply, error) {
	t.Helper()
	c, err := New(o)
	if err != nil {
		return Reply{}, err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Do(ctx, "PING")
}

func pong(cmd []string) string {
	if strings.EqualFold(cmd[0], "PING") {
		return "+PONG\r\n"
	}
	if strings.EqualFold(cmd[0], "ROLE") { // what a client that found its primary through a Sentinel asks
		return "*3\r\n$6\r\nmaster\r\n:0\r\n*0\r\n"
	}
	return "+OK\r\n"
}

// TestClientOptions is T-1158: the TLS configuration by mode, the password read from the file and in no
// error or log (a canary), Sentinel selected by the master name, and the classes of error.
func TestClientOptions(t *testing.T) {
	t.Parallel()
	const canary = "valkey-password-canary-4b7e91"
	quiet := slog.New(slog.DiscardHandler)
	base := func(addr string) Options {
		return Options{Addresses: []string{addr}, Username: "pandokos", Password: secret.New(canary), Timeout: time.Second, ConnectTimeout: time.Second, Logger: quiet}
	}

	t.Run("TLS by mode", func(t *testing.T) {
		srvConf, cliConf, _ := tlsPair(t)
		secure := newFake(t, srvConf, pong)
		o := base(secure.addr())
		o.TLS = cliConf
		if r, err := ping(t, o); err != nil || r.Str != "PONG" {
			t.Fatalf("verify-full against a server with the right certificate: %v %v", r, err)
		}
		// The wrong authority: the connection is refused and nothing is sent to the server.
		wrong := cliConf.Clone()
		ca2, err := testcert.NewCA(time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		wrong.RootCAs = x509.NewCertPool()
		wrong.RootCAs.AppendCertsFromPEM(ca2.CertPEM())
		o.TLS = wrong
		before := len(secure.commands())
		if _, err := ping(t, o); err == nil {
			t.Error("a certificate from another authority was accepted")
		}
		if len(secure.commands()) != before {
			t.Error("a command (the password) was sent over a connection that failed verification")
		}
		// The wrong name.
		name := cliConf.Clone()
		name.ServerName = "valkey.example.net"
		o.TLS = name
		if _, err := ping(t, o); err == nil {
			t.Error("a certificate for another name was accepted")
		}
		// Plain text server and no TLS: mode disable.
		plain := newFake(t, nil, pong)
		o = base(plain.addr())
		o.TLS = nil
		if r, err := ping(t, o); err != nil || r.Str != "PONG" {
			t.Fatalf("mode disable against a plain server: %v %v", r, err)
		}
		// TLS expected, server in clear text.
		o.TLS = cliConf
		if _, err := ping(t, o); err == nil {
			t.Error("a TLS client talked to a plain server")
		}
	})

	t.Run("the password is sent, and found nowhere else", func(t *testing.T) {
		logs := &syncBuf{}
		logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		good := newFake(t, nil, func(cmd []string) string {
			if strings.EqualFold(cmd[0], "HELLO") && !strings.Contains(strings.Join(cmd, " "), canary) {
				return "-WRONGPASS invalid username-password pair or user is disabled.\r\n"
			}
			return pong(cmd)
		})
		o := base(good.addr())
		o.Logger = logger
		if r, err := ping(t, o); err != nil || r.Str != "PONG" {
			t.Fatalf("with the right password: %v %v", r, err)
		}
		if h := good.saw("HELLO"); len(h) == 0 || !strings.Contains(strings.Join(h[0], " "), "pandokos") {
			t.Errorf("the user name was not sent: %v", h)
		}
		bad := newFake(t, nil, func(cmd []string) string {
			if strings.EqualFold(cmd[0], "HELLO") {
				return "-WRONGPASS invalid username-password pair or user is disabled.\r\n"
			}
			return pong(cmd)
		})
		o = base(bad.addr())
		o.Logger = logger
		_, err := ping(t, o)
		if err == nil {
			t.Fatal("a refused password was accepted")
		}
		if Class(err) != ClassAuth {
			t.Errorf("class of a refused password: %q, want %q", Class(err), ClassAuth)
		}
		for what, text := range map[string]string{"the error": err.Error(), "the log": logs.String(), "the options": fmt.Sprintf("%+v %v", o, o)} {
			if strings.Contains(text, canary) {
				t.Errorf("the password is in %s", what)
			}
		}
	})

	t.Run("Sentinel is selected by the master name", func(t *testing.T) {
		primary := newFake(t, nil, pong)
		host, port, _ := net.SplitHostPort(primary.addr())
		sentinel := newFake(t, nil, func(cmd []string) string {
			if strings.EqualFold(cmd[0], "SENTINEL") && len(cmd) > 1 {
				switch strings.ToUpper(cmd[1]) {
				case "GET-MASTER-ADDR-BY-NAME":
					return fmt.Sprintf("*2\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(host), host, len(port), port)
				case "SENTINELS":
					return "*0\r\n"
				}
			}
			return pong(cmd)
		})
		o := base(sentinel.addr())
		o.SentinelMaster = "pandokos-primary"
		o.SentinelPassword = secret.New("sentinel-password-canary")
		c, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// A command of ours that the library never sends by itself: it must reach the primary the Sentinel
		// named and never the Sentinel. (PING cannot tell them apart: the library writes PINGs to a Sentinel
		// on its own, after each subscription change and to keep the connection alive.)
		const probe = "sentinel-probe-5c1e"
		if _, err := c.Do(ctx, "ECHO", probe); err != nil {
			t.Fatalf("through a Sentinel: %v", err)
		}
		found := false
		for _, cmd := range sentinel.saw("SENTINEL") {
			if len(cmd) > 2 && strings.EqualFold(cmd[1], "GET-MASTER-ADDR-BY-NAME") && cmd[2] == "pandokos-primary" {
				found = true
			}
		}
		if !found {
			t.Errorf("the Sentinel was never asked for the master %q: %v", "pandokos-primary", sentinel.commands())
		}
		if len(primary.saw("ECHO")) == 0 {
			t.Error("the command did not reach the primary the Sentinel named")
		}
		if len(sentinel.saw("ECHO")) != 0 {
			t.Errorf("a command was sent to the Sentinel itself: %v", sentinel.commands())
		}
	})

	t.Run("classes of error", func(t *testing.T) {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		dead := ln.Addr().String()
		_ = ln.Close() // nothing listens here any more
		_, err := ping(t, base(dead))
		if err == nil || Class(err) != ClassUnavailable {
			t.Errorf("a refused connection: %v, class %q, want %q", err, Class(err), ClassUnavailable)
		}

		silent := newFake(t, nil, func(cmd []string) string {
			if strings.EqualFold(cmd[0], "PING") {
				return "" // accepts and never answers
			}
			return "+OK\r\n"
		})
		o := base(silent.addr())
		o.Timeout = 200 * time.Millisecond
		start := time.Now()
		_, err = ping(t, o)
		if err == nil || Class(err) != ClassTimeout {
			t.Errorf("a server that does not answer: %v, class %q, want %q", err, Class(err), ClassTimeout)
		}
		if time.Since(start) > 3*time.Second {
			t.Errorf("the call took %v with a timeout of 200 ms", time.Since(start))
		}

		failing := func(reply string) Options {
			f := newFake(t, nil, func(cmd []string) string {
				if strings.EqualFold(cmd[0], "EVALSHA") || strings.EqualFold(cmd[0], "EVAL") || strings.EqualFold(cmd[0], "PING") {
					return reply
				}
				return "+OK\r\n"
			})
			return base(f.addr())
		}
		c, err := New(failing("-ERR user_script:1: PKERR range script: Error running\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, err = c.Run(context.Background(), NewScript("t", "return 1"), []string{"k"}, nil)
		if err == nil || Class(err) != ClassScript {
			t.Errorf("an error reply of a script: %v, class %q, want %q", err, Class(err), ClassScript)
		}
		_, err = ping(t, failing("-ERR something else\r\n"))
		if err == nil || Class(err) != ClassOther {
			t.Errorf("another error reply: %v, class %q, want %q", err, Class(err), ClassOther)
		}
		// A full store under noeviction answers a write with OOM: the store answered, so it is not unavailable
		// (TM-64; limits.TestFallbackStoreFull is what the counters do with it).
		_, err = ping(t, failing("-OOM command not allowed when used memory > 'maxmemory'.\r\n"))
		if err == nil || Class(err) != ClassOther {
			t.Errorf("the error reply of a full store: %v, class %q, want %q", err, Class(err), ClassOther)
		}
		if Class(context.DeadlineExceeded) != ClassTimeout {
			t.Errorf("class of a deadline: %q", Class(context.DeadlineExceeded))
		}
		if Class(errors.New("x")) != ClassOther {
			t.Errorf("class of an unknown error: %q", Class(errors.New("x")))
		}
	})
}
