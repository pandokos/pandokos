package gateway_test

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

// lastWithEnd gives the chunks one a read, and the end of the stream together with the last one.
type lastWithEnd struct{ chunks [][]byte }

func (r *lastWithEnd) Read(p []byte) (int, error) {
	n := copy(p, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	if len(r.chunks[0]) == 0 {
		r.chunks = r.chunks[1:]
	}
	if len(r.chunks) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func (r *lastWithEnd) Close() error { return nil }

// nearEnds is how far from the ends of an event every cut is tried. In the middle, where the restorer is only given
// the event in two parts before the end, one cut in cutStride is tried: every cut of an event costs its length again.
const (
	nearEnds  = 24
	cutStride = 101
)

// A provider's last read can hold data and the end of the stream at once. The caller of a protected stream is
// given the same bytes then, wherever the stream is cut in two, and wherever it stops.
func TestRestoredStreamThatEndsWithData(t *testing.T) {
	recordings, err := wire.Recordings()
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]struct {
		adapter   family.Adapter
		operation string
	}{
		"messages":  {anthropic.Adapter(), "messages"},
		"chat":      {openai.Adapter(), "chat.completions"},
		"responses": {openai.Adapter(), "responses"},
	}
	// A text of each protocol that ends while the start of a token is held, cut at every byte.
	for _, protocol := range []string{"messages", "chat", "responses"} {
		for i, text := range []string{"Dear <NAME_1>, <NA", `{"a":"<NAME_1>","b":"<NA`} {
			body := wire.Build(protocol, wire.Script{Specs: []wire.Spec{{Tool: i == 1}},
				Steps: []wire.Step{{Piece: text[:len(text)/2]}, {Piece: text[len(text)/2:]}}})
			recordings = append(recordings, wire.Recording{Name: fmt.Sprintf("held/%s-%d", protocol, i), Protocol: protocol,
				Values: map[string]string{"NAME_1": "Anna"}, Body: body})
		}
	}
	for _, rec := range recordings {
		t.Run(rec.Name, func(t *testing.T) {
			t.Parallel()
			route := routes[rec.Protocol]
			op := families.Operation(t, route.adapter, route.operation)
			texts := &families.Restorers{Values: rec.Values}
			whole := route.adapter.NewStreamRestorer(op, texts.New, route.adapter.NewStreamReader(op, false))
			state := func(r family.StreamRestorer) family.StreamRestorer {
				c, ok := r.(interface{ Clone() family.StreamRestorer })
				if !ok {
					t.Fatal("the restorer of this protocol has no Clone")
				}
				return c.Clone()
			}
			// From the state before an event, the event comes in the reads given, and the stream ends with the last.
			check := func(what string, event, at int, before family.StreamRestorer, chunks ...[]byte) {
				r := state(before)
				var want []byte
				for _, c := range chunks {
					want = append(want, r.Filter(c)...)
				}
				want = append(want, r.Flush()...)
				got, err := io.ReadAll(gateway.RestoringBody(route.adapter, op, state(before),
					&lastWithEnd{chunks: slices.Clone(chunks)}))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("%s, event %d byte %d: %d bytes read, %d wanted, %v", what, event, at, len(got), len(want), err)
				}
			}
			for n, ev := range wire.EventsOf(rec.Body) {
				before := state(whole)
				check("whole", n, len(ev), before, ev)
				for at := 1; at < len(ev); at++ {
					if !strings.HasPrefix(rec.Name, "held/") && at > nearEnds && at < len(ev)-nearEnds && at%cutStride != 0 {
						continue
					}
					check("cut in two", n, at, before, ev[:at], ev[at:])
					check("stopped", n, at, before, ev[:at])
				}
				whole.Filter(ev)
			}
		})
	}
}
