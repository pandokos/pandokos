//go:build !unix

package testutil

// ReservePort is not supported here: the port may be taken meanwhile.
func ReservePort(string) (func(), error) { return func() {}, nil }
