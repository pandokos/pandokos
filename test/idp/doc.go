// Package idp holds the tests of trusted token issuers against real identity providers: Keycloak, Ory Hydra and
// authentik in containers (sprint 4.1, section 7). Keycloak also asks for client certificates and binds the tokens
// of two clients (sprint 8.4); Hydra and authentik do not support RFC 8705. They run only with the build tag idp,
// after "make db-up" and "make idp-up", as "make test-idp". A test behind the tag fails, never skips, when a
// provider, the rig's client certificates or the database is missing.
package idp
