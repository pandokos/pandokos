package call

import (
	"errors"
	"net/url"
)

// Prefix is the raw prefix of a brokered call on the data-plane listener.
const Prefix = "/-/connections/"

// target is a request target that passed the rules: the name of the connection, and the rest of the path and the
// query as the caller sent them.
type target struct {
	name, rest, query string
	hasQuery          bool
}

var (
	errNotConnection = errors.New("call: the path is not a connection")
	errNoSuchName    = errors.New("call: no connection can have this name")
	errPath          = errors.New("call: the path breaks a rule")
)

// parseTarget reads the raw target of a request (r.RequestURI).
func parseTarget(string) (target, error) { return target{}, errors.New("not implemented") }

// join returns the URL of the outgoing request, or an error when what it built is not base path + rest.
func join(*url.URL, target) (*url.URL, error) { return nil, errors.New("not implemented") }
