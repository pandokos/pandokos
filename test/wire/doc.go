// Package wire helps the tests that look at requests and answers as they are on the wire: the recorded streams of
// the providers, a client that reads a stream, a whole-text reference for restoring, a restorer of texts that is
// written apart from the product, and a comparison of two bodies string by string. It imports no code under test
// but the interfaces of the families.
package wire
