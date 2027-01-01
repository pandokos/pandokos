package psadmin

// What protect of the direct API answers for the words the recognizer judges.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/personal"
)

// held is a store whose scope holds what a test registered, and which records the audit of what is written.
type held struct {
	*policied
	state *scope.State
}

func (f held) Read(context.Context, tenant.ID, string) (*scope.State, psstore.Meta, error) {
	return f.state, psstore.Meta{}, nil
}

func (f held) Write(ctx context.Context, _ tenant.ID, _ string, meta psstore.Meta, _ bool, plan psstore.Plan,
	record psstore.Audit) (scope.Plan, psstore.Meta, error) {
	p, err := plan(f.state, meta)
	if err == nil && record != nil {
		err = record(ctx, nil, meta, p)
	}
	return p, meta, err
}

// T-2789, T-2798: the answer counts the known words judged no name, and lists the words judged written wrong with
// their tokens; the audit of each holds numbers alone.
func TestTheAnswerOfJudgedWords(t *testing.T) {
	s, f, r := recognized(t, true, nil)
	state := &scope.State{Options: scope.Options{SimilarWords: true}}
	plan, _, err := state.Register([]scope.Person{
		{ID: "a", Names: []scope.Name{{Text: "Rosa"}}},
		{ID: "b", Names: []scope.Name{{Family: "Barbieri"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	state.Apply(plan)
	var details []map[string]any
	s.o.Store = held{f, state}
	s.o.Record = func(_ context.Context, _ store.Tx, _ tenant.ID, e audit.Event) error {
		details = append(details, e.Detail)
		return nil
	}
	r.NotAName("rosa")
	r.Judge("", "Barbier", "similar", "misspelled")
	got, err := protecting(s, "it", "IT", "una rosa per Barbier")
	if err != nil {
		t.Fatal(err)
	}
	if got.Texts[0].Text != "una rosa per <COGNOME_4>" || got.OrdinaryLeft != 1 {
		t.Errorf("sent %q, %d left", got.Texts[0].Text, got.OrdinaryLeft)
	}
	if want := []adminapi.SimilarWord{{Given: "<NOME_5>", TakenFor: "<COGNOME_4>"}}; !slices.Equal(got.SimilarWords, want) {
		t.Errorf("similar words %+v", got.SimilarWords)
	}
	if !slices.Equal(r.Marked(), []personal.Marked{{Word: "rosa", Mark: "known"}, {Word: "Barbier", Mark: "similar"}}) {
		t.Errorf("asked %+v", r.Marked())
	}
	if len(details) != 1 || len(details[0]) != 3 || details[0]["word"] != 5 || details[0]["taken_for"] != 4 {
		t.Errorf("audit %v", details)
	}
	for _, d := range details {
		for _, v := range d {
			if s, ok := v.(string); ok && strings.Contains(s, "Barbier") {
				t.Error("a word in the audit")
			}
		}
	}
}

// Settings gives a tenant of no country.
func (f held) Settings(context.Context, tenant.ID) (psstore.Settings, error) {
	return psstore.Settings{}, nil
}

// The catalogue says in which of its languages similar words are judged.
func TestTheLanguagesOfSimilarWords(t *testing.T) {
	s, f, r := recognized(t, false, nil)
	s.o.Store = held{f, &scope.State{}}
	c := personal.DefaultCatalogue()
	c.Languages["fr"] = personal.CatalogLanguage{Roles: true}
	r.Catalogue(c)
	if _, err := s.o.Catalogues.(*recognizer.Client).Info(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetPseudonymizationKinds(caller(), adminapi.GetPseudonymizationKindsInput{Tenant: aTenant})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"de", "en", "es", "it"}; !slices.Equal(got.SimilarLanguages, want) || len(got.Languages) != 5 {
		t.Errorf("languages %v, similar %v", got.Languages, got.SimilarLanguages)
	}
}
