package family

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// TextKind says how a text of a body is read.
type TextKind uint8

// The kinds of a text.
const (
	Prose    TextKind = iota // words
	Document                 // the arguments of a tool, or an input written as an object: it stays valid JSON
)

// Text is one string of a body that is not structure. A tool input written as an object is one text too: its
// value is the object as written.
type Text struct {
	Value string // as the body holds it, JSON-decoded
	Kind  TextKind
	Role  string // of the message that holds it, "" where the body says none
	// NotExported says that the text is not copied out of the installation: reasoning, a file name, something of a
	// tool server or of a tool the provider runs, or a member the table does not know. It is protected as any other.
	NotExported bool

	start, end int  // where it is in the body
	object     bool // written as an object, not as a string
}

// TextRestorer puts the values back into one text that arrives in pieces.
type TextRestorer interface {
	// Feed returns what can be written now. It is an error to hold more than a call may hold.
	Feed(piece string) (string, error)
	// End returns what was held.
	End() string
}

// RequestTexts is what a request body holds that protection looks at.
type RequestTexts struct {
	Texts          []Text   // in the order of the body
	Unreadable     int      // parts that cannot be read, a value of the wrong type where a text is expected included
	KeptAtProvider bool     // the request points at text that the provider holds
	Reasoning      bool     // any reasoning block
	Searched       []string // never changed, searched: readable reasoning, and the digits of a whole number with no row
	Identifiers    []Identifier
	Fallbacks      bool // the request lets other models than the one it names answer
}

// Identifier is a value that names somebody and cannot be replaced, because a provider takes no
// token there: it is sent as it is, and searched. Member says where it was found, as the table writes it: it is
// never text of the caller.
type Identifier struct{ Member, Value string }

// ErrNotProtectable is wrapped by every error of Texts and WithTexts. A body that gives it must not be sent by a
// call that needs protection.
var ErrNotProtectable = errors.New("family: the body cannot be protected")

// unprotectable is an error with a reason from a closed list. It never holds a text.
type unprotectable string

func (e unprotectable) Error() string { return "family: the body cannot be protected: " + string(e) }
func (e unprotectable) Unwrap() error { return ErrNotProtectable }

type ruleKind uint8

const (
	ruleOpen        ruleKind = iota // no row: every string is text, every whole number is searched
	ruleWord                        // a word of a list, an identifier or an opaque value: a single value, kept
	ruleDefinition                  // a definition, kept whole and never read
	ruleText                        // a text is expected
	ruleTexts                       // a text or an array of texts
	ruleDocument                    // the arguments of a tool: a string or an object
	ruleObject                      // an object with rows for some of its members
	ruleList                        // an array
	ruleMap                         // an object whose keys the caller chooses
	ruleParts                       // a text, or parts or items told apart by their type
	ruleReasoning                   // a reasoning block
	ruleNumber                      // a number, kept; anything else there is as with no row
	ruleParticipant                 // the name in a message: an identifier, but in a message of a tool
)

// Rule is what a table says about the value at one path of a request body. A nil Rule is the path with no row:
// every string there and below is text, and every whole number is searched.
type Rule struct {
	kind       ruleKind
	member     string // of an identifier, as it is told to the caller
	members    Members
	elem       *Rule
	orWord     bool             // a definition that may also be a single word
	digitKeys  bool             // the keys of the map are numbers
	types      Types            // by the value of the member "type"
	untyped    func(Obj) string // the type of a part that names none
	unreadable bool             // the value cannot be read
	keptThere  bool             // the value points at text the provider holds
	otherModel bool             // the value names other models
	logprobs   bool             // pieces of an answer, which cannot be protected
	unexported bool             // no text here or below is copied out of the installation
	sealed     []string         // a reasoning block is closed to everybody when one of these members is not empty
	closed     Members          // the members of a closed reasoning block
	open       Members          // the members of a reasoning block that can be read
}

// NotExported marks a value whose texts, and those of all it holds, are protected and never copied out of the
// installation.
func NotExported(r *Rule) *Rule { c := rowOf(r); c.unexported = true; return &c }

// Members are the rows of an object, by name.
type Members map[string]*Rule

