package admin

import (
	"encoding/base64"
	"encoding/json"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Cursor is the position of a list: the sort key, the name and the identifier of the last row.
type Cursor struct {
	S string `json:"s"`
	N string `json:"n,omitempty"`
	I string `json:"i"`
	// F, T and P are the window and the provider filter of a usage list, which a cursor carries
	// because the default window moves with the clock.
	F string `json:"f,omitempty"`
	T string `json:"t,omitempty"`
	P string `json:"p,omitempty"`
	// L is the limit_state filter of a usage list.
	L string `json:"l,omitempty"`
	// Q holds the filters of an audit list, encoded as a query string.
	Q string `json:"q,omitempty"`
}

// EncodeCursor encodes the cursor of a list ordered by name.
func EncodeCursor(sort, name, id string) string {
	return EncodeFullCursor(Cursor{S: sort, N: name, I: id})
}

// EncodeFullCursor encodes a cursor with all its members.
func EncodeFullCursor(c Cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor returns the position a cursor names. An empty cursor is the first page. A cursor
// that does not decode, or that was made for another sort, is invalid_request on cursor.
func DecodeCursor(raw, sort string) (after bool, name, id string, err error) {
	if raw == "" {
		return false, "", "", nil
	}
	c, err := DecodeFullCursor(raw, sort)
	if err != nil {
		return false, "", "", err
	}
	return true, c.N, c.I, nil
}

// DecodeFullCursor decodes a non-empty cursor made for the sort, with every member it carries.
func DecodeFullCursor(raw, sort string) (Cursor, error) {
	const msg = "is not a cursor of this collection and sort"
	b, derr := base64.RawURLEncoding.DecodeString(raw)
	if derr != nil {
		return Cursor{}, Invalid("cursor", msg)
	}
	var c Cursor
	if json.Unmarshal(b, &c) != nil || c.S != sort || len(c.N) > 200 || len(c.F) > 64 || len(c.T) > 64 || len(c.P) > 64 || len(c.Q) > 2048 {
		return Cursor{}, Invalid("cursor", msg)
	}
	if _, perr := tenant.ParseID(c.I); perr != nil {
		return Cursor{}, Invalid("cursor", msg)
	}
	return c, nil
}
