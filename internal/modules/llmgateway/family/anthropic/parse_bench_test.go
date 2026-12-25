package anthropic_test

import (
	"bytes"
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
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(body.Len()))
			b.ReportAllocs()
			for range b.N {
				if _, err := anthropic.ParseOperation(anthropic.OperationMessages, body.Bytes()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
