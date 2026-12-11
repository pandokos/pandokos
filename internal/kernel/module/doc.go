// Package module is the contract between the kernel and the modules compiled into a binary (ADR 0088,
// sprint 14.3): what a module declares, what it receives when it starts, and the checks that refuse a list
// of modules that cannot be composed.
//
// A module value is cheap to build and does no I/O until Register: the command line, the generators and the
// tests build the list to read the declarations and never call Register. The mechanisms of the kernel
// (declare, tenantexport, tenantmove, outbox, admin) take plain lists and import no module; the caller fills
// them from the modules.
package module
