package detect_test

import (
	"context"
	"maps"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The stages of a call count what found each value first; only what was found by looking again for a value of the
// call itself, here a word learnt in it, counts as known.
func TestStagesOfACallThatIsSearchedAgain(t *testing.T) {
	r := ruled(t, []canon.Kind{"person", canon.Email})
	p := &detect.Pipeline{Recognizer: marking(person("Ms Zelda Quor", title("Ms"), given("Zelda"), family("Quor")),
		of("email", "ada@example.org"))}
	vs := views(t, "Ms Zelda Quor, ada@example.org", "then Zelda left")
	state := &scope.State{}
	spans, err := p.Recognize(context.Background(), "all", vs, detect.Request{Kinds: r.Kinds, Known: state.Known()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := detect.Protect(p, state, []scope.Text{{View: vs[0]}, {View: vs[1]}}, spans, scan(t, p, vs, r),
		state.Known())
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"recognizer": 3, "known": 1}; !maps.Equal(out.Report.Stages, want) {
		t.Errorf("stages %v, want %v", out.Report.Stages, want)
	}
}
