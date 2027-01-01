package recognizer

import "regexp"

// The contract, version 2: JSON over HTTP. A client ignores the members of an answer it does not know.

const maxAnswerBytes = 4 << 20

// What a recognizer says of itself ends in log lines, so only values of these shapes are accepted: none of them
// can hold a sentence.
var (
	reContract  = regexp.MustCompile(`^([0-9]{1,4})\.[0-9]{1,4}$`)
	reDigest    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	reModelName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
)

type wireModel struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// errorOverloaded is the one code of an error answer that changes how a status is read.
const errorOverloaded = "overloaded"
