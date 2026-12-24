// Command x5 is experiment X-5 of the pseudonymization design: can the streams of answers be rewritten?
//
//	go run . -streams ../streams
//
// It restores the recorded streams of experiments/pseudonymization/streams (chat completions, responses,
// messages) and answers made up from their texts, in every way in which a stream can be cut, and compares what
// a client reads of each restored stream with the same answer restored whole. It is not part of the product:
// nothing here is built, shipped or run by its tests. Standard library only; no network.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type recording struct {
	name, protocol string
	body           []byte
	v              values
	read           *read
}

func load(dir string) []recording {
	files, _ := filepath.Glob(filepath.Join(dir, "*", "*.sse"))
	sort.Strings(files)
	var out []recording
	for _, f := range files {
		folder := filepath.Base(filepath.Dir(f))
		r := recording{name: folder + "/" + strings.TrimSuffix(filepath.Base(f), ".sse"), protocol: folder[strings.LastIndexByte(folder, '-')+1:]}
		var err error
		if r.body, err = os.ReadFile(f); err != nil {
			fatal(err)
		}
		meta, err := os.ReadFile(strings.TrimSuffix(f, ".sse") + ".json")
		if err != nil {
			fatal(err)
		}
		var m struct {
			Values map[string]string `json:"values"`
			Blocks []struct {
				Type, Joined string
			} `json:"blocks"`
		}
		if err := json.Unmarshal(meta, &m); err != nil {
			fatal(err)
		}
		r.v = values{}
		for token, value := range m.Values {
			label, n, _ := strings.Cut(token, "_")
			var number int
			fmt.Sscan(n, &number)
			r.v[keyOf(word{label: label, number: number})] = value
		}
		if r.read, err = readStream(r.protocol, r.body); err != nil {
			fatal(fmt.Errorf("%s: %w", r.name, err))
		}
		// What this program reads of a recording is what the script that recorded it had read.
		if len(m.Blocks) != len(r.read.blocks) {
			fatal(fmt.Errorf("%s: %d texts read, %d in its JSON file", r.name, len(r.read.blocks), len(m.Blocks)))
		}
		for i, b := range m.Blocks {
			if b.Joined != r.read.blocks[i].text() {
				fatal(fmt.Errorf("%s: text %d is not the one of its JSON file", r.name, i))
			}
		}
		out = append(out, r)
	}
	return out
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "x5:", err)
	os.Exit(2)
}

// result collects the figures of one check.
type result struct {
	name                string
	cases, cuts, failed atomic.Int64
	first               atomic.Pointer[string]
	took                time.Duration
}

func (r *result) fail(format string, a ...any) {
	r.failed.Add(1)
	s := fmt.Sprintf(format, a...)
	r.first.CompareAndSwap(nil, &s)
}

var workers = 2

// each runs fn on every item, on at most two cores.
func each[T any](items []T, fn func(T)) {
	var wg sync.WaitGroup
	ch := make(chan T)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range ch {
				fn(it)
			}
		}()
	}
	for _, it := range items {
		ch <- it
	}
	close(ch)
	wg.Wait()
}

// everyCut restores a stream cut in two at every byte. The stream is first restored event by event; then, for
// every byte of every event, a copy of the rewriter as it was before that event takes the event in two chunks
// cut at that byte: it must write the same bytes and be left in the same state as with the event whole. With
// that, by induction, the whole stream cut there gives the same bytes; one cut in every 257 is also run from the
// first byte to the last, and so is the stream one byte at a time.
func everyCut(res *result, name, protocol string, v values, body []byte) {
	want, _ := restore(protocol, v, body)
	rw := newRewriter(protocol, v, &report{})
	var bounds []int
	var fr framing
	at := 0
	fr.split(body, func(ev []byte) { at += len(ev); bounds = append(bounds, at) })
	start := 0
	for _, end := range bounds {
		before := rw.clone()
		var whole []byte
		rw.event(body[start:end], &whole)
		for i := start + 1; i < end; i++ {
			s := &stream{rw: before.clone()}
			got := append([]byte(nil), s.filter(body[start:i])...)
			got = append(got, s.filter(body[i:end])...)
			res.cuts.Add(1)
			if !bytes.Equal(got, whole) || len(s.fr.buf) != 0 || !reflect.DeepEqual(s.rw.clone(), rw.clone()) {
				res.fail("%s: cut at byte %d of %d gives other bytes or another state", name, i, len(body))
				return
			}
		}
		res.cuts.Add(1) // the cut between two events
		start = end
	}
	for i := 1; i < len(body); i += 257 {
		got, _ := restore(protocol, v, body[:i], body[i:])
		if !bytes.Equal(got, want) {
			res.fail("%s: cut at byte %d of %d, run whole, gives other bytes", name, i, len(body))
			return
		}
	}
	s := &stream{rw: newRewriter(protocol, v, &report{})}
	var got []byte
	for i := range body {
		got = append(got, s.filter(body[i:i+1])...)
	}
	got = append(got, s.end()...)
	if !bytes.Equal(got, want) {
		res.fail("%s: one byte at a time gives other bytes", name)
	}
}

