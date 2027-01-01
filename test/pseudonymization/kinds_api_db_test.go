package pseudonymization_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

// kindsWorld is a world whose recognizer is changed before the server is built; none configured with none.
func kindsWorld(t *testing.T, none bool, change func(*apitest.RecognizerCatalogue)) *world {
	t.Helper()
	d := newDB(t)
	var rec *fakeRecognizer
	if !none {
		rec = newRecognizer(t)
		if change != nil {
			change(rec.catalogue)
		}
	}
	s := newServer(t, d, rec)
	d.CompleteUpgrade(t)
	return worldOn(t, d, s)
}

func neverRead(c *apitest.RecognizerCatalogue) { c.Held = false }

type placedOut struct {
	Language *string `json:"language"`
	Country  *string `json:"country"`
}

func (w *world) place(t *testing.T) (language, country string) {
	t.Helper()
	r := w.send(t, http.MethodGet, "/settings", nil)
	var out placedOut
	r.JSON(t, &out)
	if out.Language != nil {
		language = *out.Language
	}
	if out.Country != nil {
		country = *out.Country
	}
	return language, country
}

// T-2766: the language and the country of a tenant.
func TestLanguageAndCountrySettings(t *testing.T) {
	t.Parallel()
	w := kindsWorld(t, false, nil)
	patch := func(w *world, body obj) *apitest.Response { return w.send(t, http.MethodPatch, "/settings", body) }
	if r := patch(w, obj{"language": "it", "country": "IT"}); r.Status != 200 {
		t.Fatalf("set: %d %q (fields %v)", r.Status, r.Problem(), fields(r))
	}
	if l, c := w.place(t); l != "it" || c != "IT" {
		t.Errorf("set %q %q", l, c)
	}
	// A member left out stays.
	patch(w, obj{"default_similar_words": false})
	if l, c := w.place(t); l != "it" || c != "IT" {
		t.Errorf("after another change %q %q", l, c)
	}
	if r := patch(w, obj{"country": nil}); r.Status != 200 {
		t.Errorf("clear: %d %q", r.Status, r.Problem())
	}
	if l, c := w.place(t); l != "it" || c != "" {
		t.Errorf("cleared %q %q", l, c)
	}
	for member, value := range map[string]string{"language": "pt", "country": "BR"} {
		r := patch(w, obj{member: value})
		refused(t, "not in the catalogue", r, 400, "invalid_request")
		if !slices.Equal(fields(r), []string{member}) {
			t.Errorf("%s: fields %v", member, fields(r))
		}
	}
	for member, value := range map[string]string{"language": "IT", "country": "it"} {
		refused(t, "the form", patch(w, obj{member: value}), 400, "invalid_request")
	}

	down := kindsWorld(t, false, neverRead)
	refused(t, "no catalogue", patch(down, obj{"language": "it"}), 503, "recognizer_unavailable")
	if r := patch(down, obj{"language": nil}); r.Status != 200 {
		t.Errorf("clear with no catalogue: %d %q", r.Status, r.Problem())
	}

	none := kindsWorld(t, true, nil)
	if r := patch(none, obj{"language": "pt", "country": "BR"}); r.Status != 200 {
		t.Errorf("the form alone: %d %q", r.Status, r.Problem())
	}
	refused(t, "the form with no recognizer", patch(none, obj{"country": "BRA"}), 400, "invalid_request")
}

