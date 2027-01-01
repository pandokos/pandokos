package personal_test

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/test/personal"
)

// T-2086: the values are unique for each tenant and scope, hold the five characters that encodings change and are
// valid values of their kinds.
func TestValuesAreTheirOwn(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{{"a", "one"}, {"a", "two"}, {"b", "one"}, {"b", "two"}}
	seen := map[string]string{}
	for _, p := range pairs {
		set := personal.For(p[0], p[1])
		again := personal.For(p[0], p[1])
		for i, v := range set.Values() {
			if again.Values()[i] != v {
				t.Errorf("%s of %v is not the same twice", v.Kind, p)
			}
			for _, needle := range personal.Needles(v) {
				if other, ok := seen[needle]; ok {
					t.Errorf("a needle of %s of %v is also of %s", v.Kind, p, other)
				}
				seen[needle] = string(v.Kind) + " of " + p[0] + "/" + p[1]
			}
		}
		all := ""
		for _, v := range set.Values() {
			all += v.Text
		}
		accent := strings.ContainsFunc(norm.NFD.String(all), func(r rune) bool { return unicode.Is(unicode.Mn, r) })
		if !accent || !strings.Contains(all, "'") || !strings.Contains(all, " ") || !strings.Contains(all, "+") || !strings.Contains(all, "@") {
			t.Errorf("the values of %v lack an accent, an apostrophe, a space, a plus or an at sign", p)
		}
		checked := []struct {
			kind  personal.Kind
			valid func(string) bool
		}{
			{personal.IBAN, func(s string) bool { return personal.IBANChecked(plain(s)) }},
			{personal.TaxCode, func(s string) bool { return personal.TaxCodeChecked(plain(s)) }},
			{personal.Card, func(s string) bool { return personal.LuhnChecked(plain(s)) }},
			{personal.VAT, func(s string) bool { return personal.LuhnChecked(plain(s)) }},
		}
		for _, c := range checked {
			if !c.valid(set.Value(c.kind).Text) {
				t.Errorf("the %s of %v has a wrong check character", c.kind, p)
			}
		}
	}
}

// The checks that the values are made with, on the published examples of each and with one character changed.
func TestChecksOfTheValues(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		valid       func(string) bool
		good, wrong string
	}{
		{personal.LuhnChecked, "4111111111111111", "4111111111111112"},
		{personal.LuhnChecked, "00743110157", "00743110158"},
		{personal.IBANChecked, "GB82WEST12345698765432", "GB82WEST12345698765431"},
		{personal.TaxCodeChecked, "RSSMRA85T10A562S", "RSSMRA85T10A562T"},
	} {
		if !c.valid(c.good) || c.valid(c.wrong) {
			t.Errorf("the check of %s", c.good)
		}
	}
}

// No word that is searched alone is of two values, among as many as a run makes.
func TestNamesShareNoWord(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for i := range 20000 {
		for _, needle := range personal.Needles(personal.For("words", strconv.Itoa(i)).Value(personal.Name)) {
			if seen[needle] {
				t.Fatal("two names share a word: a hidden one can be taken for one that leaves in clear")
			}
			seen[needle] = true
		}
	}
}

func plain(s string) string { return strings.ReplaceAll(s, " ", "") }

// T-2086: no value can be a literal of the repository, since another run of the same tests has other values.
func TestValuesAreNoLiterals(t *testing.T) {
	t.Parallel()
	const child = "PANDOKOS_TEST_PRINT_VALUES"
	texts := func() []string {
		var out []string
		for _, v := range personal.For("literal", "literal").Values() {
			out = append(out, v.Text)
		}
		return out
	}
	if os.Getenv(child) != "" {
		_, _ = os.Stdout.WriteString(strings.Join(texts(), "\n") + "\n")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestValuesAreNoLiterals$")
	cmd.Env = append(os.Environ(), child+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Split(string(out), "\n")
	for _, text := range texts() {
		if slices.Contains(other, text) {
			t.Error("a value is the same in two runs: it can be written in advance")
		}
	}
	if len(other) < len(texts()) {
		t.Fatalf("the other run printed %d lines", len(other))
	}
}
