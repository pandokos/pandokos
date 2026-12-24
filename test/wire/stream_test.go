package wire_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

func utf16Of(s string) []uint16 { return utf16.Encode([]rune(s)) }

var values = map[string]string{"NAME_1": "Ada", "SURNAME_2": "Verdi", "EMAIL_1": "ada@example.com"}

var numbers = regexp.MustCompile(`"sequence_number":[0-9]+`)

// TestRecordedStreams is T-2041.
func TestRecordedStreams(t *testing.T) {
	for _, r := range recordings(t) {
		out := restore(t, r.Protocol, r.Values, r.Body)
		same(t, r.Name, r.Protocol, r.Body, out, r.Values)
		// An event without a text of the answer is written as it came. In responses an added event renumbers
		// the ones after it, so there the number is left out of the comparison.
		for i, ev := range wire.EventsOf(r.Body) {
			if bytes.Contains(ev, []byte("delta")) || bytes.Contains(ev, []byte("<")) || bytes.Contains(ev, []byte(".done")) ||
				bytes.Contains(ev, []byte("completed")) || bytes.Contains(ev, []byte("content_block_stop")) ||
				bytes.Contains(ev, []byte("finish_reason\":\"")) || bytes.Contains(ev, []byte("[DONE]")) {
				continue
			}
			written := out
			if r.Protocol == "responses" {
				ev, written = numbers.ReplaceAll(ev, nil), numbers.ReplaceAll(out, nil)
			}
			if !bytes.Contains(written, ev) {
				t.Errorf("%s: event %d, with no text, was changed", r.Name, i)
			}
		}
		// With no token issued nothing is replaced.
		same(t, r.Name+", no token", r.Protocol, r.Body, restore(t, r.Protocol, nil, r.Body), nil)
	}
}

type cloner interface{ Clone() family.StreamRestorer }

// TestCutAtEveryByte is T-2042. A stream is restored event by event; for every byte of every event a copy of
// the restorer as it was before that event takes the event in two chunks: it must write the same bytes and end
// as the restorer that took it whole. By induction the whole stream cut there gives the same bytes. One stream
// at a time is also fed one byte at a time.
func TestCutAtEveryByte(t *testing.T) {
	for _, rec := range recordings(t) {
		t.Run(rec.Name, func(t *testing.T) {
			whole := restorer(t, rec.Protocol, &families.Restorers{Values: rec.Values}, false)
			var want []byte
			for n, ev := range wire.EventsOf(rec.Body) {
				c, ok := whole.(cloner)
				if !ok {
					t.Fatal("the restorer of this protocol has no Clone")
				}
				before := c.Clone()
				out := whole.Filter(ev)
				want = append(want, out...)
				out = bytes.Clone(out)
				var after []byte
				for k := 1; k < len(ev); k++ {
					two := before.(cloner).Clone()
					got := append(bytes.Clone(two.Filter(ev[:k])), two.Filter(ev[k:])...)
					if after == nil {
						after = bytes.Clone(whole.(cloner).Clone().Flush())
					}
					if !bytes.Equal(got, out) || !bytes.Equal(two.Flush(), after) {
						t.Fatalf("event %d cut at byte %d: other bytes", n, k)
					}
				}
			}
			want = append(want, whole.Flush()...)
			var chunks [][]byte
			for i := range rec.Body {
				chunks = append(chunks, rec.Body[i:i+1])
			}
			if got := restore(t, rec.Protocol, rec.Values, chunks...); !bytes.Equal(got, want) {
				t.Errorf("fed one byte at a time: %d bytes, %d event by event", len(got), len(want))
			}
		})
	}
}

func runes(s string) (out []string) {
	for _, r := range s {
		out = append(out, string(r))
	}
	return out
}

const prose = "Dear <NAME_1> <SURNAME_2>, is 3 < 4? Write to <EMAIL_1> or <NAME_9>. <NAME"

// TestHeldProse is T-2043: after every event what the client has not yet got of the restored prose is at most
// the longest token.
func TestHeldProse(t *testing.T) {
	long := strings.Repeat(prose+" ", 4) + "<" + strings.Repeat(" ", 200) + "end"
	for _, protocol := range protocols {
		sc := wire.Script{Specs: []wire.Spec{{}}, Closed: true}
		for _, c := range runes(long) {
			sc.Steps = append(sc.Steps, wire.Step{Piece: c})
		}
		r := restorer(t, protocol, &families.Restorers{Values: values}, false)
		var in, out []byte
		for _, ev := range wire.EventsOf(wire.Build(protocol, sc)) {
			in = append(in, ev...)
			out = append(out, r.Filter(ev)...)
			sent, got := read(t, protocol, in), read(t, protocol, out)
			if len(sent.Blocks) == 0 {
				continue
			}
			text := ""
			if len(got.Blocks) > 0 {
				text = got.Blocks[0].Text()
			}
			want := wire.Prose(sent.Blocks[0].Text(), values)
			// A token that has not ended is restored later: compare up to where the client is.
			held := len(sent.Blocks[0].Text()) - len(text)
			if strings.HasPrefix(want, text) {
				held = len(want) - len(text)
			}
			if held > 120 {
				t.Fatalf("%s: %d bytes of prose are held", protocol, held)
			}
		}
	}
}

