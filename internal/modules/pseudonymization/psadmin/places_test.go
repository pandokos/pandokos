package psadmin

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/test/personal"
)

// recognized is the direct API with the fake recognizer, whose catalogue was read unless held is false, over a
// store whose account has a policy of these kinds, none when kinds is nil.
func recognized(t *testing.T, held bool, kinds []canon.Kind) (*Server, *policied, *personal.Recognizer) {
	t.Helper()
	r := personal.NewRecognizer(t)
	_, address, _ := strings.Cut(r.Env()[0], "=")
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	client := recognizer.New(recognizer.Options{Transport: http.DefaultTransport, Address: u,
		RequestTimeout: 5 * time.Second, MaxRequestBytes: 1 << 20})
	if held {
		if _, err := client.Info(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	f := &policied{applied: psstore.Applied{Source: psstore.SourceNone}, changed: &scope.State{}}
	if kinds != nil {
		p := policy.Normalize(policy.Policy{Name: "main", Kinds: kinds})
		f.applied = psstore.Applied{Source: psstore.SourceDefault, ID: "id", Version: 1, Policy: &p}
	}
	s := New(Options{Logger: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), Store: f,
		Recognizer: psgateway.NewRecognizer(psgateway.RecognizerOptions{Client: client}),
		Catalogues: client, Upgraded: func(context.Context, int) (bool, error) { return true, nil },
		Record: func(context.Context, store.Tx, tenant.ID, audit.Event) error { return nil }})
	return s, f, r
}

func protecting(s *Server, language, country, text string) (*adminapi.ProtectResponse, error) {
	return s.ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant, Body: adminapi.ProtectRequest{
		Scope: "c", Language: language, Country: country, Texts: []adminapi.ProtectText{{Text: text}}}})
}

// T-2769: the language and the country of the request, else of the tenant, are asked, and the labels follow the
// language; the counts name the kinds.
func TestProtectLanguageAndCountry(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ language, country, pair, want string }{
		{"", "", "it-IT", "on <DATA_1>"},
		{"fr", "FR", "fr-FR", "on <DATE_1>"},
		{"de", "", "de-IT", "on <DATUM_1>"},
	} {
		s, f, r := recognized(t, true, []canon.Kind{"date"})
		f.applied.Language, f.applied.Country = "it", "IT"
		r.Value("date", "3 May 2001")
		out, err := protecting(s, x.language, x.country, "on 3 May 2001")
		if err != nil {
			t.Fatal(err)
		}
		asked := r.Asked()
		if out.Texts[0].Text != x.want || len(asked) != 1 || asked[0].Language+"-"+asked[0].Country != x.pair {
			t.Errorf("%s: %q, asked %+v", x.pair, out.Texts[0].Text, asked)
		}
		if len(out.Counts) != 1 || out.Counts[0].Kind != "date" || out.Counts[0].Created != 1 {
			t.Errorf("%s: counts %+v", x.pair, out.Counts)
		}
	}
}

// T-2769: a language or a country that the recognizer does not list is refused naming the member, and one that
// cannot be checked as a recognizer that is down.
func TestProtectUnlisted(t *testing.T) {
	t.Parallel()
	s, _, _ := recognized(t, true, nil)
	for member, given := range map[string][2]string{"language": {"xx", ""}, "country": {"", "XX"}} {
		_, err := protecting(s, given[0], given[1], "a text")
		refusedWith(t, member, err, 400, adminapi.ProblemCodeInvalidRequest)
		var re *adminapi.RequestError
		if !errors.As(err, &re) || !slices.ContainsFunc(re.Fields, func(f adminapi.FieldError) bool { return f.Field == member }) {
			t.Errorf("%s is not named: %v", member, err)
		}
	}
	s, _, r := recognized(t, false, nil)
	_, err := protecting(s, "it", "", "a text")
	refusedWith(t, "no catalogue", err, 503, adminapi.ProblemCodeRecognizerUnavailable)
	if n := len(r.Asked()); n != 0 {
		t.Errorf("%d questions", n)
	}
}

// T-2769: a policy that cannot be applied refuses the call, before anything is asked.
func TestProtectUnusablePolicy(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		held   bool
		kinds  []canon.Kind
		status int
		code   adminapi.ProblemCode
	}{
		"a kind of an earlier release": {true, []canon.Kind{canon.Name}, 409, adminapi.ProblemCodePolicyUnusable},
		"a national kind, no country":  {true, []canon.Kind{canon.TaxCode}, 409, adminapi.ProblemCodePolicyUnusable},
		"no catalogue":                 {false, []canon.Kind{canon.Email}, 503, adminapi.ProblemCodeRecognizerUnavailable},
	} {
		s, f, r := recognized(t, x.held, x.kinds)
		_, err := protecting(s, "", "", "a text")
		refusedWith(t, name, err, x.status, x.code)
		if n := len(r.Asked()); n != 0 || f.writes != 0 {
			t.Errorf("%s: %d questions, %d writes", name, n, f.writes)
		}
	}
}

// reading is a policied store whose reads see the scope that its writes are computed on.
type reading struct{ *policied }

func (f reading) Read(context.Context, tenant.ID, string) (*scope.State, psstore.Meta, error) {
	return f.changed, psstore.Meta{}, nil
}

func (f reading) TouchUsed(context.Context, tenant.ID, psstore.Meta, []scope.Ref) error { return nil }

