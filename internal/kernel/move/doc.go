// Package move moves an organization and its tenants between two cells (sprint 13.4, section 5.2; sprint 8.3 for
// the tenant it began with): an owner-side tool that exports the organization's rows and each tenant's into a
// bundle, re-wraps the organization's keys from one key-encryption key to another, imports the bundle into the
// destination cell, verifies it and releases the organization at the source.
//
// Every SQL statement of the package is a string constant in inventory.go (ADR 0085): what varies reaches a
// statement as a bound parameter or through the organization and tenant settings of the transaction, never as text
// put into it. The tool connects as a transfer user that the operator's database administrator creates for the
// move, and the import and the release turn the triggers off for their own transaction only.
package move
