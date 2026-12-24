// Package personal is the canary of personal values: invented values that the suites send through the product,
// the search that finds them again in anything the product wrote, and the tables of the places and outputs.
//
// The search decodes an output and looks for one canonical needle of each value, so that a value is found
// inside a larger encoded body too. Design: planning/epics/16-pseudonymization/16.5-lifecycle-and-proof.
//
// It is a helper for tests under test/ only. No value is written in a file: all are built at run time.
package personal