// Types are the rows of the parts or items of one place, by their type.
type Types map[string]*Rule

// Word is a value that is structure: a word of a list, an identifier, or a value only the provider reads.
func Word() *Rule { return &Rule{kind: ruleWord} }

// Number is a value that the provider reads as a number: it is structure. What is no number there is read as in a
// member without a row.
func Number() *Rule { return &Rule{kind: ruleNumber} }

// Open is a value read as in a member without a row, but for the rows that m gives when it is an object.
func Open(m Members) *Rule { return &Rule{kind: ruleOpen, members: m} }

// Definition is a value that is structure as a whole, with all it holds, and is never read. A string there is
// not one and cannot be read.
func Definition() *Rule { return &Rule{kind: ruleDefinition} }

// Choice is a definition that may also be written as one word.
func Choice() *Rule { return &Rule{kind: ruleDefinition, orWord: true} }

// Str is a place where a text is expected.
func Str() *Rule { return &Rule{kind: ruleText} }

// Strs is a place where a text or an array of texts is expected.
func Strs() *Rule { return &Rule{kind: ruleTexts} }

// Arguments is the arguments or the input of a tool.
func Arguments() *Rule { return &Rule{kind: ruleDocument} }

// ParticipantName is the member "name" of a message, told to the caller as member. In a message of the role
// "tool" or "function" it names a tool, which is structure; in any other it names a participant, and is
// searched.
func ParticipantName(member string) *Rule { return &Rule{kind: ruleParticipant, member: member} }

// Object is an object; a member without a row is text, or a whole number that is searched.
func Object(m Members) *Rule { return &Rule{kind: ruleObject, members: m} }

// List is an array of elem.
func List(elem *Rule) *Rule { return &Rule{kind: ruleList, elem: elem} }

// Map is an object whose keys are chosen by the caller and are structure; its values follow elem.
func Map(elem *Rule) *Rule { return &Rule{kind: ruleMap, elem: elem} }

// NumberMap is a Map whose keys must be numbers, and whose values are numbers.
func NumberMap() *Rule { return &Rule{kind: ruleMap, digitKeys: true} }

// Typed is a text, a part or an array of parts. A part of a type with no row cannot be read.
func Typed(t Types) *Rule { return &Rule{kind: ruleParts, types: t} }

// Items is Typed where a part may name no type: untyped says which one it is then.
func Items(t Types, untyped func(Obj) string) *Rule {
	return &Rule{kind: ruleParts, types: t, untyped: untyped}
}

// Unreadable marks a part that cannot be read. Its texts, if any, are still protected.
func Unreadable(m Members) *Rule { return &Rule{kind: ruleObject, members: m, unreadable: true} }

// Media is a value that cannot be read when it is there, and is never changed.
func Media() *Rule { return &Rule{kind: ruleWord, unreadable: true} }

// Held marks a value that points at text kept at the provider.
func Held(r *Rule) *Rule { c := rowOf(r); c.keptThere = true; return &c }

// OtherModels marks a value that lets other models answer.
func OtherModels(r *Rule) *Rule { c := rowOf(r); c.otherModel = true; return &c }

// AnswerPieces marks a list of the pieces of an earlier answer, which cannot be protected one by one.
func AnswerPieces() *Rule { return &Rule{logprobs: true} }

// Reasoning is a reasoning block. It is closed when one of the members of sealed is a string that is not empty:
// then the members of closed are kept and not looked at. Otherwise it is never changed, and the strings that
// open does not call structure are searched.
func Reasoning(sealed []string, closed, open Members) *Rule {
	return &Rule{kind: ruleReasoning, sealed: sealed, closed: closed, open: open}
}

func rowOf(r *Rule) Rule {
	if r == nil {
		return Rule{}
	}
	return *r
}

// Table is the closed table of one operation: the rows of its request body by path from the root.
type Table struct{ root *Rule }

// NewTable makes a table from the rows of the members of the body.
func NewTable(m Members) Table { return Table{root: Object(m)} }

