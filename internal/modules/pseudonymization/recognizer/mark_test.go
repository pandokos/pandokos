package recognizer_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestAskMark is T-2788 as far as the request goes: each candidate says its mark; a similar one is sent only for a
// language the catalogue held says similar for; a question over a limit is refused whole.
func TestAskMark(t *testing.T) {
	ctx := context.Background()
	f := newStub(t)
	c, _, _ := client(t, f.URL)
	asked := func(language string, marks ...recognizer.Mark) recognizer.Question {
		q := recognizer.Question{Texts: []string{"Anna Anan"}, Language: language,
			Candidates: [][]recognizer.Candidate{nil}}
		for i, m := range marks {
			q.Candidates[0] = append(q.Candidates[0], recognizer.Candidate{Start: 5 * i, End: 5*i + 4, Mark: m})
		}
		return q
	}
	refused := func(name string, q recognizer.Question) {
		t.Helper()
		_, before := f.counts()
		_, err := c.Ask(ctx, q)
		var e *recognizer.Error
		if !errors.Is(err, recognizer.ErrRefused) || !errors.As(err, &e) || e.Class != "request" || e.Status != 0 {
			t.Errorf("%s: %v", name, err)
		}
		if _, after := f.counts(); after != before {
			t.Errorf("%s: sent", name)
		}
	}
	refused("no catalogue held", asked("it", recognizer.Similar))
	if _, err := c.Info(ctx); err != nil {
		t.Fatal(err)
	}
	refused("no language", asked("", recognizer.Similar))
	refused("a language without similar", asked("nl", recognizer.Known, recognizer.Similar))
	refused("a language not listed", asked("fr", recognizer.Similar))
	refused("a mark that is none", asked("it", recognizer.Similar+1))

	f.set(func(r *stub) { r.answer = replyOf(digestA, `{"findings":[],"verdicts":["name","misspelled"]}`) })
	if _, err := c.Ask(ctx, asked("it", recognizer.Known, recognizer.Similar)); err != nil {
		t.Fatal(err)
	}
	got, _ := sentMembers(t, f.received().Body)
	var want any
	_ = json.Unmarshal([]byte(`[[{"start":0,"end":4,"mark":"known"},{"start":5,"end":9,"mark":"similar"}]]`), &want)
	if !reflect.DeepEqual(got["candidates"], want) {
		t.Errorf("sent %v", got["candidates"])
	}

	f.set(func(r *stub) {
		r.status, r.answer = http.StatusRequestEntityTooLarge, errorBody("too_large")
	})
	_, before := f.counts()
	if _, err := c.Ask(ctx, asked("it", recognizer.Similar)); !errors.Is(err, recognizer.ErrTooLarge) {
		t.Errorf("over a limit: %v", err)
	}
	if _, after := f.counts(); after != before+1 {
		t.Errorf("over a limit: %d requests", after-before)
	}
}
