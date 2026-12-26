package anthropic_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
)

// BenchmarkParseOperation measures the reading of a request body of 100 KB and 1 MB, which every call pays.
func BenchmarkParseOperation(b *testing.B) {
	for _, c := range []struct {
		name     string
		size, of int
	}{{"100KB", 100 << 10, 20}, {"1MB", 1 << 20, 100}} {
		var body bytes.Buffer
		body.WriteString(`{"model":"m","max_tokens":16,"tools":[{"name":"t","input_schema":{"type":"object"}}],"messages":[`)
		text := strings.Repeat("lorem ipsum \\\"dolor\\\" sit amet ", c.size/c.of/31)
		for i := range c.of {
			if i > 0 {
				body.WriteByte(',')
			}
			body.WriteString(`{"role":"user","content":[{"type":"text","text":"` + text + `"}]}`)
		}
		body.WriteString(`]}`)
		a := anthropic.Adapter()
		op := opNamed(b, a, anthropic.OperationMessages)
		for name, h := range map[string]http.Header{
			c.name: {}, c.name + " with tools defined inside": {"Anthropic-Beta": {"inline-tools-2026-09-15"}},
		} {
			b.Run(name, func(b *testing.B) {
				b.SetBytes(int64(body.Len()))
				b.ReportAllocs()
				for range b.N {
					if _, err := a.ParseRequest(op, body.Bytes(), h); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
