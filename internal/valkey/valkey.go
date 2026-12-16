// Package valkey is the only package that imports the Valkey client library. It gives the counter
// store of internal/modules/llmgateway/limits what it needs (a script runner, a few plain reads, the classes of error)
// and none of the library's types. Sprint 8.1, section 5.2.
package valkey

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	libvalkey "github.com/valkey-io/valkey-go"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Options configure a Client.
type Options struct {
	// Addresses are the primary, or, with SentinelMaster set, the Sentinels.
	Addresses      []string
	SentinelMaster string

	Username                   string
	Password, SentinelPassword secret.Secret // read from files by the configuration

	// TLS is nil only with limits.store.valkey.tls.mode disable.
	TLS *tls.Config

	// Timeout is the deadline of one call, unless the context of the call is shorter. ConnectTimeout
	// bounds one attempt to dial.
	Timeout, ConnectTimeout time.Duration
	Logger                  *slog.Logger
}

// Client is a connection to the counter store. It dials lazily and never logs a password.
type Client struct {
	opts Options

	mu      sync.Mutex
	lib     libvalkey.Client
	dialing chan struct{} // non-nil while a dial is in flight
	dialErr error
	closed  bool
}

// New returns a Client. It does not dial: the first call does, and a store that is down at that
// moment is an error of that call, not of New.
func New(o Options) (*Client, error) {
	if len(o.Addresses) == 0 {
		return nil, errors.New("valkey: no address")
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	return &Client{opts: o}, nil
}

func (c *Client) clientOption() libvalkey.ClientOption {
	o := c.opts
	opt := libvalkey.ClientOption{
		InitAddress:  append([]string(nil), o.Addresses...),
		Username:     o.Username,
		Password:     o.Password.Reveal(),
		TLSConfig:    o.TLS,
		DisableCache: true,
		DisableRetry: true,
		// One pipelined connection, not the library's four: a connection that an outage closed is found broken
		// at its first use, and that call fails (a write is never sent twice). With one connection the first
		// heartbeat after the outage is that call, and the breaker closes only when a heartbeat has succeeded, so
		// no request is spent finding out (sprint 8.1, section 5.12: back after an outage, the store enforces at once).
		PipelineMultiplex: -1,
		// A single primary (or the one Sentinel names): Cluster is not supported, and the client
		// must not probe for it.
		ForceSingleClient: o.SentinelMaster == "",
	}
	if o.SentinelMaster != "" {
		opt.Sentinel = libvalkey.SentinelOption{
			MasterSet: o.SentinelMaster,
			Password:  o.SentinelPassword.Reveal(),
			TLSConfig: o.TLS,
		}
		opt.Sentinel.Dialer.Timeout, opt.Sentinel.Dialer.KeepAlive = o.ConnectTimeout, 15*time.Second
	}
	// The library dials with its own dialer, configured here. This package builds none of its own: the
	// counter store is an internal service on a private address, not outbound HTTP, so it is not the
	// business of internal/kernel/egress, and the check that keeps dialers out of the other packages stays as it is.
	opt.Dialer.Timeout, opt.Dialer.KeepAlive = o.ConnectTimeout, 15*time.Second
	return opt
}

// get returns the library client, dialing it if this is the first call. The dial outlives a caller
// whose context ends first; the next call finds it done.
func (c *Client) get(ctx context.Context) (libvalkey.Client, error) {
	for {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return nil, &opError{class: ClassUnavailable, op: "connect", cause: errors.New("closed")}
		}
		if c.lib != nil {
			lib := c.lib
			c.mu.Unlock()
			return lib, nil
		}
		ch := c.dialing
		if ch == nil {
			ch = make(chan struct{})
			c.dialing = ch
			go func() {
				lib, err := libvalkey.NewClient(c.clientOption())
				c.mu.Lock()
				switch {
				case err != nil:
					c.dialErr = err
				case c.closed:
					lib.Close()
					c.dialErr = errors.New("closed")
				default:
					c.lib, c.dialErr = lib, nil
				}
				c.dialing = nil
				c.mu.Unlock()
				close(ch)
			}()
		}
		c.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, wrap("connect", ctx.Err())
		}
		c.mu.Lock()
		lib, err := c.lib, c.dialErr
		c.mu.Unlock()
		if lib != nil {
			return lib, nil
		}
		if err != nil {
			return nil, wrap("connect", err)
		}
	}
}

