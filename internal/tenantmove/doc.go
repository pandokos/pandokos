// Package tenantmove moves a tenant between two cells (sprint 8.3, section 5.4): an owner-side tool that
// exports a tenant's rows into a bundle, re-wraps its data keys from one key-encryption key to another,
// imports the bundle into the destination cell, verifies it and releases the tenant at the source.
//
// Every SQL statement of the package is a string constant in inventory.go (ADR 0085). This is the
// scaffolding of the sprint: the types and the entry points exist, and every entry point answers
// ErrNotImplemented until the sprint implements it.
package tenantmove
