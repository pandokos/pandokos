package apitest

import (
	"encoding/hex"
	"strings"
)

// StoredInClear reports whether a text of Snapshot holds one of the values as it is: as text, or as the
// hexadecimal form in which a column of bytes is printed. Canary tests of sealed values use it.
func StoredInClear(snapshot string, values ...[]byte) bool {
	for _, v := range values {
		if len(v) == 0 {
			continue
		}
		if strings.Contains(snapshot, string(v)) || strings.Contains(snapshot, hex.EncodeToString(v)) {
			return true
		}
	}
	return false
}
