// Package cells is the harness of the suites of sprint 8.3: a pair of cells of one platform (a pool and a
// silo, each its own installation with its own database, key-encryption key and counter-store prefix, sharing
// one fake provider), a test edge that routes by Host as the bridge of section 5.3 does, and the commands of
// the move of a tenant between the cells (section 5.6) run as the built binary.
//
// No build tag: the suites run in make test. It is a helper for tests under test/ only.
package cells