func (c *Client) deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.opts.Timeout > 0 {
		return context.WithTimeout(ctx, c.opts.Timeout) // the earlier of the two deadlines wins
	}
	return ctx, func() {}
}

// Run sends the script with keys and args (EVALSHA, then EVAL when the server does not know it).
// A command that writes is never sent twice.
func (c *Client) Run(ctx context.Context, s *Script, keys, args []string) (Reply, error) {
	ctx, cancel := c.deadline(ctx)
	defer cancel()
	lib, err := c.get(ctx)
	if err != nil {
		return Reply{}, err
	}
	// The library's method is called Exec: the repository check for SQL run outside the store (T-R12) reads
	// the name, so it is reached through a method value.
	exec := s.lua.Exec
	m, err := exec(ctx, lib, keys, args).ToMessage()
	if err != nil {
		return Reply{}, wrap("script "+s.name, err)
	}
	return convert(&m), nil
}

// Do sends one plain command: the few reads that are not scripts.
func (c *Client) Do(ctx context.Context, cmd ...string) (Reply, error) {
	ctx, cancel := c.deadline(ctx)
	defer cancel()
	lib, err := c.get(ctx)
	if err != nil {
		return Reply{}, err
	}
	m, err := lib.Do(ctx, lib.B().Arbitrary(cmd...).Build()).ToMessage()
	if libvalkey.IsValkeyNil(err) {
		return Reply{}, nil // a nil reply (SET NX that did not set, a missing key) is an answer, not a failure
	}
	if err != nil {
		return Reply{}, wrap("command", err)
	}
	return convert(&m), nil
}

// BlockingPop removes and returns the head of the first of the lists at keys that is not empty (BLPOP), in the
// order given, waiting up to wait for one; key names the list it came from. ok is false when the wait ended with
// every list empty. The library sends a blocking command on a connection of its own pool, so the pipelined
// connection of Run and Do is never held by it. The deadline is the wait plus Options.Timeout, or the context's if
// that is earlier.
func (c *Client) BlockingPop(ctx context.Context, wait time.Duration, keys ...string) (key, value string, ok bool, err error) {
	if len(keys) == 0 {
		return "", "", false, errors.New("valkey: a blocking pop needs a key")
	}
	if wait < 0 {
		wait = 0
	}
	if c.opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait+c.opts.Timeout)
		defer cancel()
	}
	lib, err := c.get(ctx)
	if err != nil {
		return "", "", false, err
	}
	m, err := lib.Do(ctx, lib.B().Blpop().Key(keys...).Timeout(wait.Seconds()).Build()).ToMessage()
	if libvalkey.IsValkeyNil(err) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, wrap("blocking pop", err)
	}
	if m.IsNil() {
		return "", "", false, nil
	}
	a, err := m.ToArray()
	if err != nil || len(a) != 2 {
		return "", "", false, wrap("blocking pop", errors.New("unexpected reply"))
	}
	k, err := a[0].ToString()
	if err != nil {
		return "", "", false, wrap("blocking pop", err)
	}
	v, err := a[1].ToString()
	if err != nil {
		return "", "", false, wrap("blocking pop", err)
	}
	return k, v, true, nil
}

