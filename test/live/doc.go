// Package live holds the measure of how often an answer of a real model comes back with a token that was not
// restored. This part of it calls no provider and reads no key: the cases, the judge of an answer, the ledger that
// guards the money and the report.
//
// The judge knows nothing of the product, so that it cannot share a fault of the product: the package imports
// nothing under internal/.
package live
