package openai_test

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
)

// BenchmarkManyMembers measures a body of 10 MB that is nothing but top-level members, and the part of it that is
// the reading of the JSON.
func BenchmarkManyMembers(b *testing.B) {
	for _, c := range []struct{ name, prefix string }{{"ascii", "k"}, {"not ascii", "é"}} {
		var body bytes.Buffer
		body.WriteString(`{"model":"m"`)
		for i := range 880_000 {
			body.WriteString(`,"` + c.prefix + strconv.Itoa(i) + `":1`)
		}
		body.WriteByte('}')
		b.Run(c.name, func(b *testing.B) {
			for range b.N {
				if _, err := openai.ParseOperation(openai.OperationResponses, body.Bytes()); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(c.name+", the scan alone", func(b *testing.B) {
			for range b.N {
				if _, _, err := family.ScanObject(body.Bytes()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
