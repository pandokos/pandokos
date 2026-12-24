// Package live holds the measure of how often an answer of a real model comes back with a token that was not
// restored. Outside its test files it calls no provider and reads no key: the cases, the judge of an answer, the
// ledger that guards the money and the report. The run through the product is in run_test.go; "make live" is its
// command with real providers, and keeps its answers, its ledger and its report in local/live/.
//
// The judge knows nothing of the product, so that it cannot share a fault of the product: the package imports
// nothing under internal/.
package live
