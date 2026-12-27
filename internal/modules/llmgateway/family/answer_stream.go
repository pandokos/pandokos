package family

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"
)

// MaxRestoredEventBytes bounds an event of a restored stream: an event can repeat a whole answer.
const MaxRestoredEventBytes = 16 << 20

// EventFraming cuts a stream into its events. This package imports no other, so a family gives it.
type EventFraming interface {
	// Split calls each for every event that p completes. It returns the bytes held when one passed the bound.
	Split(p []byte, each func(ev []byte)) (overflow []byte)
	// Take returns the bytes held and forgets them.
	Take() []byte
	// Data returns the data of an event.
	Data(ev []byte) []byte
	// Copy returns a framing in the same state that shares nothing that changes.
	Copy() EventFraming
}

var errEventTooLarge = errors.New("family: an event of the answer is too large to restore")

// StreamRestorer reads the usage of a stream and writes it with the values put back.
type StreamRestorer interface {
	StreamReader
	// Report gives what tells the tokens that were left in the answer. It is asked when the event that says
	// them to the caller is written.
	Report(left func() []string)
	// Err is why the stream cannot be restored further; nil while it can. After it nothing more is written.
	Err() error
	// Sequence is the number that an event written after those of the restorer takes, in a protocol that
	// numbers them.
	Sequence() int
}

// StreamEvent is one event of a stream.
type StreamEvent struct {
	Raw  []byte
	Data []byte    // its data, nil when there is none
	Root JSONValue // of Data, when it is a JSON object; else the zero value
}

// AnswerProtocol writes the events of one wire protocol with their texts restored.
type AnswerProtocol interface {
	// Event writes to the stream what takes the place of one event.
	Event(s *AnswerStream, e StreamEvent)
	// End writes what is still held when the stream stops without its last events.
	End(s *AnswerStream)
	// Clone returns a protocol in the same state that shares nothing that changes.
	Clone() AnswerProtocol
}

// openText is a text whose end has not come.
type openText struct {
	restorer TextRestorer
	form     any // what the protocol needs to write an event of this text; never changed
}

// AnswerStream is the StreamRestorer of every protocol: it cuts the events and holds the open texts.
type AnswerStream struct {
	NewText  func(kind TextKind, echo bool) TextRestorer
	usage    StreamReader
	protocol AnswerProtocol
	framing  EventFraming
	texts    map[string]openText
	order    []string // the keys of texts, as they were opened
	out      []byte
	eol      string
	added    int // events written that the provider did not send
	sequence int
	left     func() []string
	err      error
}

// NewAnswerStream returns the restorer of a protocol, which reads the usage with usage. framing is bound to
// MaxRestoredEventBytes.
func NewAnswerStream(protocol AnswerProtocol, framing EventFraming,
	newText func(kind TextKind, echo bool) TextRestorer, usage StreamReader) *AnswerStream {
	return &AnswerStream{NewText: newText, usage: usage, protocol: protocol, framing: framing,
		texts: map[string]openText{}, eol: "\n"}
}

// Filter takes the next bytes of the provider and returns what to write; valid until the next call.
func (s *AnswerStream) Filter(p []byte) []byte {
	read := s.usage.Filter(p)
	s.out = s.out[:0]
	s.split(read)
	return s.out
}

// Flush returns what is still to write when the stream has ended.
func (s *AnswerStream) Flush() []byte {
	read := s.usage.Flush()
	s.out = s.out[:0]
	s.split(read)
	cut := s.framing.Take()
	if s.err != nil {
		return s.out
	}
	mark := len(s.out)
	s.protocol.End(s)
	if s.err != nil {
		return s.out[:mark]
	}
	return append(s.out, cut...) // an event that never ended, as it came
}

func (s *AnswerStream) split(p []byte) {
	if s.err != nil {
		return
	}
	overflow := s.framing.Split(p, func(raw []byte) {
		if s.err != nil {
			return
		}
		mark := len(s.out)
		s.protocol.Event(s, s.parse(raw))
		if s.err != nil {
			s.out = s.out[:mark]
		}
	})
	if overflow != nil && s.err == nil {
		s.err = errEventTooLarge
	}
}

func (s *AnswerStream) parse(raw []byte) StreamEvent {
	e := StreamEvent{Raw: raw, Data: s.framing.Data(raw)}
	s.eol = "\n"
	if bytes.HasSuffix(raw, []byte("\r\n")) {
		s.eol = "\r\n"
	}
	if t := bytes.TrimLeft(e.Data, " \t\r\n"); len(t) > 0 && t[0] == '{' {
		e.Root, _ = ReadJSON(e.Data)
	}
	return e
}

// Usage returns the usage read from the provider's bytes.
func (s *AnswerStream) Usage() (Usage, Parts) { return s.usage.Usage() }

// Failed reports that the usage reader gave up.
func (s *AnswerStream) Failed() bool { return s.usage.Failed() }

// Deltas counts the content events of the provider.
func (s *AnswerStream) Deltas() int64 { return s.usage.Deltas() }

