package recognizer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

var errRefused = errors.New("refused")

// document reads data as exactly one JSON value into v.
func document(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(v); err != nil {
		return errRefused
	}
	if _, err := d.Token(); err != io.EOF {
		return errRefused
	}
	return nil
}

func modelOf(m wireModel) (Model, bool) {
	return Model(m), reModelName.MatchString(m.Name) && reDigest.MatchString(m.Digest)
}

// errorCode reads an error answer up to its code; "" when there is none.
func errorCode(r io.Reader) string {
	d := json.NewDecoder(r)
	// member moves to the value of the member name of the object that starts here.
	member := func(name string) bool {
		if t, err := d.Token(); err != nil || t != json.Delim('{') {
			return false
		}
		for d.More() {
			t, err := d.Token()
			if err != nil {
				return false
			}
			if t == name {
				return true
			}
			var skipped json.RawMessage
			if d.Decode(&skipped) != nil {
				return false
			}
		}
		return false
	}
	if !member("error") || !member("code") {
		return ""
	}
	t, err := d.Token()
	if err != nil {
		return ""
	}
	code, _ := t.(string)
	return code
}
