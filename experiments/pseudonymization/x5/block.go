package main

// maxHeldDocument bounds what is held of a text that may be a document.
const maxHeldDocument = 1 << 20

// block restores one text of an answer as its pieces arrive: a block of a message, the content of a choice, the
// arguments of a tool call. While the text can still be a JSON document it is held whole, and restored as a
// document when it ends; from the byte that rules a document out it is restored as prose, piece by piece.
type block struct {
	v        values
	r        *report
	decided  bool // the text is prose
	held     []byte
	shape    prefix
	prose    prose
	overflow bool
}

func newBlock(v values, r *report) *block {
	return &block{v: v, r: r, prose: prose{v: v, r: r}}
}

func (b *block) feed(piece string) string {
	if b.decided {
		return b.prose.feed(piece)
	}
	for i := 0; i < len(piece); i++ {
		b.shape.byteIn(piece[i])
	}
	b.held = append(b.held, piece...)
	if len(b.held) > maxHeldDocument {
		b.overflow = true
	}
	if !b.shape.failed {
		return ""
	}
	b.decided = true
	held := string(b.held)
	b.held = nil
	return b.prose.feed(held)
}

func (b *block) end() string {
	if b.decided {
		return b.prose.end()
	}
	held := string(b.held)
	b.held = nil
	b.decided = true
	if isDocument(held) {
		return document(held, b.v, b.r, false)
	}
	return b.prose.feed(held) + b.prose.end()
}

// restoreText restores a text that is all there, with the code that restores a text in pieces.
func restoreText(s string, v values, r *report) string {
	b := newBlock(v, r)
	return b.feed(s) + b.end()
}

// clone gives a copy that shares nothing that changes.
func (b *block) clone() *block {
	c := *b
	c.held = append([]byte(nil), b.held...)
	c.shape.stack = append([]byte(nil), b.shape.stack...)
	return &c
}
