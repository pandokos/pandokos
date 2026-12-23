//nolint:revive // Not written yet: these are the signatures the tests are written for.
package jsontext

import "errors"

// The errors of a view.
var (
	ErrTooDeep      = errors.New("jsontext: a document is too deep")
	ErrNotPreserved = errors.New("jsontext: the document would not stay as it is")
)

// Leaf is a leaf of a document, as offsets in the view.
type Leaf struct {
	Start, End int
	Key        bool
	Number     bool
	Level      int
	Deep       bool
}

// View is the decoded text of a source.
type View struct{}

// Replacement replaces a part of a view.
type Replacement struct {
	Start, End int
	With       string
	AsNumber   bool
}

// Decode decodes a text.
func Decode(text string, strict bool) (View, error) { return View{}, nil }

// Text is the decoded text.
func (v View) Text() string { return "" }

// Leaves are the leaves of a document.
func (v View) Leaves() []Leaf { return nil }

// Clip cuts a span at the edges of the leaves it touches.
func (v View) Clip(start, end int) [][2]int { return nil }

// Rewrite writes the source with the replacements.
func (v View) Rewrite(r []Replacement) (string, error) { return "", nil }
