package cbadmin

import "time"

// ConsentOptions configure the start of a consent.
type ConsentOptions struct {
	// RedirectURI is the address of the return at this installation; empty: no consent can be started.
	RedirectURI string
	// TTL is the life of a started consent.
	TTL time.Duration
}
