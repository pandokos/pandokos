package wire_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/openai"
	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

var operations = map[string]struct {
	adapter   family.Adapter
	operation string
}{
	"messages":  {anthropic.Adapter(), "messages"},
	"chat":      {openai.Adapter(), "chat.completions"},
	"responses": {openai.Adapter(), "responses"},
}

var protocols = []string{"messages", "chat", "responses"}

func restorer(t testing.TB, protocol string, texts *families.Restorers, strip bool) family.StreamRestorer {
	t.Helper()
	o := operations[protocol]
	op := families.Operation(t, o.adapter, o.operation)
	return o.adapter.NewStreamRestorer(op, texts.New, o.adapter.NewStreamReader(op, strip))
}

// restore runs a stream through a restorer in the chunks given.
func restore(t testing.TB, protocol string, values map[string]string, chunks ...[]byte) []byte {
	t.Helper()
	r := restorer(t, protocol, &families.Restorers{Values: values}, false)
	var out []byte
	for _, c := range chunks {
		out = append(out, r.Filter(c)...)
	}
	return append(out, r.Flush()...)
}

func read(t testing.TB, protocol string, body []byte) *wire.Read {
	t.Helper()
	r, err := wire.ReadStream(protocol, body)
	if err != nil {
		t.Fatalf("%s: %v", protocol, err)
	}
	return r
}

// sameText compares a restored text with the reference: a document by what it decodes to.
func sameText(got, want string) bool {
	if got == want {
		return true
	}
	var g, w any
	if !wire.IsDocument(want) || json.Unmarshal([]byte(got), &g) != nil || json.Unmarshal([]byte(want), &w) != nil {
		return false
	}
	a, _ := json.Marshal(g)
	b, _ := json.Marshal(w)
	return string(a) == string(b)
}

// same compares what a client reads of the restored stream with the answer restored whole: every text, the
// reasoning as it came, every place that repeats a text, the numbers of the events. It prints lengths only.
func same(t testing.TB, name, protocol string, in, out []byte, values map[string]string) {
	t.Helper()
	before, after := read(t, protocol, in), read(t, protocol, out)
	if len(after.Blocks) != len(before.Blocks) {
		t.Fatalf("%s: %d texts, %d before", name, len(after.Blocks), len(before.Blocks))
	}
	restored := func(s, kind string) string {
		if kind == "text" || kind == "tool_use" {
			return wire.Whole(s, values)
		}
		return s
	}
	for i, b := range before.Blocks {
		a := after.Blocks[i]
		if a.Key != b.Key || a.Kind != b.Kind || a.Name != b.Name {
			t.Fatalf("%s: text %d is another one", name, i)
		}
		if want := restored(b.Text(), b.Kind); !sameText(a.Text(), want) {
			t.Fatalf("%s: text %s (%s): %d bytes read, %d wanted", name, b.Key, b.Kind, len(a.Text()), len(want))
		}
	}
	if len(after.Places) != len(before.Places) {
		t.Fatalf("%s: %d repeated texts, %d before", name, len(after.Places), len(before.Places))
	}
	for key, list := range before.Places {
		got := after.Places[key]
		if len(got) != len(list) {
			t.Fatalf("%s: text %s is repeated %d times, %d before", name, key, len(got), len(list))
		}
		for i, s := range list {
			if !sameText(got[i], wire.Whole(s, values)) {
				t.Errorf("%s: text %s, place %d is not restored as the whole answer", name, key, i)
			}
		}
	}
	for i, s := range before.Instructions {
		if i >= len(after.Instructions) || after.Instructions[i] != wire.Prose(s, values) {
			t.Errorf("%s: instructions %d are not restored", name, i)
		}
	}
	for i := 1; i < len(after.Numbers); i++ {
		if after.Numbers[i] != after.Numbers[i-1]+1 {
			t.Fatalf("%s: event numbers %d then %d", name, after.Numbers[i-1], after.Numbers[i])
		}
	}
}

func recordings(t testing.TB) []wire.Recording {
	t.Helper()
	recs, err := wire.Recordings()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// styled writes every string of the data of a stream in another way: "html" or "ascii".
func styled(body []byte, style string, crlf bool) []byte {
	lines := strings.Split(string(body), "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		out, strs := wire.Segments([]byte(line[len("data: "):]))
		var b strings.Builder
		b.WriteString("data: ")
		for j, raw := range strs {
			var s string
			_ = json.Unmarshal([]byte(raw), &s)
			b.WriteString(out[j])
			b.WriteString(encode(s, style))
		}
		b.WriteString(out[len(out)-1])
		lines[i] = b.String()
	}
	out := strings.Join(lines, "\n")
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out)
}

func encode(s, style string) string {
	switch style {
	case "html":
		b, _ := json.Marshal(s)
		return string(b)
	case "ascii":
		var b strings.Builder
		b.WriteByte('"')
		for _, u := range utf16Of(s) {
			b.WriteString(`\u`)
			for shift := 12; shift >= 0; shift -= 4 {
				b.WriteByte("0123456789abcdef"[u>>shift&15])
			}
		}
		b.WriteByte('"')
		return b.String()
	}
	return wire.Quote(s)
}