// Read returns the texts of body. An error wraps ErrNotProtectable and holds no text.
func (t Table) Read(body []byte) (RequestTexts, error) {
	if t.root == nil {
		return RequestTexts{}, unprotectable("no_table")
	}
	if !utf8.Valid(body) {
		return RequestTexts{}, unprotectable("not_utf8")
	}
	// json.Valid bounds the nesting, as every reading of the body does.
	if !json.Valid(body) {
		return RequestTexts{}, unprotectable("not_json")
	}
	p := parser{body: body}
	root := p.value()
	w := walker{body: body}
	w.walk(&root, t.root)
	if w.err != nil {
		return RequestTexts{}, w.err
	}
	return w.out, nil
}

// Write returns a copy of body with each of its texts replaced by the element of protected of the same place.
// The brackets < and > are written as they are, and every byte outside a text that changed is kept.
func (t Table) Write(body []byte, protected []string) ([]byte, error) {
	read, err := t.Read(body)
	if err != nil {
		return nil, err
	}
	if len(protected) != len(read.Texts) {
		return nil, unprotectable("text_count")
	}
	out := make([]byte, 0, len(body))
	from := 0
	for i, x := range read.Texts {
		if protected[i] == x.Value {
			continue
		}
		ins := protected[i]
		if !x.object {
			ins = EncodeString(ins)
		} else if !json.Valid([]byte(ins)) || !strings.HasPrefix(ins, "{") {
			return nil, unprotectable("not_an_object")
		}
		out = append(append(out, body[from:x.start]...), ins...)
		from = x.end
	}
	return append(out, body[from:]...), nil
}

// Obj is an object of a body, as a table may ask about it.
type Obj struct{ n *node }

// Has reports whether the object has the member.
func (o Obj) Has(name string) bool { _, ok := o.n.member(name); return ok }

// Only reports whether every member of the object is one of names.
func (o Obj) Only(names ...string) bool {
	return !slices.ContainsFunc(o.n.members, func(m member) bool { return !slices.Contains(names, m.key) })
}

// The kinds of a JSON value.
const (
	jsonObject = '{'
	jsonArray  = '['
	jsonString = '"'
	jsonNumber = '0'
	jsonBool   = 't'
	jsonNull   = 'n'
)

type node struct {
	kind       byte
	start, end int
	str        string // of a string, decoded
	members    []member
	elems      []node
}

type member struct {
	key   string
	value node
}

func (n *node) member(name string) (*node, bool) {
	for i := range n.members {
		if n.members[i].key == name {
			return &n.members[i].value, true
		}
	}
	return nil, false
}

// parser reads a body that is known to be valid JSON, once, keeping where each value is.
type parser struct {
	body []byte
	at   int
}

func (p *parser) space() {
	for p.at < len(p.body) {
		switch p.body[p.at] {
		case ' ', '\t', '\n', '\r', ',', ':':
			p.at++
		default:
			return
		}
	}
}

func (p *parser) string() string {
	start := p.at
	plain := true
	for p.at++; p.body[p.at] != '"'; p.at++ {
		if p.body[p.at] == '\\' {
			plain = false
			p.at++
		}
	}
	p.at++
	if plain {
		return string(p.body[start+1 : p.at-1])
	}
	var s string
	_ = json.Unmarshal(p.body[start:p.at], &s) // cannot fail: the body is valid
	return s
}

func (p *parser) value() node {
	p.space()
	n := node{start: p.at}
	switch c := p.body[p.at]; c {
	case '{':
		n.kind = jsonObject
		p.at++
		for p.space(); p.body[p.at] != '}'; p.space() {
			key := p.string()
			n.members = append(n.members, member{key: key, value: p.value()})
		}
		p.at++
	case '[':
		n.kind = jsonArray
		p.at++
		for p.space(); p.body[p.at] != ']'; p.space() {
			n.elems = append(n.elems, p.value())
		}
		p.at++
	case '"':
		n.kind, n.str = jsonString, p.string()
	default:
		switch c {
		case 't', 'f':
			n.kind = jsonBool
		case 'n':
			n.kind = jsonNull
		default:
			n.kind = jsonNumber
		}
		for p.at < len(p.body) && !strings.ContainsRune(",]} \t\r\n", rune(p.body[p.at])) {
			p.at++
		}
	}
	n.end = p.at
	return n
}