// T-2767: a policy is checked against the recognizer when it is written, and says when read whether it can be used.
func TestPolicyKindsAgainstTheRecognizer(t *testing.T) {
	t.Parallel()
	put := func(w *world, name string, kinds ...string) *apitest.Response {
		return w.send(t, http.MethodPut, "/policies/"+name, obj{"default": false, "kinds": append([]string{}, kinds...)})
	}
	w := kindsWorld(t, false, func(c *apitest.RecognizerCatalogue) { delete(c.Value.Kinds, "vehicle") })
	r := put(w, "main", "email", "vehicle", "tax_code")
	refused(t, "not listed, and national with no country", r, 400, "invalid_request")
	if !slices.Equal(fields(r), []string{"kinds[1]", "kinds[2]"}) {
		t.Errorf("fields %v", fields(r))
	}
	r = w.send(t, http.MethodPut, "/policies/main", obj{})
	refused(t, "no kinds", r, 400, "invalid_request")
	if !slices.Equal(fields(r), []string{"kinds"}) {
		t.Errorf("fields %v", fields(r))
	}
	for _, old := range []string{"name", "iban"} {
		refused(t, "a kind that is not one", put(w, "main", old), 400, "invalid_request")
	}
	for _, gone := range []string{"ordinary_words", "labels"} {
		refused(t, gone, w.send(t, http.MethodPut, "/policies/main", obj{"kinds": []string{}, gone: "it"}), 400, "invalid_request")
	}
	w.send(t, http.MethodPatch, "/settings", obj{"country": "US"})
	// A national kind that the country does not have is accepted: there is nothing to find.
	got := w.putPolicy(t, "main", obj{"kinds": []string{"tax_code", "vat", "address"}})
	if !got.Usable || got.UnusableReason != "" {
		t.Errorf("usable %v %q", got.Usable, got.UnusableReason)
	}
	// The country goes: the stored policy cannot be used.
	w.send(t, http.MethodPatch, "/settings", obj{"country": nil})
	if got = w.policy(t, "main"); got.Usable || got.UnusableReason != "country_required" {
		t.Errorf("no country: usable %v %q", got.Usable, got.UnusableReason)
	}

	// A stored policy with a kind that the recognizer does not list.
	w.putPolicy(t, "old", obj{"kinds": []string{"email"}})
	if _, err := w.d.Super(t).Exec(ctxFor(t), `UPDATE pandokos.pseudonymization_policy SET kinds = '{vehicle}' WHERE name = 'old'`); err != nil {
		t.Fatal(err)
	}
	if got = w.policy(t, "old"); got.Usable || got.UnusableReason != "kind_unknown" || !slices.Equal(got.Kinds, []string{"vehicle"}) {
		t.Errorf("of a kind not listed: usable %v %q", got.Usable, got.UnusableReason)
	}
	if list := string(w.send(t, http.MethodGet, "/policies", nil).Body); !strings.Contains(list, `"unusable_reason":"kind_unknown"`) {
		t.Error("the list does not say why")
	}

	// Down after its catalogue was read: a policy is written and used as when it is up.
	stopped := kindsWorld(t, false, nil)
	stopped.rec.srv.Close()
	if got = stopped.putPolicy(t, "main", obj{"kinds": []string{"email"}}); !got.Usable || got.UnusableReason != "" {
		t.Errorf("down after a catalogue: usable %v %q", got.Usable, got.UnusableReason)
	}

	down := kindsWorld(t, false, neverRead)
	refused(t, "never read", put(down, "main", "email"), 503, "recognizer_unavailable")
	if got = down.putPolicy(t, "known", obj{"kinds": []string{}}); !got.Usable {
		t.Errorf("no kind: usable %v %q", got.Usable, got.UnusableReason)
	}

	none := kindsWorld(t, true, nil)
	refused(t, "no recognizer", put(none, "main", "email"), 409, "recognizer_not_configured")
	if got = none.putPolicy(t, "known", obj{"kinds": []string{}}); !got.Usable {
		t.Errorf("no kind: usable %v %q", got.Usable, got.UnusableReason)
	}
}

// T-2768: what the installation finds, and what this tenant can list.
func TestKindsOfTheInstallation(t *testing.T) {
	t.Parallel()
	type out struct {
		Recognizer string   `json:"recognizer"`
		Digest     string   `json:"digest"`
		Languages  []string `json:"languages"`
		Countries  []string `json:"countries"`
		Kinds      []struct {
			Kind, Level         string
			Measured, Countries []string
			Listable            bool
		} `json:"kinds"`
	}
	ask := func(w *world) (o out) {
		r := w.send(t, http.MethodGet, "/kinds", nil)
		if r.Status != 200 {
			t.Fatalf("%d %q", r.Status, r.Problem())
		}
		r.JSON(t, &o)
		return o
	}
	listable := func(o out) (names []string) {
		for _, k := range o.Kinds {
			if k.Listable {
				names = append(names, k.Kind)
			}
		}
		return names
	}
	w := kindsWorld(t, false, nil)
	o := ask(w)
	if o.Recognizer != "available" || o.Digest == "" || len(o.Languages) != 5 || len(o.Countries) != 5 || len(o.Kinds) != 19 {
		t.Errorf("%s, %d kinds", o.Recognizer, len(o.Kinds))
	}
	if !slices.IsSortedFunc(o.Kinds, func(a, b struct {
		Kind, Level         string
		Measured, Countries []string
		Listable            bool
	}) int {
		return strings.Compare(a.Kind, b.Kind)
	}) {
		t.Error("the kinds are not sorted")
	}
	if names := listable(o); len(names) != 17 || slices.Contains(names, "vat") {
		t.Errorf("with no country: %v", names)
	}
	w.send(t, http.MethodPatch, "/settings", obj{"country": "IT"})
	if names := listable(ask(w)); len(names) != 19 {
		t.Errorf("with a country: %v", names)
	}
	for state, w := range map[string]*world{"unavailable": kindsWorld(t, false, neverRead), "not_configured": kindsWorld(t, true, nil)} {
		o := ask(w)
		if o.Recognizer != state || o.Digest != "" || o.Languages == nil || len(o.Kinds) != 0 || o.Kinds == nil {
			t.Errorf("%s: %+v", state, o)
		}
	}
}

// T-2769, the request: a call of protect may say the language and the country of its texts.
func TestProtectTakesLanguageAndCountry(t *testing.T) {
	t.Parallel()
	w := kindsWorld(t, false, nil)
	body := obj{"scope": "contact-1", "texts": []obj{{"text": "nothing here"}}, "language": "it", "country": "IT"}
	w.must(t, "/protect", body, nil)
	for member, value := range map[string]string{"language": "ita", "country": "it"} {
		refused(t, member, w.post(t, "/protect", obj{"scope": "contact-1", "texts": []obj{{"text": "x"}}, member: value}), 400, "invalid_request")
	}
}
