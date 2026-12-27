package psgateway

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Putting the values back into an answer that arrives in pieces (ADR 0105; design of sprint 16.4, "Restoring a
// text"). Prose is written as it comes, but for what can still become a token. A text that can still be a JSON
// document is held whole, so that a value with a quote or a new line is written as JSON.

const (
	// maxHeld bounds the documents that the texts of one call hold together, in bytes.
	maxHeld = 1 << 20
	// maxListed bounds the tokens left that a report names.
	maxListed = 16
	// maxTold bounds the distinct tokens left, near misses included, that are told apart. The model can write any
	// number of them, so past this one a new one is counted each time it is written and nothing of it is kept.
	maxTold = 256
	// maxRestored bounds the distinct tokens restored that are told apart. The model can write any number of them, with
	// persons of its own or other words together, so past this one a new one is counted each time it is written and only
	// its words are kept, which the call issued.
	maxRestored = 10_000
)

// errTooMuchHeld is the refusal to hold more of a document. It holds no text.
var errTooMuchHeld = errors.New("psgateway: the documents of the call are too large to hold")

// Report counts what one call protected and restored. A token counts once, however often the answer says it: one that is
// restored among the first maxRestored distinct ones, one that is left among the first maxTold. It holds tokens and never
// a value.
type Report struct {
	ValuesProtected     int
	Restored            int      // tokens in brackets
	Bare                int      // tokens without brackets
	Unknown, Incomplete int      // tokens left: with a word the call did not issue or altered, or naming nobody
	Held                int      // the most bytes of documents that were held at once
	NotRestored         []string // the first tokens left, as the answer wrote them
}

// Session is one protected call: the tokens it issued and what was restored of them. The texts of an answer share
// it; it is not for concurrent use.
type Session struct {
	issued map[scope.Ref]scope.Shown
	labels map[string]bool // those of the issued values of no reserved kind
	held   int             // bytes of documents held by all texts
	seen   map[string]bool // the tokens counted, by what they name, and the words of those restored past maxRestored
	left   int             // the distinct tokens left among them
	back   int             // the distinct tokens restored among them
	report Report

	state   string
	texts   []string           // of the request, protected; nil when the call is not protected
	said    map[scope.Ref]bool // the words that the request itself holds without brackets; nil until one is asked for
	written []string           // the tokens restored, written anew from what was read, for the audit row
	record  *record            // nil: nothing is to be written at the end
}

func newSession(issued map[scope.Ref]scope.Shown) *Session {
	s := &Session{issued: issued, labels: map[string]bool{}, seen: map[string]bool{}}
	for ref := range issued {
		if ref.Label != "" {
			s.labels[ref.Label] = true
		}
	}
	return s
}

// Report is what the call has protected and restored so far.
func (s *Session) Report() Report {
	r := s.report
	r.NotRestored = slices.Clone(r.NotRestored)
	return r
}

// NewText restores one text of the answer. echo marks a text of the request that the answer repeats: it is not
// counted, and a word without brackets in it is the caller's own.
func (s *Session) NewText(echo bool) *Text {
	return &Text{session: s, echo: echo}
}

// shownBare is shown for a token written without its brackets. A word that the request holds in that form is text of
// the caller, a placeholder or a name in a program, and the answer may be repeating it.
func (s *Session) shownBare(t token.Token) (scope.Shown, bool) {
	value, ok := s.shown(t)
	if !ok {
		return scope.Shown{}, false
	}
	if s.said == nil {
		s.said = map[scope.Ref]bool{}
		for _, text := range s.texts {
			s.say(text)
		}
	}
	return value, !s.said[scope.RefOf(t.Words[0])]
}

// say notes the words without brackets of a text of the request, read as an answer is.
func (s *Session) say(text string) {
	note := func(part string) {
		for _, span := range token.ScanBare(part, s.near) {
			for _, w := range span.Token.Words {
				s.said[scope.RefOf(w)] = true
			}
		}
	}
	view, err := jsontext.Decode(text, false)
	if err != nil {
		note(text)
		return
	}
	decoded := view.Text()
	if view.Plain() {
		note(decoded)
		return
	}
	for _, leaf := range view.Leaves() {
		note(decoded[leaf.Start:leaf.End])
	}
}

// barely reports whether text, the end of a piece, can still become a word that was issued.
func (s *Session) barely(text string) bool {
	if len(s.issued) == 0 {
		return false
	}
	if token.LabelLike(text) {
		return true
	}
	head, _, whole := strings.Cut(text, "_")
	for label := range s.labels {
		if label == head || !whole && strings.HasPrefix(label, head) {
			return true
		}
	}
	return false
}

// near reports whether a label makes a near miss of a token in this call.
func (s *Session) near(label string) bool {
	_, reserved := token.Reserved(label)
	return reserved || s.labels[label]
}

// shown is what is written in place of a token, when every word of it was issued.
func (s *Session) shown(t token.Token) (scope.Shown, bool) {
	var out scope.Shown
	for i, w := range t.Words {
		value, ok := s.issued[scope.RefOf(w)]
		if !ok {
			return scope.Shown{}, false
		}
		if i == 0 {
			out = value
		} else {
			out.Text += " " + value.Text
		}
	}
	out.AsNumber = out.AsNumber && t.Person == 0 && len(t.Words) == 1
	return out, len(t.Words) > 0
}

type outcome uint8

const (
	restored outcome = iota
	bare
	unknown
	incomplete
	altered // a near miss of a token; it counts with the unknown ones
)

// count counts a token the first time it is seen, however it is written: found is what was read of written. The
// audit is given the token written anew, never what the answer wrote, which the database may not take.
func (s *Session) count(found token.Token, written string, o outcome) {
	// What was left in one place and is restored in another counts for both.
	left := o == unknown || o == incomplete || o == altered
	key := []byte(fmt.Sprint(left, found.Person))
	for _, w := range found.Words {
		key = fmt.Append(key, " ", scope.RefOf(w))
	}
	if o == altered { // a near miss names nothing: it is told apart by what was written
		key = append(key, written...)
	}
	if s.seen[string(key)] {
		return
	}
	told, most := &s.back, maxRestored
	if left {
		told, most = &s.left, maxTold
	}
	kept := *told < most
	if kept {
		*told++
		s.seen[string(key)] = true
	}
	switch o {
	case restored, bare:
		if o == bare {
			s.report.Bare++
		} else {
			s.report.Restored++
		}
		if kept {
			s.written = append(s.written, found.String())
		} else {
			s.writeWords(found.Words)
		}
		return
	case unknown, altered:
		s.report.Unknown++
	case incomplete:
		s.report.Incomplete++
	}
	if len(s.report.NotRestored) < maxListed {
		s.report.NotRestored = append(s.report.NotRestored, strings.Clone(written)) // not to keep the text
	}
}

// writeWords gives the audit each word of a restored token as a token of its own, once.
func (s *Session) writeWords(words []token.Word) {
	for _, w := range words {
		if key := fmt.Sprint("word ", scope.RefOf(w)); !s.seen[key] {
			s.seen[key] = true
			s.written = append(s.written, token.Token{Words: []token.Word{w}}.String())
		}
	}
}

// What a text is, as far as it has come.
const (
	undecided = iota // nothing but space
	inDocument
	inProse
	failed
)

// Text restores one text that arrives in pieces.
type Text struct {
	session *Session
	echo    bool
	state   int
	held    []byte // of a document: all of it; of prose: what can still be a token, or half an escape
	miss    []byte // of prose: what was written from the last '<', while it can end as a near miss
	before  string // of prose: the end of what was written, to know whether a word goes on
	grammar jsonPrefix
}

// Feed returns what can be written now. It is an error to hold more of the documents of a call than 1 MiB; the
// text then gives nothing more.
func (t *Text) Feed(piece string) (string, error) {
	var space string
	switch t.state {
	case failed:
		return "", errTooMuchHeld
	case inProse:
		return t.prose(piece, false), nil
	case undecided:
		rest := strings.TrimLeftFunc(piece, unicode.IsSpace)
		space, piece = piece[:len(piece)-len(rest)], rest
		if piece == "" {
			return space, nil
		}
		if piece[0] != '{' && piece[0] != '[' {
			t.state = inProse
			return space + t.prose(piece, false), nil
		}
		t.state = inDocument
	}
	if !t.grammar.take(piece) {
		t.state = inProse
		t.session.held -= len(t.held)
		all := string(t.held) + piece
		t.held, t.grammar = nil, jsonPrefix{}
		return space + t.prose(all, false), nil
	}
	if t.session.held+len(piece) > maxHeld {
		t.session.held -= len(t.held)
		t.state, t.held, t.grammar = failed, nil, jsonPrefix{}
		return "", errTooMuchHeld
	}
	t.session.held += len(piece)
	t.session.report.Held = max(t.session.report.Held, t.session.held)
	t.held = append(t.held, piece...)
	return space, nil
}

// End returns what was held, restored.
func (t *Text) End() string {
	switch t.state {
	case inProse:
		return t.prose("", true)
	case inDocument:
		t.session.held -= len(t.held)
		text := string(t.held)
		t.state, t.held, t.grammar = inProse, nil, jsonPrefix{}
		return t.document(text)
	}
	return ""
}

// Whole restores a text that is there whole, as a whole answer or an event that says a text again holds it:
// nothing of it is held, so the bound of the held documents is not its own.
func (t *Text) Whole(text string) string {
	if rest := strings.TrimLeftFunc(text, unicode.IsSpace); rest != "" && (rest[0] == '{' || rest[0] == '[') {
		return t.document(text)
	}
	return t.prose(text, true)
}

// document restores a text that was held to its end.
func (t *Text) document(text string) string {
	view, err := jsontext.Decode(text, false)
	if err != nil || view.Plain() {
		return t.prose(text, true)
	}
	s := t.session
	type found struct {
		token   token.Token
		written string
		outcome outcome
	}
	var all []found
	var replacements []jsontext.Replacement
	decoded := view.Text()
	for _, leaf := range view.Leaves() {
		if leaf.Deep {
			continue
		}
		part := decoded[leaf.Start:leaf.End]
		replace := func(span token.Span, value scope.Shown, o outcome) {
			replacements = append(replacements, jsontext.Replacement{Start: leaf.Start + span.Start, End: leaf.Start + span.End,
				With: value.Text, AsNumber: value.AsNumber})
			all = append(all, found{span.Token, part[span.Start:span.End], o})
		}
		for _, span := range token.Scan(part, s.near) {
			if span.Near {
				if span.End-span.Start <= token.MaxLen {
					all = append(all, found{span.Token, part[span.Start:span.End], altered})
				}
				continue
			}
			if value, ok := s.shown(span.Token); ok {
				replace(span, value, restored)
			} else if len(span.Token.Words) == 0 {
				all = append(all, found{span.Token, part[span.Start:span.End], incomplete})
			} else {
				all = append(all, found{span.Token, part[span.Start:span.End], unknown})
			}
		}
		if !t.echo {
			for _, span := range token.ScanBare(part, s.near) {
				if value, ok := s.shownBare(span.Token); ok {
					replace(span, value, bare)
				}
			}
		}
	}
	out, err := view.Rewrite(replacements)
	if err != nil {
		// The document would not stay as it is with the values in it: it is written with its tokens.
		out = text
		for i := range all {
			if all[i].outcome == restored || all[i].outcome == bare {
				all[i].outcome = unknown
			}
		}
	}
	if !t.echo {
		for _, f := range all {
			s.count(f.token, f.written, f.outcome)
		}
	}
	return out
}

// prose restores the next piece of a text that is no document. The escapes of JSON written in the text are read
// once to find the tokens; what is not replaced is written as it came. With final nothing is held.
func (t *Text) prose(piece string, final bool) string {
	text := piece
	if len(t.held) > 0 {
		t.held = append(t.held, piece...)
		text = string(t.held)
		t.held = t.held[:0]
	}
	var out strings.Builder
	written, watched := 0, 0 // how far the text is copied to out, and searched for near misses
	// before is the end of what stands before i. What ends at escaped was an escape or a token, and stands for as.
	escaped, as := 0, t.before
	before := func(i int) string {
		switch {
		case i == escaped:
			return as
		case i < utf8.UTFMax && escaped == 0:
			return t.before + text[:i]
		}
		return text[max(escaped, i-utf8.UTFMax):i]
	}
	wrote := func(i int) { t.before = last(before(i)) }
	for i := 0; ; {
		next := nextStart(text, i)
		if next < 0 {
			break
		}
		i = next
		if c := text[i]; c >= 'A' && c <= 'Z' {
			end := i + 1
			for end < len(text) && inBare(text[end]) {
				end++
			}
			if t.echo || token.InWord(before(i)) {
				i = end
				continue
			}
			found, length, open := token.Bare(text[i:], final)
			half := false
			if after := i + length; length > 0 && after < len(text) && text[after] == '\\' {
				_, n := unit(text[after:])
				half = n == 0 && !final // the escape is read with what follows, whatever the word
				if n > 0 && token.InWord(meaning(text[after:after+n])) {
					i = end
					continue
				}
			}
			if open || half {
				if half || t.session.barely(text[i:]) {
					t.watch(text[watched:i])
					wrote(i)
					return t.hold(&out, text, written, i)
				}
				break
			}
			if length == 0 {
				i = end
				continue
			}
			t.watch(text[watched:i])
			watched = i
			// Between the brackets of a token that was altered it is a part of it, which is left whole.
			altered := len(t.miss) > 0 && token.NearStart(string(t.miss), t.session.near)
			if value, ok := t.session.shownBare(found); ok && !altered {
				t.session.count(found, text[i:i+length], bare)
				out.WriteString(text[written:i])
				out.WriteString(value.Text)
				written, watched = i+length, i+length
			}
			i += length
			continue
		}
		c, n := unit(text[i:])
		if n == 0 { // half an escape at the end
			if final {
				break
			}
			t.watch(text[watched:i])
			wrote(i)
			return t.hold(&out, text, written, i)
		}
		if c != '<' {
			escaped, as = i+n, meaning(text[i:i+n])
			i += n
			continue
		}
		t.watch(text[watched:i]) // first, so that what is left is listed in the order of the text
		watched = i
		length, open := t.tokenAt(text[i:], &out, text[written:i])
		if length > 0 {
			i += length
			written, watched = i, i
			escaped, as = i, ">"
			t.miss = t.miss[:0]
			continue
		}
		if open && !final {
			wrote(i)
			return t.hold(&out, text, written, i)
		}
		i += n
		escaped, as = i, "<"
	}
	t.watch(text[watched:])
	wrote(len(text))
	if final {
		t.miss = t.miss[:0]
	}
	if written == 0 && out.Len() == 0 {
		return text
	}
	out.WriteString(text[written:])
	return out.String()
}

// watch reads prose that is written and counts the near misses of a token in it. Nothing is held back for them:
// a copy, of the longest token at most, is kept from a '<' until its '>'. A longer one is not a near miss here.
func (t *Text) watch(written string) {
	if t.echo {
		return
	}
	for i := 0; i < len(written); {
		if len(t.miss) == 0 {
			next := nextSpecial(written, i)
			if next < 0 {
				return
			}
			i = next
		}
		c, n := unit(written[i:])
		if n == 0 { // a backslash that begins no escape, since what can still be one is held
			c, n = '\\', 1
		}
		switch {
		case c == '<':
			t.miss = append(t.miss[:0], c)
		case len(t.miss) == 0:
		case c == opaque: // kept as it is written
			t.miss = append(t.miss, written[i:i+n]...)
		default:
			t.miss = append(t.miss, c)
		}
		i += n
		switch {
		case len(t.miss) > token.MaxLen:
			t.miss = t.miss[:0]
		case c == '>' && len(t.miss) > 0:
			read := string(t.miss)
			if spans := token.Scan(read, t.session.near); len(spans) == 1 && spans[0].Near && spans[0].Start == 0 {
				t.session.count(spans[0].Token, read, altered)
			}
			t.miss = t.miss[:0]
		}
	}
}

// hold keeps what starts at from and returns what comes before it.
func (t *Text) hold(out *strings.Builder, text string, written, from int) string {
	t.held = append(t.held[:0], text[from:]...)
	if out.Len() == 0 {
		return text[written:from]
	}
	out.WriteString(text[written:from])
	return out.String()
}

// tokenAt looks for a token at the start of source, whose first character reads '<'. When there is one to
// replace, before and the value are written to out and the length of the token in source is returned; 0 else.
// open says that source ends inside what can still become a token.
func (t *Text) tokenAt(source string, out *strings.Builder, before string) (length int, open bool) {
	var window [token.MaxLen]byte
	size, at := 0, 0
	for size < len(window) {
		if at == len(source) {
			return 0, token.Viable(string(window[:size]))
		}
		c, n := unit(source[at:])
		if n == 0 {
			return 0, token.Viable(string(window[:size]))
		}
		if size > 0 && !inToken(c) {
			return 0, false
		}
		window[size] = c
		size++
		at += n
		if c == '>' {
			break
		}
	}
	if window[size-1] != '>' {
		return 0, false
	}
	read := string(window[:size])
	found, _, ok := token.At(read)
	if !ok {
		return 0, false
	}
	value, ok := t.session.shown(found)
	if !t.echo {
		switch {
		case ok:
			t.session.count(found, read, restored)
		case len(found.Words) == 0:
			t.session.count(found, read, incomplete)
		default:
			t.session.count(found, read, unknown)
		}
	}
	if !ok {
		return 0, false
	}
	out.WriteString(before)
	out.WriteString(value.Text)
	return at, false
}

// inToken reports whether a character can follow the '<' of a token.
func inToken(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == ' ' || c == ':' || c == '>'
}

// inBare reports whether a character goes on a word LABEL_n.
func inBare(c byte) bool { return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' }

// nextStart is the first place from from where a token, in brackets or not, or an escape can start: -1 when there is
// none.
func nextStart(s string, from int) int {
	for i := from; i < len(s); i++ {
		if c := s[i]; c == '<' || c == '\\' || c >= 'A' && c <= 'Z' {
			return i
		}
	}
	return -1
}

// nextSpecial is the first place from from that holds a '<' or a backslash, -1 when there is none.
func nextSpecial(s string, from int) int {
	if i := strings.IndexAny(s[from:], `<\`); i >= 0 {
		return from + i
	}
	return -1
}

// last is the end of s that holds its last character.
func last(s string) string { return strings.Clone(s[max(0, len(s)-utf8.UTFMax):]) }

// meaning is the character that an escape, as unit reads one, stands for: a space for one that is none of a word.
func meaning(escape string) string {
	if len(escape) != len(`\u0000`) {
		return " "
	}
	r, err := strconv.ParseUint(escape[2:], 16, 16)
	if err != nil {
		return " "
	}
	return string(rune(r))
}

// opaque stands for a character that is in no token.
const opaque = 0

// unit reads the character s starts with, an escape of JSON as what it stands for, as jsontext reads a text that
// is no document. n is its length in s, 0 when s ends inside what may be an escape.
func unit(s string) (c byte, n int) {
	if s[0] != '\\' {
		return s[0], 1
	}
	if len(s) < 2 {
		return opaque, 0
	}
	switch s[1] {
	case '"', '\\', '/':
		return s[1], 2
	case 'b', 'f', 'n', 'r', 't':
		return opaque, 2
	case 'u':
	default:
		return '\\', 1
	}
	r := rune(0)
	for i := 2; i < 6; i++ {
		if i == len(s) {
			return opaque, 0
		}
		d := hexValue(s[i])
		if d < 0 {
			return '\\', 1
		}
		r = r<<4 | rune(d)
	}
	if r >= utf8.RuneSelf || utf16.IsSurrogate(r) {
		return opaque, 6
	}
	return byte(r), 6
}

func hexValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
