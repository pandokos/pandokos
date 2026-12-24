// Package psstore keeps the vault in the database: the statements, the lock of a scope, its counters, and the
// sealing and opening of its values. It is the only package of the module that imports the kernel's vault. It holds
// no rule of protection: it loads a scope.State, writes a scope.Plan, and takes its locks in one order everywhere:
// the settings row of the tenant, then scope rows in the order of id, then entries in the order of id, and only then
// the tenant's audit log.
//
// The design is planning/epics/16-pseudonymization/16.2-the-vault-and-the-direct-api/sprint.md, sections 5.2, 5.3
// and 5.10.
package psstore