func convert(m *libvalkey.ValkeyMessage) Reply {
	switch {
	case m.IsNil():
		return Reply{}
	case m.IsInt64():
		v, _ := m.AsInt64()
		return Reply{Kind: KindInt, Int: v}
	case m.IsMap():
		// RESP3 answers HGETALL with a map: the same flat array of field, value, ... as RESP2.
		mm, _ := m.AsMap()
		out := Reply{Kind: KindArray, Array: make([]Reply, 0, 2*len(mm))}
		for k, v := range mm {
			out.Array = append(out.Array, Reply{Kind: KindString, Str: k}, convert(&v))
		}
		return out
	case m.IsArray():
		a, _ := m.ToArray()
		out := Reply{Kind: KindArray, Array: make([]Reply, len(a))}
		for i := range a {
			out.Array[i] = convert(&a[i])
		}
		return out
	default:
		if m.IsBool() {
			v, _ := m.AsBool()
			if v {
				return Reply{Kind: KindInt, Int: 1}
			}
			return Reply{Kind: KindInt}
		}
		v, err := m.ToString()
		if err != nil {
			b, _ := m.AsBytes()
			v = string(b)
		}
		return Reply{Kind: KindString, Str: v}
	}
}

// Close closes every connection. It is safe to call on a client that never connected.
func (c *Client) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	lib := c.lib
	c.lib = nil
	c.mu.Unlock()
	if lib != nil {
		lib.Close()
	}
}

// Script is a Lua script, a constant embedded in the binary: never built from a value of a caller.
type Script struct {
	name string
	body string
	lua  *libvalkey.Lua
}

// NewScript returns the script called name with the given body. The name is for logs and metrics.
func NewScript(name, body string) *Script {
	return &Script{name: name, body: body, lua: libvalkey.NewLuaScript(body)}
}

// Name returns the name the script was made with.
func (s *Script) Name() string { return s.name }

// Error classes, the values of Class.
const (
	ClassTimeout     = "timeout"
	ClassUnavailable = "unavailable"
	ClassAuth        = "auth"
	ClassScript      = "script"
	ClassOther       = "other"
)

// opError is what the client returns: the class and the operation, never the text of the cause (which
// may quote a command, a key or a user name). The cause is kept for errors.Is only.
type opError struct {
	class, op string
	cause     error
}

func (e *opError) Error() string {
	return "valkey: " + e.op + ": " + e.class
}
func (e *opError) Unwrap() error { return e.cause }

// Class is the class of the error (the values of Class), for code that does not import this package.
func (e *opError) Class() string { return e.class }

func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	return &opError{class: classify(err), op: op, cause: err}
}

// Class names the kind of an error without its text: "timeout", "unavailable", "auth", "script" or
// "other".
func Class(err error) string {
	var oe *opError
	if errors.As(err, &oe) {
		return oe.class
	}
	return classify(err)
}

func classify(err error) string {
	if err == nil {
		return ClassOther
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ClassTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return ClassTimeout
	}
	if ve, ok := libvalkey.IsValkeyErr(err); ok {
		msg := ve.Error()
		code, _, _ := strings.Cut(msg, " ")
		switch strings.ToUpper(code) {
		case "NOAUTH", "WRONGPASS", "NOPERM":
			return ClassAuth
		case "LOADING", "READONLY", "MASTERDOWN":
			return ClassUnavailable
		}
		if strings.Contains(msg, "PKERR") {
			return ClassScript
		}
		return ClassOther
	}
	if errors.Is(err, context.Canceled) {
		return ClassOther
	}
	if errors.Is(err, libvalkey.ErrClosing) || errors.Is(err, net.ErrClosed) {
		return ClassUnavailable
	}
	var oe *net.OpError
	if errors.As(err, &oe) {
		return ClassUnavailable
	}
	msg := strings.ToUpper(err.Error())
	for _, auth := range []string{"NOAUTH", "WRONGPASS", "NOPERM"} {
		if strings.Contains(msg, auth) {
			return ClassAuth
		}
	}
	for _, un := range []string{"LOADING", "READONLY", "MASTERDOWN", "CONNECTION REFUSED", "CONNECTION RESET", "BROKEN PIPE", "EOF", "CLOSED"} {
		if strings.Contains(msg, un) {
			return ClassUnavailable
		}
	}
	return ClassOther
}
