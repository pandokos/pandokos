package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// contentFormat is the first byte of the content of a policy. It differs from those of an entry of the vault, so that
// neither opens as the other.
const contentFormat = 0x10

// MaxContentBytes is the largest encoded content a policy can hold: what the column takes, less the 29 bytes that
// sealing adds.
const MaxContentBytes = 786432 - 29

// errContent is what Decode answers: the decoder's own message can quote what it read.
var errContent = errors.New("policy: not the content of a policy")

// Encode writes a content as the bytes that are sealed; Decode reads them.
func (c Content) Encode() []byte {
	out := Content{Patterns: orEmpty(c.Patterns), Terms: slices.Clone(orEmpty(c.Terms)), Allow: orEmpty(c.Allow)}
	for i := range out.Terms {
		out.Terms[i].Values = orEmpty(out.Terms[i].Values)
	}
	var b bytes.Buffer
	b.WriteByte(contentFormat)
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		panic("policy: a content of strings does not encode") // unreachable: strings and slices alone
	}
	return bytes.TrimSuffix(b.Bytes(), []byte{'\n'})
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Decode reads what Encode wrote, and nothing else.
func Decode(sealed []byte) (Content, error) {
	if len(sealed) == 0 || sealed[0] != contentFormat {
		return Content{}, errContent
	}
	body := sealed[1:]
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var c Content
	if err := dec.Decode(&c); err != nil || dec.InputOffset() != int64(len(body)) {
		return Content{}, errContent
	}
	return c, nil
}