// T-2769: with no policy the known values alone are replaced, and no kind is asked for.
func TestProtectWithNoPolicy(t *testing.T) {
	t.Parallel()
	s, f, r := recognized(t, true, nil)
	r.Value("email", "new@example.org")
	f.changed.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: canon.Email, Number: 7,
		Key: canon.Key(canon.Email, canon.Normalized, "ada@example.org"), Shown: "ada@example.org"}}})
	s.o.Store = reading{f}
	out, err := protecting(s, "", "", "ada@example.org new@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if out.Texts[0].Text != "<EMAIL_7> new@example.org" || len(r.Asked()) != 0 {
		t.Errorf("%q, asked %+v", out.Texts[0].Text, r.Asked())
	}
}

// T-2760: a word learnt in the call is replaced in every text of it, unless it is judged no name where it stands.
func TestProtectReplacesAWordLearntInTheCall(t *testing.T) {
	t.Parallel()
	for _, not := range []bool{false, true} {
		s, _, r := recognized(t, true, []canon.Kind{"person"})
		r.Person("Ms Zelda Quor", personal.Part{Text: "Ms", Role: "title"},
			personal.Part{Text: "Zelda", Role: "given"}, personal.Part{Text: "Quor", Role: "family"})
		want := "then <NAME_1> left"
		if not {
			r.NotAName("Zelda")
			want = "then Zelda left"
		}
		out, err := s.ProtectTexts(caller(), adminapi.ProtectTextsInput{Tenant: aTenant, Body: adminapi.ProtectRequest{
			Scope: "c", Language: "en", Texts: []adminapi.ProtectText{{Text: "Ms Zelda Quor"}, {Text: "then Zelda left"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if first, second := out.Texts[0].Text, out.Texts[1].Text; first != "Ms <NAME_1> <SURNAME_2>" || second != want {
			t.Errorf("no name %v: %q, %q", not, first, second)
		}
	}
}

// Texts that together pass what one request to the recognizer may hold are cut and asked in batches, as those of a
// model call are, and what was answered is not asked again.
func TestProtectLongTexts(t *testing.T) {
	t.Parallel()
	s, _, r := recognized(t, true, []canon.Kind{"email"})
	r.Value("email", "ada@example.org")
	var texts []adminapi.ProtectText
	for _, word := range []string{"alpha ", "bravo ", "delta "} {
		texts = append(texts, adminapi.ProtectText{Text: strings.Repeat(word, 1650) + "ada@example.org"})
	}
	request := adminapi.ProtectTextsInput{Tenant: aTenant, Body: adminapi.ProtectRequest{Scope: "c", Texts: texts}}
	out, err := s.ProtectTexts(caller(), request)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range out.Texts {
		if !strings.HasSuffix(x.Text, " <EMAIL_1>") {
			t.Errorf("text %d: the address is not replaced", i)
		}
	}
	asked := len(r.Asked())
	if _, err := s.ProtectTexts(caller(), request); err != nil || asked < 2 || len(r.Asked()) != asked {
		t.Errorf("%d questions, then %d: %v", asked, len(r.Asked()), err)
	}
}

// A language or a country of the tenant that the recognizer does not list is refused before it is asked.
func TestProtectTheTenantsPlaceUnlisted(t *testing.T) {
	t.Parallel()
	for name, place := range map[string][2]string{"language": {"zz", "IT"}, "country": {"it", "ZZ"}} {
		s, f, r := recognized(t, true, []canon.Kind{"email"})
		f.applied.Language, f.applied.Country = place[0], place[1]
		_, err := protecting(s, "", "", "a text")
		refusedWith(t, name, err, 409, adminapi.ProblemCodePolicyUnusable)
		if n := len(r.Asked()); n != 0 || f.writes != 0 {
			t.Errorf("%s: %d questions, %d writes", name, n, f.writes)
		}
		if _, err := protecting(s, "fr", "FR", "a text"); err != nil {
			t.Errorf("%s: a value of the request is refused: %v", name, err)
		}
	}
}

// applying is a reading store that keeps what a call writes, so that the next one knows it.
type applying struct{ reading }

func (f applying) Write(ctx context.Context, t tenant.ID, name string, meta psstore.Meta, create bool, plan psstore.Plan,
	audit psstore.Audit) (scope.Plan, psstore.Meta, error) {
	p, meta, err := f.reading.Write(ctx, t, name, meta, create, plan, audit)
	f.changed.Apply(p)
	return p, meta, err
}

// A protect made again asks nothing, although the first one learnt the words of a name.
func TestProtectMadeAgainAsksNothing(t *testing.T) {
	t.Parallel()
	s, f, r := recognized(t, true, []canon.Kind{"person"})
	s.o.Store = applying{reading{f}}
	r.Person("Zelda Quor", personal.Part{Text: "Zelda", Role: "given"}, personal.Part{Text: "Quor", Role: "family"})
	request := adminapi.ProtectTextsInput{Tenant: aTenant, Body: adminapi.ProtectRequest{Scope: "c",
		Texts: []adminapi.ProtectText{{Text: "Zelda Quor"}, {Text: "then Zelda left"}}}}
	if _, err := s.ProtectTexts(caller(), request); err != nil {
		t.Fatal(err)
	}
	before := len(r.Asked())
	if _, err := s.ProtectTexts(caller(), request); err != nil || len(r.Asked()) != before {
		t.Errorf("asked %+v, %v", r.Asked()[before:], err)
	}
}