type walker struct {
	body      []byte
	out       RequestTexts
	role      string
	searching bool // inside a reasoning block that can be read
	private   bool // inside a value whose texts are not exported
	err       error
}

func (w *walker) refuse(reason string) {
	if w.err == nil {
		w.err = unprotectable(reason)
	}
}

func (w *walker) text(n *node, kind TextKind) {
	value, object := n.str, n.kind == jsonObject
	if object {
		value = string(w.body[n.start:n.end])
	}
	switch {
	case value == "":
	case w.searching:
		w.out.Searched = append(w.out.Searched, value)
	default:
		w.out.Texts = append(w.out.Texts, Text{Value: value, Kind: kind, Role: w.role, NotExported: w.private,
			start: n.start, end: n.end, object: object})
	}
}

// unexpected is a value of a type its row does not allow: it cannot be read, and whatever strings it holds are
// still protected.
func (w *walker) unexpected(n *node) {
	w.out.Unreadable++
	// What it is is not known, so it is not exported.
	outer := w.private
	w.private = true
	w.walk(n, nil)
	w.private = outer
}

// keys checks the members of an object: a member given twice is read differently by different readers, and a
// name the table does not choose must look like the name of a member, so that no value and no other spelling of
// a name passes as one.
func (w *walker) keys(n *node, chosenByCaller, digits bool) bool {
	seen := make(map[string]bool, len(n.members))
	for _, m := range n.members {
		switch {
		case seen[m.key]:
			w.refuse("member_twice")
		case digits && strings.Trim(m.key, "0123456789") != "":
			w.refuse("member_name")
		case !chosenByCaller && !memberName(m.key):
			w.refuse("member_name")
		}
		seen[m.key] = true
	}
	return w.err == nil
}

func memberName(s string) bool {
	return len(s) >= 1 && len(s) <= 64 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789_") == ""
}

func (w *walker) walk(n *node, r *Rule) {
	if w.err != nil || n.kind == jsonNull {
		return
	}
	if r == nil {
		w.open(n)
		return
	}
	if r.unexported {
		outer := w.private
		w.private = true
		defer func() { w.private = outer }()
	}
	if r.keptThere {
		w.out.KeptAtProvider = true
	}
	if r.otherModel {
		w.out.Fallbacks = true
	}
	if r.unreadable {
		w.out.Unreadable++
	}
	if r.logprobs && (n.kind != jsonArray || len(n.elems) > 0) {
		w.out.Unreadable++
	}
	switch r.kind {
	case ruleOpen:
		if n.kind == jsonObject {
			w.object(n, r.members)
			return
		}
		w.open(n)
	case ruleWord:
		if n.kind == jsonObject || n.kind == jsonArray {
			w.unexpected(n)
		}
	case ruleDefinition:
		if n.kind == jsonString && !r.orWord {
			w.unexpected(n)
		}
	case ruleNumber:
		if n.kind != jsonNumber {
			outer := w.private
			w.private = true
			w.open(n)
			w.private = outer
		}
	case ruleParticipant:
		if n.kind != jsonString {
			w.unexpected(n)
			return
		}
		if w.role != "tool" && w.role != "function" && n.str != "" {
			w.out.Identifiers = append(w.out.Identifiers, Identifier{Member: r.member, Value: n.str})
		}
	case ruleText:
		if n.kind != jsonString {
			w.unexpected(n)
			return
		}
		w.text(n, Prose)
	case ruleTexts:
		switch n.kind {
		case jsonString:
			w.text(n, Prose)
		case jsonArray:
			for i := range n.elems {
				w.walk(&n.elems[i], Str())
				if n.elems[i].kind == jsonNull {
					w.out.Unreadable++
				}
			}
		default:
			w.unexpected(n)
		}
	case ruleDocument:
		if n.kind != jsonString && n.kind != jsonObject {
			w.unexpected(n)
			return
		}
		w.text(n, Document)
	case ruleObject:
		if n.kind != jsonObject {
			w.unexpected(n)
			return
		}
		w.object(n, r.members)
	case ruleList:
		if n.kind != jsonArray {
			w.unexpected(n)
			return
		}
		for i := range n.elems {
			w.walk(&n.elems[i], r.elem)
		}
	case ruleMap:
		if n.kind != jsonObject {
			w.unexpected(n)
			return
		}
		if !w.keys(n, true, r.digitKeys) {
			return
		}
		for i := range n.members {
			if r.digitKeys && n.members[i].value.kind == jsonNumber {
				continue
			}
			w.walk(&n.members[i].value, r.elem)
		}
	case ruleParts:
		switch n.kind {
		case jsonString:
			w.text(n, Prose)
		case jsonArray:
			for i := range n.elems {
				w.part(&n.elems[i], r)
			}
		case jsonObject:
			w.part(n, r)
		default:
			w.unexpected(n)
		}
	case ruleReasoning:
		w.reasoning(n, r)
	}
}

