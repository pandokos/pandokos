// Package valkey is the only package that imports the Valkey client library. It gives the counter
// store of internal/limits what it needs (a script runner, a few plain reads, the classes of error)
// and none of the library's types. Sprint 8.1, section 5.2.
//
// The package is scaffolding in this commit: the functions that talk to the server return
// ErrNotImplemented until the client is written.
package valkey

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"time"

	libvalkey "github.com/valkey-io/valkey-go"

	"github.com/pandokos/pandokos/internal/secret"
)

// ErrNotImplemented is what the functions of the scaffolding return.
var ErrNotImplemented = errors.New("valkey: not implemented")

// Options configure a Client.
type Options struct {
	// Addresses are the primary, or, with SentinelMaster set, the Sentinels.
	Addresses      []string
	SentinelMaster string

	Username                   string
	Password, SentinelPassword secret.Secret // read from files by the configuration

	// TLS is nil only with limits.store.valkey.tls.mode disable.
	TLS *tls.Config

	Timeout, ConnectTimeout time.Duration
	Logger                  *slog.Logger
}

// Client is a connection to the counter store. It dials lazily and never logs a password.
type Client struct {
	lib libvalkey.Client
}

// New returns a Client.
func New(o Options) (*Client, error) {
	_ = o
	return nil, ErrNotImplemented
}

// Run sends the script with keys and args (EVALSHA, then EVAL when the server does not know it).
func (c *Client) Run(ctx context.Context, s *Script, keys, args []string) (Reply, error) {
	_, _, _, _, _ = c, ctx, s, keys, args
	return Reply{}, ErrNotImplemented
}

// Do sends one plain command: the few reads that are not scripts.
func (c *Client) Do(ctx context.Context, cmd ...string) (Reply, error) {
	_, _, _ = c, ctx, cmd
	return Reply{}, ErrNotImplemented
}

// Close closes every connection. It is safe to call on a client that never connected.
func (c *Client) Close() {
	if c != nil && c.lib != nil {
		c.lib.Close()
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

// Class names the kind of an error without its text: "timeout", "unavailable", "auth", "script" or
// "other".
func Class(err error) string {
	_ = err
	return ClassOther
}
