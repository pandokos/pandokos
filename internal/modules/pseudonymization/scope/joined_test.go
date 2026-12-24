package scope_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Name words written in one pair of brackets without their person are restored when every one is shown, and left
// and reported otherwise. One that mixes a name word with another kind is a near miss.
func TestJoinedNameWords(t *testing.T) {
	shown := map[scope.Ref]scope.Shown{
		{Kind: canon.Name, Number: 5}: {Text: "Zelmira"}, {Kind: canon.Name, Number: 6}: {Text: "Quantobelli"},
	}
	const text = "a <NOME_5 COGNOME_6> b < NAME_5 SURNAME_6 > c <NAME_5 SURNAME_9> d <NAME_5 PHONE_2>"
	view, err := jsontext.Decode(text, false)
	if err != nil {
		t.Fatal(err)
	}
	views := []jsontext.View{view}
	near := token.NearOf(nil)

	repl, rep := scope.Restore(views, shown, near)
	if rep.Restored != 2 || !slices.Equal(rep.Unknown, []string{"<NAME_5 SURNAME_9>"}) ||
		!slices.Equal(rep.Near, []string{"<NAME_5 PHONE_2>"}) || len(rep.Incomplete) != 0 {
		t.Errorf("%d restored, %d unknown, %d near, %d incomplete", rep.Restored, len(rep.Unknown), len(rep.Near), len(rep.Incomplete))
	}
	out, err := jsontext.RewriteAll(views, repl)
	if err != nil {
		t.Fatal(err)
	}
	const want = "a Zelmira Quantobelli b Zelmira Quantobelli c <NAME_5 SURNAME_9> d <NAME_5 PHONE_2>"
	if out[0] != want {
		t.Errorf("restored %d bytes, %d wanted", len(out[0]), len(want))
	}
	words, left := scope.Tally(views, shown, near)
	if len(words) != 2 || left != 2 {
		t.Errorf("%d words and %d left, want 2 and 2", len(words), left)
	}
	if refs, _ := scope.Refs(views, near); len(refs) != 3 {
		t.Errorf("%d references, want 3", len(refs))
	}
}
