// Package perm holds the permissions of the llm-gateway module: their names, their descriptions, scopes
// and ranks, and the built-in roles that hold them. It declares them to the catalogue of the kernel's
// authz package when it is initialized, so that every binary that links it, tests included, has them.
// It is a leaf: it imports authz and nothing of the module.
package perm
