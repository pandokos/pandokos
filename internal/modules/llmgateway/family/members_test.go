package family

import (
	"strconv"
	"strings"
	"testing"
)

// Two names are the same when any of the three readers takes one for the other. The shorter ways of sameIgnoringCase
// give the answer of the three comparisons.
func TestSameIgnoringCaseIsTheThreeComparisons(t *testing.T) {
	alphabet := []string{"", "k", "K", "s", "S", "i", "I", "x", "_", "[", "{", "@", "`", "1", "\u017f", "\u212a", "\u0130", "\u0131", "\u00df", "\u1e9e", "\u00e9", "\u00c9", "\U00010400", "\U00010428", "\ufffd", "\xff", "\xc5"}
	var names []string
	for _, a := range alphabet {
		for _, b := range alphabet {
			names = append(names, a+b)
		}
	}
	names = append(names, "models", "MODELS", "model\u017f", "Modelſ", "fallbac\u212as", strings.Repeat("\u212a", 9), strings.Repeat("k", 9), strings.Repeat("k", 40))
	for _, a := range names {
		for _, b := range names {
			want := strings.EqualFold(a, b) || strings.ToUpper(a) == strings.ToUpper(b) || strings.ToLower(a) == strings.ToLower(b) //nolint:staticcheck // SA6005: the three comparisons are what is tested
			if got := sameIgnoringCase(a, b); got != want {
				t.Fatalf("%q and %q: %v, want %v", a, b, got, want)
			}
		}
	}
}

// A body can be nothing but members. Looking for the names of the lists among them allocates nothing for each.
func TestNamesAreLookedForWithoutAllocations(t *testing.T) {
	for _, prefix := range []string{"k", "a_longer_name_", "\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9\u00e9"} {
		body := []byte("1")
		members := make([]Member, 5000)
		for i := range members {
			members[i] = Member{Key: prefix + strconv.Itoa(i), End: 1}
		}
		if n := testing.AllocsPerRun(5, func() {
			if RouterModelMember(body, members) != "" || CaseConflict(members, "model", "stream") || MembersNamed(members, "tools") != nil {
				t.Error("a name was found")
			}
		}); n > 10 {
			t.Errorf("%s: %v allocations for %d members", prefix, n, len(members))
		}
	}
}

// Of several members that are set, the first of the list is named, whatever their order in the body.
func TestRouterModelMemberNamesTheFirstOfTheList(t *testing.T) {
	for body, want := range map[string]string{
		`{"extra_body":{"fallbacks":1,"model":1},"preset":1,"fallbacks":1}`:        "fallbacks",
		`{"extra_body":{"fallbacks":1,"MODEL":1}}`:                                 "extra_body.model",
		`{"extra_body":{"fallbacks":1},"Extra_Body":{"models":1},"plugins":[1]}`:   "extra_body.models",
		`{"plugins":[{"analysis_models":1},{"model":1}],"extra_body":{"model":1}}`: "plugins[].model",
		`{"providerOptions":{"models":1,"gateway":[{"models":1}]},"plugins":{}}`:   "",
	} {
		members, _, err := ScanObject([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if got := RouterModelMember([]byte(body), members); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
}
