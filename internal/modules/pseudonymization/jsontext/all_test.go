package jsontext_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
)

func TestRewriteAll(t *testing.T) {
	var views []jsontext.View
	for _, s := range []string{"ab", `{"a":1,"b":2}`} {
		v, err := jsontext.Decode(s, true)
		if err != nil {
			t.Fatal(err)
		}
		views = append(views, v)
	}
	got, err := jsontext.RewriteAll(views[:1], [][]jsontext.Replacement{{{Start: 0, End: 1, With: "x"}}})
	if err != nil || !slices.Equal(got, []string{"xb"}) {
		t.Error(got, err)
	}
	// The second key takes the name of the first: the document would not be kept, and the error says which text.
	key := strings.Index(views[1].Text(), "b")
	_, err = jsontext.RewriteAll(views, [][]jsontext.Replacement{nil, {{Start: key, End: key + 1, With: "a"}}})
	var at *jsontext.TextError
	if !errors.As(err, &at) || at.Text != 1 || !errors.Is(err, jsontext.ErrNotPreserved) {
		t.Error(err)
	}
}