func (w *walker) open(n *node) {
	switch n.kind {
	case jsonString:
		w.text(n, Prose)
	case jsonNumber:
		// No token can stand in its place, so it is never a text. A number with a fraction is no identifier.
		if digits := wholeDigits(string(w.body[n.start:n.end])); digits != "" {
			w.out.Searched = append(w.out.Searched, digits)
		}
	case jsonArray:
		// An array of numbers where nothing is known of it may be a text already counted in tokens.
		if slices.ContainsFunc(n.elems, func(e node) bool { return e.kind == jsonNumber }) {
			w.out.Unreadable++
		}
		for i := range n.elems {
			w.walk(&n.elems[i], nil)
		}
	case jsonObject:
		w.object(n, nil)
	}
}

// maxZeros is how many zeros an exponent may add to the digits of a number that is searched.
const maxZeros = 64

// wholeDigits returns the digits of a JSON number that is whole, without its sign, however it is written:
// 3951234567, 3951234567.0 and 3.951234567e9 are the same. It returns "" for a number with a fraction, and for
// one that an exponent makes longer than any identifier.
func wholeDigits(number string) string {
	mantissa, exponent, _ := strings.Cut(strings.ToLower(strings.TrimPrefix(number, "-")), "e")
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return "0"
	}
	zeros := 0
	if exponent != "" {
		var err error
		if zeros, err = strconv.Atoi(exponent); err != nil {
			return ""
		}
	}
	zeros -= len(fraction)
	if zeros > maxZeros {
		return ""
	}
	for ; zeros < 0; zeros++ {
		var ok bool
		if digits, ok = strings.CutSuffix(digits, "0"); !ok {
			return ""
		}
	}
	return digits + strings.Repeat("0", zeros)
}

func (w *walker) object(n *node, rows Members) {
	if !w.keys(n, false, false) {
		return
	}
	outer := w.role
	if _, message := rows["role"]; message {
		if role, ok := n.member("role"); ok && role.kind == jsonString {
			w.role = role.str
		}
	}
	for i := range n.members {
		row, known := rows[n.members[i].key]
		// A member that the rows of an object do not know may hold anything: it is text and is not exported. With no
		// rows at all the object is of a value declared open, or already apart.
		outer := w.private
		w.private = outer || rows != nil && !known
		w.walk(&n.members[i].value, row)
		w.private = outer
	}
	w.role = outer
}

func (w *walker) part(n *node, r *Rule) {
	if n.kind != jsonObject {
		w.unexpected(n)
		return
	}
	name := ""
	t, named := n.member("type")
	switch {
	case named && t.kind == jsonString:
		name = t.str
	case (!named || t.kind == jsonNull) && r.untyped != nil:
		name = r.untyped(Obj{n})
	}
	row, ok := r.types[name]
	if !ok {
		w.out.Unreadable++
		row = NotExported(Object(Members{"type": Word()}))
	}
	// The row of a part is an object that keeps its type, or a reasoning block.
	w.walk(n, row)
}

func (w *walker) reasoning(n *node, r *Rule) {
	if n.kind != jsonObject {
		w.unexpected(n)
		return
	}
	w.out.Reasoning = true
	closed := slices.ContainsFunc(r.sealed, func(name string) bool {
		v, ok := n.member(name)
		return ok && v.kind == jsonString && v.str != ""
	})
	if closed {
		w.object(n, r.closed)
		return
	}
	w.searching = true
	w.object(n, r.open)
	w.searching = false
}
