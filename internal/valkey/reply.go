package valkey

// Kind is the type of a Reply.
type Kind int

// The kinds of a Reply.
const (
	KindNil Kind = iota
	KindInt
	KindString
	KindArray
)

// Reply is what the server answered: a tree of integers, strings and arrays, copied out of the
// library's type so that nothing of the library leaves this package.
type Reply struct {
	Kind  Kind
	Int   int64
	Str   string
	Array []Reply
}
