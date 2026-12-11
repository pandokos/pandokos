// Package certbundle is the shape of a PEM bundle of certificates, shared by the parser of client certificate
// authorities (internal/kernel/authn) and by the declarative documents of the command line, which must not reach the
// database: it holds nothing but the shape and the canonical form, no judgement about a certificate.
package certbundle

import (
	"bytes"
	"encoding/pem"
)

// The rules of the shape of a bundle.
const (
	RuleShape = "shape"
	RuleCount = "count"
)

// pemBegin starts every PEM block (written in two parts: no source file holds the armour of a block).
const pemBegin = "-----" + "BEGIN "

const (
	// MaxBytes is the largest bundle.
	MaxBytes = 65536
	// MaxCertificates is the most certificates in one bundle.
	MaxCertificates = 8
)

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r'
}

// Split returns the DER of each block of a bundle that holds only PEM blocks of type CERTIFICATE, without
// headers, with nothing but white space around them, at most MaxBytes and at most MaxCertificates. A failed
// rule is returned as its word; the rest of the result is then nil.
func Split(bundle string) ([][]byte, string) {
	if len(bundle) > MaxBytes {
		return nil, RuleShape
	}
	rest := []byte(bundle)
	var out [][]byte
	for {
		rest = bytes.TrimLeftFunc(rest, isSpace)
		if len(rest) == 0 {
			return out, ""
		}
		if !bytes.HasPrefix(rest, []byte(pemBegin)) {
			return nil, RuleShape
		}
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil || b.Type != "CERTIFICATE" || len(b.Headers) != 0 {
			return nil, RuleShape
		}
		out = append(out, b.Bytes)
		if len(out) > MaxCertificates {
			return nil, RuleCount
		}
	}
}

// Canonical writes the stored form of a bundle: each certificate encoded from its DER, in order.
func Canonical(ders [][]byte) string {
	var out []byte
	for _, d := range ders {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: d})...)
	}
	return string(out)
}
