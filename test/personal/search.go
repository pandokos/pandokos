package personal

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"html"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Depth is the most decodings, one on the result of another, that Readings makes.
const Depth = 5

// Reading is an output, or what one or more decodings of it give.
type Reading struct {
	// Path names the decodings, outermost first ("gzip>base64>backslash"); empty for the output itself.
	Path  string
	Bytes []byte
}

type decoder struct {
	name   string
	decode func([]byte) []byte // what it decodes, or nil when there is nothing to decode
}

var decoders = []decoder{
	{"backslash", lines(`\`, unbackslash)},
	{"percent", lines("%", func(l []byte) []byte { return unpercent(l, false) })},
	{"form", lines("+", func(l []byte) []byte { return unpercent(l, true) })},
	{"html", lines("&", func(l []byte) []byte { return []byte(html.UnescapeString(string(l))) })},
	// A quote doubled, as PostgreSQL writes a parameter in its log.
	{"sql", lines("''", func(l []byte) []byte { return bytes.ReplaceAll(l, []byte("''"), []byte("'")) })},
	{"base64", func(b []byte) []byte { return unbase64(b, '+', '/', base64.RawStdEncoding) }},
	{"base64url", func(b []byte) []byte { return unbase64(b, '-', '_', base64.RawURLEncoding) }},
	{"hex", unhex},
	{"gzip", gunzip},
}

// Readings gives data, then every decoding of it, and of each result, until nothing new comes or Depth is reached.
func Readings(data []byte) iter.Seq[Reading] {
	return func(yield func(Reading) bool) {
		// The smallest depth at which each result was seen: a result met again nearer the output is decoded again.
		seen := map[[32]byte]int{sha256.Sum256(data): 0}
		type item struct {
			Reading
			depth int
		}
		queue := []item{{Reading{Bytes: data}, 0}}
		for len(queue) > 0 {
			it := queue[0]
			queue = queue[1:]
			if !yield(it.Reading) {
				return
			}
			if it.depth == Depth {
				continue
			}
			for _, d := range decoders {
				out := d.decode(it.Bytes)
				if len(out) == 0 {
					continue
				}
				key := sha256.Sum256(out)
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = it.depth + 1
				path := d.name
				if it.Path != "" {
					path = it.Path + ">" + d.name
				}
				queue = append(queue, item{Reading{Path: path, Bytes: out}, it.depth + 1})
			}
		}
	}
}

// lines applies fn to each line that holds the trigger and gives the lines that it changed: a value that needs the
// decoding is inside one line, and the other lines are in the input already.
func lines(trigger string, fn func([]byte) []byte) func([]byte) []byte {
	return func(data []byte) []byte {
		t := []byte(trigger)
		var out []byte
		for rest := data; ; {
			at := bytes.Index(rest, t)
			if at < 0 {
				return out
			}
			start := bytes.LastIndexByte(rest[:at], '\n') + 1
			end := bytes.IndexByte(rest[at:], '\n')
			if end < 0 {
				end = len(rest)
			} else {
				end += at
			}
			line := rest[start:end]
			if decoded := fn(line); !bytes.Equal(decoded, line) {
				out = append(append(out, decoded...), '\n')
			}
			rest = rest[min(end+1, len(rest)):]
		}
	}
}

// unbackslash reads the escapes of JSON, of Go and of C: \n, \", \uXXXX, \UXXXXXXXX and \xXX.
func unbackslash(s []byte) []byte {
	number := func(at, n int) (rune, bool) {
		if at+n > len(s) {
			return 0, false
		}
		v, err := strconv.ParseUint(string(s[at:at+n]), 16, 32)
		if err != nil || v > unicode.MaxRune {
			return 0, false
		}
		return rune(v), true
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			out = append(out, s[i])
			continue
		}
		c := s[i+1]
		switch c {
		case '"', '\\', '/', '\'':
			out, i = append(out, c), i+1
		case 'b', 'f', 'n', 'r', 't':
			out, i = append(out, ' '), i+1
		case 'x':
			if b, err := hex.DecodeString(string(s[i+2 : min(i+4, len(s))])); err == nil && len(b) == 1 {
				out, i = append(out, b[0]), i+3
			} else {
				out = append(out, '\\')
			}
		case 'u', 'U':
			n := 4
			if c == 'U' {
				n = 8
			}
			r, ok := number(i+2, n)
			if !ok {
				out = append(out, '\\')
				continue
			}
			i += 1 + n
			if utf16.IsSurrogate(r) && i+2 < len(s) && s[i+1] == '\\' && s[i+2] == 'u' {
				if low, ok := number(i+3, 4); ok {
					r, i = utf16.DecodeRune(r, low), i+6
				}
			}
			out = utf8.AppendRune(out, r)
		default:
			out = append(out, '\\')
		}
	}
	return out
}

// unpercent reads %XX and, in a form, a plus sign as a space.
func unpercent(s []byte, form bool) []byte {
	out := make([]byte, 0, len(s))
	escaped := false
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if b, err := hex.DecodeString(string(s[i+1 : i+3])); err == nil {
				out, i, escaped = append(out, b[0]), i+2, true
				continue
			}
		}
		if form && s[i] == '+' {
			out, escaped = append(out, ' '), true
			continue
		}
		out = append(out, s[i])
	}
	if !escaped {
		return s
	}
	return out
}

// shortest is the shortest run that is read as base64 or hexadecimal.
const shortest = 8

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// unbase64 decodes every run of the alphabet that ends in the two characters, at each of the four offsets: a run can
// begin before what was encoded. A run goes on over the end of a line of 60 characters or more, as MIME wraps.
func unbase64(data []byte, a, b byte, enc *base64.Encoding) []byte {
	var in [256]bool
	for c := range 256 {
		in[c] = alnum(byte(c)) || byte(c) == a || byte(c) == b
	}
	out := make([]byte, 0, len(data))
	var run, buf []byte
	line := 0
	flush := func() {
		// The alphabet of URLs is read only where it differs from the other.
		if len(run) >= shortest && (a == '+' || bytes.IndexByte(run, a) >= 0 || bytes.IndexByte(run, b) >= 0) {
			for off := range 4 {
				s := run[off:]
				if len(s)%4 == 1 {
					s = s[:len(s)-1]
				}
				buf = slices.Grow(buf[:0], enc.DecodedLen(len(s)))[:enc.DecodedLen(len(s))]
				if n, err := enc.Decode(buf, s); err == nil {
					out = append(append(out, buf[:n]...), '\n')
				}
			}
		}
		run = run[:0]
	}
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case in[c]:
			run, line = append(run, c), line+1
		case (c == '\r' || c == '\n') && line >= 60:
			if c == '\n' {
				line = 0
			}
		default:
			flush()
			line = 0
		}
	}
	flush()
	return out
}

// unhex decodes every run of hexadecimal digits at both offsets.
func unhex(data []byte) []byte {
	digit := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	var out []byte
	for i := 0; i < len(data); {
		if !digit(data[i]) {
			i++
			continue
		}
		j := i
		for j < len(data) && digit(data[j]) {
			j++
		}
		if j-i >= shortest {
			for off := range 2 {
				s := data[i+off : j]
				s = s[:len(s)&^1]
				buf := make([]byte, len(s)/2)
				if _, err := hex.Decode(buf, s); err == nil {
					out = append(append(out, buf...), '\n')
				}
			}
		}
		i = j
	}
	return out
}

// largest bounds what one gzip stream is read to.
const largest = 1 << 30

// gunzip reads every gzip stream that starts anywhere in data; what a truncated one gives is kept.
func gunzip(data []byte) []byte {
	var out []byte
	for at := 0; ; at++ {
		i := bytes.Index(data[at:], []byte{0x1f, 0x8b, 0x08})
		if i < 0 {
			return out
		}
		at += i
		r, err := gzip.NewReader(bytes.NewReader(data[at:]))
		if err != nil {
			continue
		}
		r.Multistream(false)
		b, _ := io.ReadAll(io.LimitReader(r, largest))
		if len(b) > 0 {
			out = append(append(out, b...), '\n')
		}
	}
}

// bare reports the kinds whose needle is the digits and letters alone.
func bare(k Kind) bool { return k == Phone || k == IBAN || k == Card || k == TaxCode || k == VAT }

// Canonical is the form of a value of the kind that is searched: one normal form, one case and, for what is written
// in groups, the digits and letters alone.
func Canonical(k Kind, s string) string {
	b := fold([]byte(s))
	if bare(k) {
		b = lettersAndDigits(b)
	}
	return string(b)
}

// shortestWord is the shortest word of a name that is searched alone.
const shortestWord = 7

// Needles are what is searched for the value: its canonical form, which comes first; for a name, each of its words;
// for a telephone number with the prefix of its country, the number without it; for an address, the form without its
// punctuation and the form of its letters and digits alone, by which the product compares it.
func Needles(v Value) []string {
	out := []string{Canonical(v.Kind, v.Text)}
	switch v.Kind {
	case Phone:
		written := strings.TrimLeft(v.Text, "( ")
		if national, ok := strings.CutPrefix(strings.TrimPrefix(out[0], "00"), "39"); ok &&
			(strings.HasPrefix(written, "+") || strings.HasPrefix(written, "00")) {
			out = append(out, national)
		}
	case Address:
		key := strings.Join(strings.FieldsFunc(out[0], func(r rune) bool {
			return unicode.IsSpace(r) || r == ',' || r == '.' || r == ';'
		}), " ")
		if key != out[0] {
			out = append(out, key)
		}
		out = append(out, string(lettersAndDigits([]byte(out[0]))))
	}
	if v.Kind == Name || v.Kind == Unknown {
		for _, w := range strings.Fields(v.Text) {
			if utf8.RuneCountInString(w) >= shortestWord {
				out = append(out, Canonical(v.Kind, w))
			}
		}
	}
	return out
}

func fold(b []byte) []byte {
	if !slices.ContainsFunc(b, func(c byte) bool { return c >= utf8.RuneSelf }) {
		return bytes.ToLower(b)
	}
	return bytes.ToLower(norm.NFKC.Bytes(b))
}

// lettersAndDigits drops everything else but the ends of lines, which keep two lines apart.
func lettersAndDigits(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		c := b[i]
		if c < utf8.RuneSelf {
			if alnum(c) || c == '\n' {
				out = append(out, c)
			}
			i++
			continue
		}
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			out = append(out, b[i:i+n]...)
		}
		i += n
	}
	return out
}

// shortestNeedle is the fewest bytes that a value is searched by: fewer are in every output.
const shortestNeedle = 4

// Hit is a value found in an output.
type Hit struct {
	Value int    // the index of the value in the list searched for
	Path  string // the decodings that lead to it
}

// index finds many needles in one pass: the needles under the hash of their first four bytes.
type index struct {
	bit     [1 << 16]bool
	buckets map[uint16][]needle
}

type needle struct {
	text  []byte
	value int
}

func hash4(b []byte) uint16 { return uint16(binary.LittleEndian.Uint32(b) * 2654435761 >> 16) }

// add reports false for a needle of fewer than shortestNeedle bytes, which is in every output and is not added.
func (x *index) add(text string, value int) bool {
	if len(text) < shortestNeedle {
		return false
	}
	if x.buckets == nil {
		x.buckets = map[uint16][]needle{}
	}
	h := hash4([]byte(text))
	x.bit[h] = true
	x.buckets[h] = append(x.buckets[h], needle{[]byte(text), value})
	return true
}

func (x *index) find(b []byte, hit func(value int)) {
	if x.buckets == nil {
		return
	}
	for i := 0; i+4 <= len(b); i++ {
		h := hash4(b[i:])
		if !x.bit[h] {
			continue
		}
		for _, n := range x.buckets[h] {
			if bytes.HasPrefix(b[i:], n.text) {
				hit(n.value)
			}
		}
	}
}

// Piece is what an output is searched in at a time, which bounds the memory of the readings.
const Piece = 4 << 20

// overlap is what two pieces share when no end of a line is there to part them.
const overlap = 4 << 10

// pieces cuts data at ends of lines.
func pieces(data []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for len(data) > Piece {
			cut := bytes.LastIndexByte(data[:Piece], '\n') + 1
			from := cut
			if cut < Piece/2 {
				cut, from = Piece, Piece-overlap
			}
			if !yield(data[:cut]) {
				return
			}
			data = data[from:]
		}
		yield(data)
	}
}

// tooShort is the path of the hit of a value that cannot be searched: whoever expects no hit fails, and reads why.
const tooShort = "not searched: the value is too short to search, it is in every output"

// Search gives the values found in any reading of output, each once. A value that cannot be searched is a hit too.
func Search(output []byte, values []Value) []Hit {
	var whole, compact index
	seen := map[int]bool{}
	var hits []Hit
	for i, v := range values {
		to := &whole
		if bare(v.Kind) {
			to = &compact
		}
		for n, needle := range Needles(v) {
			// Only the first, the value itself, makes the value one that cannot be searched.
			if !to.add(needle, i) && n == 0 {
				seen[i] = true
				hits = append(hits, Hit{Value: i, Path: tooShort})
			}
		}
	}
	search := func(data []byte, prefix string) {
		for piece := range pieces(data) {
			for r := range Readings(piece) {
				note := func(value int) {
					if !seen[value] {
						seen[value] = true
						hits = append(hits, Hit{Value: value, Path: prefix + r.Path})
					}
				}
				folded := fold(r.Bytes)
				whole.find(folded, note)
				if compact.buckets != nil {
					compact.find(lettersAndDigits(folded), note)
				}
				if len(seen) == len(values) {
					return
				}
			}
		}
	}
	search(output, "")
	// A compressed stream can cross the end of a piece: the streams of a large output are read from the whole of it.
	if len(output) > Piece {
		search(gunzip(output), "gzip>")
	}
	return hits
}