// TestOtherWritings is T-2044.
func TestOtherWritings(t *testing.T) {
	for _, rec := range recordings(t) {
		for _, c := range []struct {
			style string
			crlf  bool
		}{{"html", false}, {"ascii", false}, {"raw", true}, {"ascii", true}} {
			body := styled(rec.Body, c.style, c.crlf)
			same(t, fmt.Sprintf("%s %s crlf %t", rec.Name, c.style, c.crlf), rec.Protocol, body, restore(t, rec.Protocol, rec.Values, body), rec.Values)
		}
	}
}

// TestInterleavedTexts is T-2045: the pieces of several texts in 400 orders.
func TestInterleavedTexts(t *testing.T) {
	texts := []string{prose, `{"to":"<EMAIL_1>","who":"<NAME_1>"}`, `{"who":"<SURNAME_2>"}`, "bye <NAME_1>."}
	shapes := map[string][]wire.Spec{
		"messages":  {{}, {Tool: true}, {Tool: true}, {}},
		"chat":      {{}, {Tool: true}, {Tool: true}, {Choice: 1}},
		"responses": {{}, {Tool: true}, {Tool: true}, {}},
	}
	random := rand.New(rand.NewPCG(1, 2))
	for order := range 400 {
		protocol := protocols[order%3]
		sc := wire.Script{Specs: shapes[protocol], Closed: true}
		left := make([][]string, len(texts))
		for i, s := range texts {
			for r := runes(s); len(r) > 0; {
				n := min(1+random.IntN(9), len(r))
				left[i], r = append(left[i], strings.Join(r[:n], "")), r[n:]
			}
		}
		for {
			var open []int
			for i := range left {
				if len(left[i]) > 0 {
					open = append(open, i)
				}
			}
			if len(open) == 0 {
				break
			}
			i := open[random.IntN(len(open))]
			sc.Steps, left[i] = append(sc.Steps, wire.Step{Text: i, Piece: left[i][0]}), left[i][1:]
		}
		body := wire.Build(protocol, sc)
		same(t, fmt.Sprintf("%s order %d", protocol, order), protocol, body, restore(t, protocol, values, body), values)
	}
}

// TestHostileArguments is T-2046: the arguments stay JSON at every cut and decode to the values.
func TestHostileArguments(t *testing.T) {
	hostile := map[string]string{"NAME_1": `A "quoted" \ name`, "SURNAME_2": "two\nlines\t</script> \u2028", "EMAIL_1": `{"a":1}`}
	arguments := `{"a":"<NAME_1>","b":["x <SURNAME_2> y"],"c":{"<NAME_1>":"<EMAIL_1>"}}`
	for _, protocol := range protocols {
		for k := 1; k < len(arguments); k++ {
			body := wire.Build(protocol, wire.Script{Specs: []wire.Spec{{Tool: true}}, Closed: true,
				Steps: []wire.Step{{Piece: arguments[:k]}, {Piece: arguments[k:]}}})
			got := read(t, protocol, restore(t, protocol, hostile, body))
			if len(got.Blocks) != 1 || !json.Valid([]byte(got.Blocks[0].Text())) {
				t.Fatalf("%s cut %d: the arguments are not JSON", protocol, k)
			}
			var args struct {
				A string
				B []string
			}
			if err := json.Unmarshal([]byte(got.Blocks[0].Text()), &args); err != nil || args.A != hostile["NAME_1"] ||
				len(args.B) != 1 || args.B[0] != "x "+hostile["SURNAME_2"]+" y" {
				t.Fatalf("%s cut %d: the arguments do not decode to the values", protocol, k)
			}
		}
	}
}

// TestStoppedStreams is T-2048: a stream that stops after any character, with or without its last events.
func TestStoppedStreams(t *testing.T) {
	for _, text := range []string{prose, `{"a":"<NAME_1>","b":2}`} {
		tool := wire.IsDocument(text)
		for _, protocol := range protocols {
			all := runes(text)
			for n := 1; n <= len(all); n++ {
				for _, closed := range []bool{false, true} {
					sc := wire.Script{Specs: []wire.Spec{{Tool: tool}}, Closed: closed}
					for _, c := range all[:n] {
						sc.Steps = append(sc.Steps, wire.Step{Piece: c})
					}
					got := read(t, protocol, restore(t, protocol, values, wire.Build(protocol, sc)))
					want := wire.Whole(strings.Join(all[:n], ""), values)
					if len(got.Blocks) != 1 || !sameText(got.Blocks[0].Text(), want) {
						t.Fatalf("%s stopped after %d characters, closed %t: what was held is not written", protocol, n, closed)
					}
				}
			}
		}
	}
}