// Text counts the bytes of their text, as the provider sent it.
func (s *AnswerStream) Text() int64 { return s.usage.Text() }

// Report implements StreamRestorer.
func (s *AnswerStream) Report(left func() []string) { s.left = left }

// Err implements StreamRestorer.
func (s *AnswerStream) Err() error { return s.err }

// Sequence implements StreamRestorer.
func (s *AnswerStream) Sequence() int { return s.sequence }

// Clone returns a restorer in the same state, for tests that cut a stream at every byte. A text restorer that
// cannot be copied is shared.
func (s *AnswerStream) Clone() StreamRestorer {
	c := *s
	if u, ok := s.usage.(interface{ CloneReader() StreamReader }); ok {
		c.usage = u.CloneReader()
	}
	c.protocol = s.protocol.Clone()
	c.framing = s.framing.Copy()
	c.texts = maps.Clone(s.texts)
	for key, t := range c.texts {
		if r, ok := t.restorer.(interface{ CloneText() TextRestorer }); ok {
			t.restorer = r.CloneText()
			c.texts[key] = t
		}
	}
	c.order = slices.Clone(s.order)
	c.out = nil
	return &c
}

// Piece takes the next piece of the text key, which it opens if it is not, and returns what can be written.
// form is kept, for the event that the end of the text may need.
func (s *AnswerStream) Piece(key string, kind TextKind, piece string, form any) string {
	if s.err != nil {
		return ""
	}
	t, ok := s.texts[key]
	if !ok {
		t.restorer = s.NewText(kind, false)
		s.order = append(s.order, key)
	}
	t.form = form
	s.texts[key] = t
	out, err := t.restorer.Feed(piece)
	if err != nil {
		s.err = err
		return ""
	}
	return out
}

// Close ends the text key and returns what was held of it, with the form of its last piece.
func (s *AnswerStream) Close(key string) (tail string, form any) {
	t, ok := s.texts[key]
	if !ok {
		return "", nil
	}
	delete(s.texts, key)
	s.order = slices.DeleteFunc(s.order, func(k string) bool { return k == key })
	return t.restorer.End(), t.form
}

// Open returns the keys of the open texts that start with prefix, in the order in which they were opened.
func (s *AnswerStream) Open(prefix string) (keys []string) {
	for _, k := range s.order {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	return keys
}

// Keep writes an event as it came.
func (s *AnswerStream) Keep(e StreamEvent) { s.out = append(s.out, e.Raw...) }

// Rewrite writes an event with the edits made in its data.
func (s *AnswerStream) Rewrite(e StreamEvent, edits []Edit) {
	if len(edits) == 0 {
		s.Keep(e)
		return
	}
	data := ApplyEdits(e.Data, edits)
	// The data takes the place of the lines that held it.
	written := false
	for rest := e.Raw; len(rest) > 0; {
		line := rest
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			line = rest[:i+1]
		}
		rest = rest[len(line):]
		if !bytes.HasPrefix(line, []byte("data:")) {
			s.out = append(s.out, line...)
		} else if !written {
			s.data(data)
			written = true
		}
	}
}

func (s *AnswerStream) data(data []byte) {
	for more := true; more; {
		var line []byte
		line, data, more = bytes.Cut(data, []byte("\n"))
		s.out = append(append(append(s.out, "data: "...), line...), s.eol...)
	}
}

// Add writes an event the provider did not send. name is "" for an event with no name.
func (s *AnswerStream) Add(name string, data []byte) {
	if name != "" {
		s.out = append(append(append(s.out, "event: "...), name...), s.eol...)
	}
	s.data(data)
	s.out = append(s.out, s.eol...)
	s.added++
}

// Added counts the events that Add wrote.
func (s *AnswerStream) Added() int { return s.added }

// Number notes the number of the last event written. An event that is not written has none.
func (s *AnswerStream) Number(n int) {
	if s.err == nil {
		s.sequence = n + 1
	}
}

// Whole returns the edits that restore every text of v, a value of the data of the event e.
func (s *AnswerStream) Whole(e StreamEvent, v JSONValue, echo, echoes bool) []Edit {
	if s.err != nil {
		return nil
	}
	w := AnswerWalk{NewText: s.NewText, Echoes: echoes}
	edits, err := w.Restore(e.Data, v, echo)
	if err != nil {
		s.err = err
	}
	return edits
}

// Member is the member of an event that names the tokens left in the answer, "" when none was left.
func (s *AnswerStream) Member() string {
	if s.left == nil {
		return ""
	}
	left := s.left()
	if len(left) == 0 {
		return ""
	}
	quoted := make([]string, len(left))
	for i, token := range left {
		quoted[i] = EncodeString(token)
	}
	return `"pandokos":{"tokens_not_restored":[` + strings.Join(quoted, ",") + `]}`
}

// AddMember is the edit that writes member at the end of the object root.
func AddMember(root JSONValue, member string) Edit {
	if len(root.Fields) > 0 {
		member = "," + member
	}
	return Edit{root.End - 1, root.End - 1, member}
}
