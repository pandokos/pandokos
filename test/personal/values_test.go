package personal_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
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
			{personal.IBAN, func(s string) bool { return pattern.IBANChecked(plain(s)) }},
			{personal.TaxCode, func(s string) bool { return pattern.TaxCodeChecked(plain(s)) }},
			{personal.Card, func(s string) bool { return pattern.CardChecked(plain(s)) }},
			{personal.VAT, func(s string) bool { return pattern.VATChecked(plain(s)) }},
		}
		for _, c := range checked {
			if !c.valid(set.Value(c.kind).Text) {
				t.Errorf("the %s of %v has a wrong check character", c.kind, p)
			}
		}
	}
}

func plain(s string) string { return strings.ReplaceAll(s, " ", "") }

// T-2086: no value is a literal of the repository.
func TestValuesAreNoLiterals(t *testing.T) {
	t.Parallel()
	var values []personal.Value
	set := personal.For("literal", "literal")
	values = set.Values()
	var needles [][]byte
	for _, v := range values {
		for _, n := range personal.Needles(v) {
			needles = append(needles, []byte(n))
		}
	}
	root := testutil.RepoRoot(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (strings.HasPrefix(n, ".") || n == "local" || n == "node_modules" || n == "bin" || n == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b = bytes.ToLower(b)
		for _, n := range needles {
			if bytes.Contains(b, n) {
				t.Errorf("a value is written in %s", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
