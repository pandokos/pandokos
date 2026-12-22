// Package call serves a brokered call: a program of a tenant calls an external API through a connection without
// holding its credential. The handler authenticates the caller, checks the permission and the access of the
// connection, records the call, injects the credential and forwards the request to the connection's address only.
package call
