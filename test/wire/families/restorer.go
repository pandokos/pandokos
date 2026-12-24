package families

import (
	"errors"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/wire"
)

// Restorers makes the text restorers of one call and remembers how each was asked for. It stands in for the
// module in the tests of the families.
type Restorers struct {
	Values map[string]string
	Asked  []Asked
}

// Asked is how one restorer was made.
type Asked struct {
	Kind family.TextKind
	Echo bool
}

// New is the function a family is given.
func (r *Restorers) New(kind family.TextKind, echo bool) family.TextRestorer {
	r.Asked = append(r.Asked, Asked{Kind: kind, Echo: echo})
	return &text{values: r.Values, document: kind == family.Document}
}

type text struct {
	values   map[string]string
	document bool
	held     string
}

// Feed holds a document whole, and of prose only what can still be the start of a token.
func (t *text) Feed(piece string) (string, error) {
	t.held += piece
	if s := strings.TrimSpace(t.held); t.document || (s != "" && (s[0] == '{' || s[0] == '[')) {
		return "", nil
	}
	cut := len(t.held)
	if i := strings.LastIndexByte(t.held, '<'); i >= 0 && !strings.ContainsRune(t.held[i:], '>') && len(t.held)-i < 120 {
		cut = i
	}
	out := wire.Prose(t.held[:cut], t.values)
	t.held = t.held[cut:]
	return out, nil
}

// End gives what was held.
func (t *text) End() string {
	out := wire.Whole(t.held, t.values)
	t.held = ""
	return out
}

// CloneText copies the state of a restorer, for the test that cuts a stream at every byte.
func (t *text) CloneText() family.TextRestorer {
	c := *t
	return &c
}

// Failing refuses to hold more than Limit bytes, as the module does with a document over its bound.
type Failing struct{ Limit, n int }

// ErrTooMuch is what Failing answers over its limit.
var ErrTooMuch = errors.New("families: too much held")

// Feed implements family.TextRestorer.
func (f *Failing) Feed(piece string) (string, error) {
	if f.n += len(piece); f.n > f.Limit {
		return "", ErrTooMuch
	}
	return "", nil
}

// End implements family.TextRestorer.
func (f *Failing) End() string { return "" }
