package topology

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestNormalize: what differs between two installations is replaced by its kind, the rest is kept, and
// object keys come out sorted.
func TestNormalize(t *testing.T) {
	t.Parallel()
	in := `{"id":"0192f0a8-5d3c-7a4e-9b1f-2c8d4e6f7a80","b":1,"a":"x","at":"2026-12-02T10:11:12.345Z",` +
		`"hash":"` + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + `","req":"0123456789abcdef0123456789abcdef","list":[{"code":"limit_exceeded"}]}`
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(Normalize([]byte(in)))
	got := strings.TrimSpace(buf.String())
	const want = `{"a":"x","at":"<instant>","b":1,"hash":"<hash>","id":"<uuid>","list":[{"code":"limit_exceeded"}],"req":"<request-id>"}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