type job struct {
	name, protocol string
	v              values
	body           []byte
}

// check runs one made-up answer: built, restored, read back and compared with the whole.
func check(res *result, name, protocol string, sc script, style int, v values) (out []byte) {
	in := build(protocol, sc, style)
	out, rw := restore(protocol, v, in)
	res.cases.Add(1)
	if err := same(protocol, in, out, v); err != nil {
		res.fail("%s (%s): %v", name, protocol, err)
	}
	_ = rw
	return in
}

var protocols = []string{"messages", "chat", "responses"}

func runes(s string) []int { // the byte offsets at which s can be cut
	var at []int
	for i := range s {
		at = append(at, i)
	}
	return append(at, len(s))
}

func main() {
	dir := flag.String("streams", "../streams", "the folder of the recorded streams")
	quick := flag.Bool("quick", false, "leave out the cuts at every byte of the streams written in other ways")
	random := flag.Int("random", 2_000_000, "random texts of the last check")
	flag.IntVar(&workers, "workers", 2, "cores used")
	out := flag.String("emit", "", "write the streams of trial A0 of sprint 16.4 into this folder and stop")
	flag.Parse()
	recs := load(*dir)
	if len(recs) == 0 {
		fatal(fmt.Errorf("no recorded stream in %s", *dir))
	}
	if *out != "" {
		emit(recs, *out)
		return
	}
	var results []*result
	start := func(name string) (*result, func()) {
		r := &result{name: name}
		results = append(results, r)
		t := time.Now()
		return r, func() {
			r.took = time.Since(t)
			fmt.Fprintf(os.Stderr, "%s: %d cases, %d cuts, %d failed, %s\n", r.name, r.cases.Load(), r.cuts.Load(), r.failed.Load(), r.took.Round(time.Millisecond))
			if s := r.first.Load(); s != nil {
				fmt.Fprintln(os.Stderr, "    first:", *s)
			}
		}
	}

	// The texts of the recordings: prose and arguments, each once.
	type sample struct {
		text string
		tool bool
		v    values
		rec  string
	}
	var samples []sample
	seen := map[string]bool{}
	tokens, restoredTokens := 0, 0
	for _, r := range recs {
		for _, b := range r.read.blocks {
			if (b.kind == "text" || b.kind == "tool_use") && !seen[b.text()] && b.text() != "" {
				seen[b.text()] = true
				samples = append(samples, sample{b.text(), b.kind == "tool_use", r.v, r.name})
			}
			if b.kind == "text" || b.kind == "tool_use" {
				var rep report
				whole(b.text(), r.v, &rep)
				tokens += rep.restored + rep.unknown + rep.incomplete
				restoredTokens += rep.restored
			}
		}
	}

	// 1. The recordings as they are: what a client reads is the answer restored whole; what is not text stays
	// byte for byte.
	res, done := start("1. recorded streams, whole")
	maxHeld, addedEvents, events, changed := 0, 0, 0, 0
	for _, r := range recs {
		res.cases.Add(1)
		out, rw := restore(r.protocol, r.v, r.body)
		if err := same(r.protocol, r.body, out, r.v); err != nil {
			res.fail("%s: %v", r.name, err)
		}
		addedEvents += added(rw)
		// Event by event: an event that carries no text of the answer is written as it came.
		one := newRewriter(r.protocol, r.v, &report{})
		var fr framing
		fr.split(r.body, func(ev []byte) {
			var out []byte
			one.event(ev, &out)
			events++
			if !bytes.HasSuffix(out, ev) {
				changed++
				// An event that follows an added one has another number, and nothing else.
				if !bytes.Contains(ev, []byte("delta")) && !bytes.Contains(ev, []byte(`<`)) && added(one) == 0 {
					res.fail("%s: an event with no text of the answer was changed", r.name)
				}
			}
		})
		// With no token issued for the call nothing is replaced: the texts are those that came.
		plain, _ := restore(r.protocol, values{}, r.body)
		if err := same(r.protocol, r.body, plain, values{}); err != nil {
			res.fail("%s, no token issued: %v", r.name, err)
		}
	}
	done()

	// 2. The recordings cut at every byte.
	res, done = start("2. recorded streams, cut at every byte")
	var jobs []job
	for _, r := range recs {
		jobs = append(jobs, job{r.name, r.protocol, r.v, r.body})
	}
	each(jobs, func(j job) { res.cases.Add(1); everyCut(res, j.name, j.protocol, j.v, j.body) })
	done()

	// 3. The same streams with their strings written in other ways, and with other ends of line: what a client
	// reads does not change; then cut at every byte.
	res, done = start("3. escapes on the wire (\\u003c, all \\uXXXX, CRLF), cut at every byte")
	jobs = nil
	for _, r := range recs {
		for _, way := range []struct {
			name  string
			style int
			crlf  bool
		}{{"html", styleHTML, false}, {"ascii", styleASCII, false}, {"crlf", styleRaw, true}} {
			body := restyleStream(r.body, way.style, way.crlf)
			res.cases.Add(1)
			out, _ := restore(r.protocol, r.v, body)
			if err := same(r.protocol, body, out, r.v); err != nil {
				res.fail("%s, %s: %v", r.name, way.name, err)
			}
			// The same texts as the recording gives, whatever the writing.
			a, _ := readStream(r.protocol, out)
			o, _ := restore(r.protocol, r.v, r.body)
			b, _ := readStream(r.protocol, o)
			for i := range b.blocks {
				if a == nil || len(a.blocks) != len(b.blocks) || a.blocks[i].text() != b.blocks[i].text() {
					res.fail("%s, %s: the writing changed a text", r.name, way.name)
					break
				}
			}
			// Written all in \uXXXX a stream is six times as long: those are cut at every byte up to 64 KiB.
			if way.style == styleASCII && len(body) > 64<<10 {
				continue
			}
			if !*quick || way.style == styleHTML && r.protocol == "messages" {
				jobs = append(jobs, job{r.name + ", " + way.name, r.protocol, r.v, body})
			}
		}
	}
	each(jobs, func(j job) { everyCut(res, j.name, j.protocol, j.v, j.body) })
	done()

	// 4. Every text of the recordings cut in two pieces at every character, in each protocol: a token split
	// at every place. Then one character a piece.
	res, done = start("4. every text cut in two at every character; one character a piece")
	type split struct {
		s        sample
		protocol string
	}
	var splits []split
	for _, s := range samples {
		for _, p := range protocols {
			splits = append(splits, split{s, p})
		}
	}
	each(splits, func(x split) {
		specs := []spec{{tool: x.s.tool}}
		at := runes(x.s.text)
		for _, p := range at {
			check(res, x.s.rec, x.protocol, script{specs: specs, steps: []step{{0, x.s.text[:p]}, {0, x.s.text[p:]}}, closed: true}, styleRaw, x.s.v)
			if x.protocol == "chat" {
				check(res, x.s.rec, x.protocol, script{specs: specs, steps: []step{{0, x.s.text[:p]}, {0, x.s.text[p:]}}, closed: true, together: true}, styleRaw, x.s.v)
			}
		}
		var steps []step
		for i := 0; i+1 < len(at); i++ {
			steps = append(steps, step{0, x.s.text[at[i]:at[i+1]]})
		}
		for _, style := range []int{styleRaw, styleHTML, styleASCII} {
			in := check(res, x.s.rec, x.protocol, script{specs: specs, steps: steps, closed: true}, style, x.s.v)
			if style == styleRaw && len(in) < 40_000 && !*quick {
				everyCut(res, x.s.rec+", one character a piece", x.protocol, x.s.v, in)
			}
		}
	})
	done()

	// 5. Every text ended at every character, as an answer that reaches its limit of tokens or loses its
	// connection: with the events that end a stream, and without them.
	res, done = start("5. every text ended at every character, closed and not")
	each(splits, func(x split) {
		specs := []spec{{tool: x.s.tool}}
		for _, p := range runes(x.s.text) {
			for _, closed := range []bool{true, false} {
				// In two pieces, so that the end is not in the piece that opens a token.
				half := runes(x.s.text[:p])
				mid := half[len(half)/2]
				check(res, x.s.rec, x.protocol, script{specs: specs, steps: []step{{0, x.s.text[:mid]}, {0, x.s.text[mid:p]}}, closed: closed}, styleRaw, x.s.v)
			}
		}
	})
	done()

	// 6. Texts that arrive together: up to four at once (two choices, text and two tool calls; four blocks; four
	// items), their pieces as recorded, in turns and in random orders.
	res, done = start("6. interleaved texts, pieces as recorded")
	var proseRecs, tools []recording
	for _, r := range recs {
		for _, b := range r.read.blocks {
			if b.kind == "tool_use" && len(b.pieces) > 1 {
				tools = append(tools, r)
				break
			}
		}
		for _, b := range r.read.blocks {
			if b.kind == "text" && len(b.pieces) > 1 {
				proseRecs = append(proseRecs, r)
				break
			}
		}
	}
	piecesOf := func(r recording, kind string) []string {
		for _, b := range r.read.blocks {
			if b.kind == kind && len(b.pieces) > 1 {
				return b.pieces
			}
		}
		return nil
	}
	type mix struct{ n int }
	var mixes []mix
	for n := range 400 {
		mixes = append(mixes, mix{n})
	}
	var cutJobs []job
	var mu sync.Mutex
	each(mixes, func(m mix) {
		rng := rand.New(rand.NewPCG(5, uint64(m.n)))
		a, b := proseRecs[rng.IntN(len(proseRecs))], proseRecs[rng.IntN(len(proseRecs))]
		c, d := tools[rng.IntN(len(tools))], tools[rng.IntN(len(tools))]
		// One table of values for the four texts: those of the first recording, which every text is read with.
		v := a.v
		lists := [][]string{piecesOf(a, "text"), piecesOf(c, "tool_use"), piecesOf(d, "tool_use"), piecesOf(b, "text")}
		specs := []spec{{}, {tool: true}, {tool: true}, {choice: 1}}
		var steps []step
		next := make([]int, len(lists))
		left := 0
		for _, l := range lists {
			left += len(l)
		}
		for turn := 0; left > 0; turn++ {
			i := turn % len(lists)
			if m.n%2 == 1 {
				i = rng.IntN(len(lists))
			}
			if next[i] == len(lists[i]) {
				continue
			}
			steps = append(steps, step{i, lists[i][next[i]]})
			next[i]++
			left--
		}
		for _, p := range protocols {
			for _, closed := range []bool{true, false} {
				in := check(res, a.name+"+"+c.name, p, script{specs: specs, steps: steps, closed: closed}, m.n%3, v)
				if m.n < 6 && closed && !*quick {
					mu.Lock()
					cutJobs = append(cutJobs, job{fmt.Sprintf("interleaved %d", m.n), p, v, in})
					mu.Unlock()
				}
			}
		}
	})
	each(cutJobs, func(j job) { everyCut(res, j.name, j.protocol, j.v, j.body) })
	done()

	// 7. Escapes inside the text itself, cut at every character: the brackets of a token written as \u003c and
	// \u003e in prose (a model that quotes JSON), and in the JSON of arguments.
	res, done = start("7. tokens written with escapes in the text, cut at every character")
	each(splits, func(x split) {
		text := strings.NewReplacer("<", `\u003c`, ">", `\u003E`).Replace(x.s.text)
		specs := []spec{{tool: x.s.tool}}
		for _, p := range runes(text) {
			check(res, x.s.rec, x.protocol, script{specs: specs, steps: []step{{0, text[:p]}, {0, text[p:]}}, closed: true}, styleRaw, x.s.v)
		}
	})
	done()

	// 8. Values that would break a document or be read again: a quote, a backslash, a new line, and a value that
	// is itself written as a token. Arguments must stay JSON; a text is restored once.
	res, done = start("8. values with quotes, new lines and the shape of a token")
	each(splits, func(x split) {
		v := values{}
		// The order of a map is not fixed: the values are given in the order of the keys.
		keys := make([]string, 0, len(x.s.v))
		for k := range x.s.v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			v[k] = []string{`Rosa "la Rossa" D'Angelo`, "via Roma 1\nscala B", `C:\dati\rossi`, "<NOME_1>", "<COGNOME_2> <TELEFONO_1>", "è 😀 <"}[i%6]
		}
		specs := []spec{{tool: x.s.tool}}
		for _, p := range runes(x.s.text) {
			check(res, x.s.rec, x.protocol, script{specs: specs, steps: []step{{0, x.s.text[:p]}, {0, x.s.text[p:]}}, closed: true}, styleRaw, v)
		}
	})
	done()

	// 9. Random texts in random pieces, without the events around them: what the pieces give is what the whole
	// gives. The texts are made of the characters and the parts of tokens, of escapes and of documents, so that
	// most of them are nearly a token. The two sides read a token with code written twice (match and the
	// expression).
	res, done = start("9. random texts in random pieces")
	v := values{"name_1": "Mario", "name_2": "Rossi", "phone_1": "333 1234567", "email_1": "m.rossi@example.com", "other:PLATE_1": `AB"123`}
	parts := []string{"<", "<", ">", ">", " ", " ", "_", ":", "NAME", "SURNAME", "NOME", "PERSON", "PERSONA", "PHONE", "EMAIL", "PLATE", "TEXT", "A", "Z", "AB", "a", "1", "2", "3", "0", "12", "123456", "1234567",
		"_1", "_2", "_0", ":NAME_1", " SURNAME_2", "<NAME_1>", "< NAME_1 >", "<PERSON_3:NAME_1 SURNAME_2>", "<PERSON_3>", "<PHONE_1>", "<PLATE_1>", "<NAME_9>",
		`\`, `\`, `\u003c`, `\u003e`, `\u003C`, `\u00`, `\u`, `\n`, `\"`, `\\`, `\ud83d\ude00`, `\ud83d`, `\ude00`, "u003c", "3c", `"`, `"`, "{", "}", "[", "]", ",", "è", "😀", "\n", "true", "null", `{"a":"`, `"}`, `":"`,
		"ABCDEFGHIJKLMNOP", "ABCDEFGHIJKLMNOPQ", "          "}
	var held atomic.Int64
	seeds := make([]int, workers*8)
	for i := range seeds {
		seeds[i] = i
	}
	per := *random / len(seeds)
	each(seeds, func(seed int) {
		rng := rand.New(rand.NewPCG(9, uint64(seed)))
		for range per {
			var b strings.Builder
			if rng.IntN(4) == 0 {
				b.WriteString([]string{"{", "[", ` {"k":"`, `["`}[rng.IntN(4)])
			}
			for n := rng.IntN(24); n > 0; n-- {
				b.WriteString(parts[rng.IntN(len(parts))])
			}
			text := b.String()
			if !utf8.ValidString(text) {
				continue
			}
			var wr, br report
			want := whole(text, v, &wr)
			blk := newBlock(v, &br)
			var got strings.Builder
			for rest := text; rest != ""; {
				n := 1 + rng.IntN(min(len(rest), 1+rng.IntN(9)))
				for n < len(rest) && !utf8.RuneStart(rest[n]) {
					n++
				}
				got.WriteString(blk.feed(rest[:n]))
				rest = rest[n:]
			}
			got.WriteString(blk.end())
			res.cases.Add(1)
			if got.String() != want {
				res.fail("random text %q: the pieces give %q, the whole %q", text, got.String(), want)
			}
			if wr != br {
				res.fail("random text %q: the pieces count %+v, the whole %+v", text, br, wr)
			}
			for h := int64(blk.prose.maxHeld); h > held.Load(); {
				held.Store(h)
			}
		}
	})
	done()

	// 10. How much of a text is held. Prose: the longest token is 120 bytes, each of which can be written as an
	// escape of six. A text of opening brackets, the worst for the reading: its time for a megabyte.
	res, done = start("10. what is held, and the time of the worst text")
	for _, r := range recs {
		for _, b := range r.read.blocks {
			if b.kind != "text" {
				continue
			}
			p := prose{v: r.v, r: &report{}}
			for _, piece := range b.pieces {
				p.feed(piece)
			}
			p.end()
			maxHeld = max(maxHeld, p.maxHeld)
			res.cases.Add(1)
		}
	}
	worst := map[string]time.Duration{}
	for name, text := range map[string]string{
		"brackets":      strings.Repeat("<", 1<<20),
		"open tokens":   strings.Repeat("<PERSON_1:NAME_1 NAME_2 NAME_3 NAME_4 NAME_5 NAME_6 NAME_7 NAME_8 ", 1<<14),
		"spaces":        strings.Repeat("<"+strings.Repeat(" ", 118), 1<<13),
		"escaped":       strings.Repeat(`\u003c\u004e\u0041\u004d\u0045\u005f\u0031`, 1<<14),
		"plain letters": strings.Repeat("abcdefgh ", 1<<17),
	} {
		for _, size := range []int{1, 7, 4096} {
			p := prose{v: v, r: &report{}}
			var got strings.Builder
			t := time.Now()
			for i := 0; i < len(text); i += size {
				got.WriteString(p.feed(text[i:min(len(text), i+size)]))
			}
			got.WriteString(p.end())
			took := time.Since(t)
			worst[name] = max(worst[name], took*time.Duration(1<<20)/time.Duration(len(text)))
			res.cases.Add(1)
			if want := whole(text, v, &report{}); got.String() != want {
				res.fail("the text of %s in pieces of %d is not the whole", name, size)
			}
			if p.maxHeld > 6*maxLen+12 {
				res.fail("the text of %s in pieces of %d held %d bytes", name, size, p.maxHeld)
			}
		}
	}
	done()

	total := 0
	for _, r := range recs {
		total += len(r.body)
	}
	fmt.Printf("%d recorded streams, %d bytes, %d events; %d texts and arguments, %d different; %d tokens in them, %d restored\n",
		len(recs), total, events, func() (n int) {
			for _, r := range recs {
				for _, b := range r.read.blocks {
					if b.kind == "text" || b.kind == "tool_use" {
						n++
					}
				}
			}
			return n
		}(), len(samples), tokens, restoredTokens)
	fmt.Printf("events of the recordings rewritten: %d of %d; events added to carry the end of a text: %d\n", changed, events, addedEvents)
	fmt.Printf("most bytes of prose held: %d on the recordings, %d on the random texts (bound: one token of %d bytes, each byte at most an escape of 6, and one escape)\n", maxHeld, held.Load(), maxLen)
	names := make([]string, 0, len(worst))
	for name := range worst {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Printf("slowest megabyte of %s: %s\n", name, worst[name].Round(time.Millisecond))
	}
	fmt.Println()
	failed := false
	for _, r := range results {
		verdict := "pass"
		if r.failed.Load() > 0 {
			verdict, failed = fmt.Sprintf("FAIL (%d)", r.failed.Load()), true
		}
		fmt.Printf("%-78s %9d cases %9d cuts  %-10s %s\n", r.name, r.cases.Load(), r.cuts.Load(), verdict, r.took.Round(time.Millisecond))
		if s := r.first.Load(); s != nil {
			fmt.Println("    first:", *s)
		}
	}
	if failed {
		os.Exit(1)
	}
}