// TestRepeatedTexts is T-2049: the four places of responses, the instructions of three events, the numbers.
func TestRepeatedTexts(t *testing.T) {
	sc := wire.Script{Specs: []wire.Spec{{}, {Tool: true}}, Closed: true,
		Steps: []wire.Step{{Text: 0, Piece: "hi <NAM"}, {Text: 0, Piece: "E_1> <"}, {Text: 1, Piece: `{"w":"<NAME_1>"}`}}}
	body := wire.Build("responses", sc)
	texts := &families.Restorers{Values: values}
	r := restorer(t, "responses", texts, false)
	out := append(r.Filter(body), r.Flush()...)
	same(t, "responses", "responses", body, out, values)
	got := read(t, "responses", out)
	if len(got.Instructions) != 3 {
		t.Errorf("%d events repeat the instructions", len(got.Instructions))
	}
	if len(got.Places["0.0"]) != 4 || len(got.Places["1.0"]) != 3 {
		t.Errorf("the places: %d and %d", len(got.Places["0.0"]), len(got.Places["1.0"]))
	}
	echoes := 0
	for _, a := range texts.Asked {
		if a.Echo {
			echoes++
		}
	}
	if echoes != 3 {
		t.Errorf("%d restorers were asked as an echo, want one for each of the instructions", echoes)
	}
}

// TestLargeRepeatedText is part of T-2033: an event of 2 MiB that repeats a text is restored.
func TestLargeRepeatedText(t *testing.T) {
	long := strings.Repeat("x", 2<<20) + " <NAME_1>"
	event := `event: response.output_text.done` + "\n" + `data: {"type":"response.output_text.done","sequence_number":0,"output_index":0,"content_index":0,"text":` + wire.Quote(long) + "}\n\n"
	got := read(t, "responses", restore(t, "responses", values, []byte(event)))
	if p := got.Places["0.0"]; len(p) != 1 || p[0] != strings.Repeat("x", 2<<20)+" Ada" {
		t.Error("an event of 2 MiB that repeats a text is not restored")
	}
}

// TestMemberOfTheStream is the streams' half of T-2051.
func TestMemberOfTheStream(t *testing.T) {
	const member = `{"tokens_not_restored":["<NAME_7>"]}`
	text := []wire.Step{{Text: 0, Piece: "hi <NAME_7>"}}
	run := func(protocol string, sc wire.Script, strip bool, left ...string) *wire.Read {
		r := restorer(t, protocol, &families.Restorers{Values: values}, strip)
		r.Report(func() []string { return left })
		return read(t, protocol, append(r.Filter(wire.Build(protocol, sc)), r.Flush()...))
	}
	for _, c := range []struct {
		name, protocol, event string
		strip                 bool
		choices               int
	}{
		{"messages", "messages", "message_delta", false, 1},
		{"responses", "responses", "response.completed", false, 1},
		{"chat, usage asked by the caller", "chat", "chat.completion.chunk", false, 1},
		{"chat, usage removed by the gateway", "chat", "chat.completion.chunk", true, 1},
		{"chat, three choices", "chat", "chat.completion.chunk", false, 3},
	} {
		sc := wire.Script{Closed: true}
		for i := range c.choices {
			sc.Specs = append(sc.Specs, wire.Spec{Choice: i})
			sc.Steps = append(sc.Steps, wire.Step{Text: i, Piece: text[0].Piece})
		}
		got := run(c.protocol, sc, c.strip, "<NAME_7>")
		if len(got.Members) != 1 || got.Members[0] != c.event+" "+member {
			t.Errorf("%s: %d members, or in another event", c.name, len(got.Members))
		}
		if c.protocol == "chat" {
			last := got.Events[len(got.Events)-1]
			choices, _ := last["choices"].([]any)
			if _, ok := last["pandokos"]; !ok || last["choices"] == nil || len(choices) != 0 || last["id"] != "chatcmpl-1" ||
				last["model"] != "m-9" || last["created"] != float64(1) || last["usage"] != nil || !got.Done {
				t.Errorf("%s: the added chunk before [DONE] is not as designed", c.name)
			}
		}
		if got := run(c.protocol, sc, c.strip); len(got.Members) != 0 {
			t.Errorf("%s: a member with nothing to say", c.name)
		}
	}
}
