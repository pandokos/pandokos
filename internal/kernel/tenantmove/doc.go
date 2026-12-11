// Package tenantmove moves a tenant between two cells (sprint 8.3, section 5.4): an owner-side tool that
// exports a tenant's rows into a bundle, re-wraps its data keys from one key-encryption key to another,
// imports the bundle into the destination cell, verifies it and releases the tenant at the source.
//
// Every SQL statement of the package is a string constant in inventory.go (ADR 0085): what varies reaches a
// statement as a bound parameter or through the tenant setting of the transaction, never as text put into it.
// The tool connects as a transfer user that the operator's database administrator creates for the move, and
// the import and the release turn the triggers off for their own transaction only.
package tenantmove
