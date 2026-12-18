//go:build !unix

package valkeytest

// reservePort is not supported here: Refuse only closes the listener and the port may be taken meanwhile.
func reservePort(string) (func(), error) { return func() {}, nil }
