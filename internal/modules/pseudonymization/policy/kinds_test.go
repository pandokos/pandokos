package policy_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// contractKinds are the nineteen kinds of the recognizer's contract, sorted.
var contractKinds = []canon.Kind{"account", "address", "bank_account", "card", "coordinates", "date", "email",
	"id_code", "identity_document", "network_address", "organization", "person", "phone", "place", "secret", "tax_code",
	"url", "vat", "vehicle"}

func withKinds(kinds ...canon.Kind) policy.Policy {
	return policy.Policy{Name: "main", Kinds: append([]canon.Kind{}, kinds...)}
}

// TestKindsOfAPolicy is T-2753: a policy lists its kinds, by the names of the contract and each once.
func TestKindsOfAPolicy(t *testing.T) {
	if got := faults(policy.Policy{Name: "main"}); !slices.Equal(got, []string{"kinds: is required"}) {
		t.Errorf("a policy with no list of kinds: %q", got)
	}
	if p := policy.Normalize(policy.Policy{Name: "main"}); p.Kinds != nil {
		t.Errorf("a list left out became %v", p.Kinds)
	}
	for name, p := range map[string]policy.Policy{
		"an empty list":        withKinds(),
		"every kind":           withKinds(contractKinds...),
		"an address by itself": withKinds("address"),
	} {
		if got := faults(p); got != nil {
			t.Errorf("%s: %q", name, got)
		}
	}
	all := "kinds: is not one of account, address, bank_account, card, coordinates, date, email, id_code, " +
		"identity_document, network_address, organization, person, phone, place, secret, tax_code, url, vat, vehicle"
	for _, unknown := range []canon.Kind{"name", "iban", "text", "other", "Person", "nothing", ""} {
		if got := faults(withKinds("email", unknown)); !slices.Equal(got, []string{all}) {
			t.Errorf("the kind %q: %q", unknown, got)
		}
	}
	if got := faults(withKinds("phone", "email", "phone")); !slices.Equal(got, []string{"kinds: holds a kind twice"}) {
		t.Errorf("a kind twice: %q", got)
	}
	if got := policy.Normalize(withKinds("phone", "address", "email")).Kinds; !slices.Equal(got, []canon.Kind{"address", "email", "phone"}) {
		t.Errorf("stored as %v", got)
	}
}

// TestReservedLabelsAreRefused is T-2753: no custom label of a policy is one of the words of the kinds.
func TestReservedLabelsAreRefused(t *testing.T) {
	words := map[string]bool{"IBAN": true, "TEXT": true, "TESTO": true}
	for _, kind := range append(token.Kinds(), "person") {
		for _, language := range token.Languages() {
			for _, family := range []bool{false, true} {
				if label := token.Label(kind, family, language); label != "" {
					words[label] = true
				}
			}
		}
	}
	if len(words) != 90 {
		t.Fatalf("%d reserved words, want 90", len(words))
	}
	for word := range words {
		p := withKinds()
		p.Content.Patterns = []policy.Pattern{{Label: word, Expression: "[0-9]{3}"}}
		p.Content.Terms = []policy.Terms{{Label: word, Values: []string{"Aurora"}}}
		want := []string{"patterns[0].label: is a reserved label", "terms[0].label: is a reserved label"}
		if got := faults(p); !slices.Equal(got, want) {
			t.Errorf("%s: %q", word, got)
		}
	}
}

// TestUsable is T-2754: a stored policy is applied only when the installation can find all that it lists.
func TestUsable(t *testing.T) {
	held := policy.Installation{Configured: true, Held: true,
		Kinds: map[string]bool{"person": false, "email": false, "tax_code": true, "a_kind_without_label": false}}
	compiled := func(kinds ...canon.Kind) *policy.Compiled {
		p := withKinds(kinds...)
		c, err := policy.Compile(&p)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	labelled := func(c *policy.Compiled) *policy.Compiled {
		c.Terms = []policy.Term{{Label: "CODE", Written: "Aurora"}}
		return c
	}
	expressed := func(c *policy.Compiled) *policy.Compiled {
		c.Patterns = []policy.Expression{{Label: "DATE"}}
		return c
	}
	for _, c := range []struct {
		name    string
		policy  *policy.Compiled
		in      policy.Installation
		country string
		want    string
	}{
		{"all found", compiled("person", "email"), held, "", ""},
		{"no kind and no recognizer", compiled(), policy.Installation{}, "", ""},
		{"no policy", policy.Baseline(), policy.Installation{}, "", ""},
		{"kinds and no recognizer", compiled("email"), policy.Installation{}, "", "recognizer_not_configured"},
		{"kinds and no catalogue", compiled("email"), policy.Installation{Configured: true}, "", "recognizer_unavailable"},
		{"a kind the recognizer does not list", compiled("phone"), held, "", "kind_unknown"},
		{"a kind of the earlier release", compiled("name"), held, "", "kind_unknown"},
		{"the other one", compiled("iban"), held, "", "kind_unknown"},
		{"a kind listed with no label", compiled("a_kind_without_label"), held, "", "kind_unknown"},
		{"a national kind and no country", compiled("tax_code"), held, "", "country_required"},
		{"a national kind and a country", compiled("tax_code"), held, "US", ""},
		{"a label of the tenant that is now reserved", labelled(compiled("email")), held, "", "label_reserved"},
		{"the same with no kind and no recognizer", labelled(compiled()), policy.Installation{}, "", "label_reserved"},
		{"an expression under a reserved label", expressed(compiled()), policy.Installation{}, "", "label_reserved"},
	} {
		if got := policy.Usable(c.policy, c.in, c.country); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if k := policy.Baseline().Kinds; len(k) != 0 {
		t.Errorf("no policy lists %v", k)
	}
}

// TestWeakerKinds is T-2755: no policy is no kinds, the two renamed kinds are no weakening and a kind less is one.
func TestWeakerKinds(t *testing.T) {
	if policy.Renamed["name"] != "person" || policy.Renamed["iban"] != "bank_account" || len(policy.Renamed) != 2 {
		t.Errorf("renamed %v", policy.Renamed)
	}
	of := func(kinds ...canon.Kind) *policy.Policy {
		p := policy.Normalize(withKinds(kinds...))
		return &p
	}
	for _, c := range []struct {
		name       string
		prev, next *policy.Policy
		want       []string
	}{
		{"no policy for an empty one", nil, of(), nil},
		{"no policy for one kind", nil, of("email"), nil},
		{"the removal of a policy with no kind", of(), nil, []string{"removed"}},
		{"the removal of a policy with kinds", of("person"), nil, []string{"removed", "kinds"}},
		{"written again with the new names", of("name", "iban", "email"), of("person", "bank_account", "email"), nil},
		{"back to the old names", of("person", "bank_account"), of("name", "iban"), nil},
		{"a kind less", of("person", "email"), of("person"), []string{"kinds"}},
		{"a renamed kind less", of("name", "email"), of("email"), []string{"kinds"}},
		{"one code for another", of("tax_code"), of("id_code"), []string{"kinds"}},
	} {
		if got := policy.Weaker(c.prev, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A policy stored before release 1.0 lists its people as name: the names are still looked for until it is refused.
func TestStoredNamesAreStillLookedFor(t *testing.T) {
	p := withKinds(canon.Name)
	c, err := policy.Compile(&p)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Names {
		t.Error("the names of a stored policy are not looked for")
	}
}
