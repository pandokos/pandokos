package policy_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// T-1980: a term and an allow value hold no control character; the fault names the value and never quotes it.
func TestControlCharactersAreRefused(t *testing.T) {
	for _, control := range []string{"\x00", "\x01", "\t", "\n", "\x1b", "\x7f", "\u0085"} {
		value := "Aur" + control + "ora"
		got := policy.Validate(policy.Normalize(policy.Policy{Name: "p", Kinds: []scope.Kind{}, Content: policy.Content{
			Terms: []policy.Terms{{Label: "PROJECT", Values: []string{"Boreale", value}}},
			Allow: []string{value},
		}}))
		want := []policy.Fault{
			{Field: "terms[0].values[1]", Message: "holds a control character"},
			{Field: "allow[0]", Message: "holds a control character"},
		}
		if !slices.Equal(got, want) {
			t.Errorf("%U: %d faults, fields %v", []rune(control)[0], len(got), fieldsOfFaults(got))
		}
	}
}

func fieldsOfFaults(faults []policy.Fault) (out []string) {
	for _, f := range faults {
		out = append(out, f.Field+": "+f.Message)
	}
	return out
}

// T-1980: the largest content that the other limits allow fits the column, and one that does not fit is a fault of
// the terms, found before anything is written.
func TestContentSize(t *testing.T) {
	values := func(n, size int, fill string) (out []string) {
		for i := range n {
			head := fmt.Sprintf("a%04d", i)
			out = append(out, head+strings.Repeat(fill, size-len(head)))
		}
		return out
	}
	largest := policy.Policy{Name: "p", Kinds: []scope.Kind{}, Content: policy.Content{
		Terms: []policy.Terms{{Label: "PROJECT", Values: values(2000, 128, `"`)}},
		Allow: values(200, 256, `\`),
	}}
	for i := range 20 {
		largest.Content.Patterns = append(largest.Content.Patterns,
			policy.Pattern{Label: "PRACTICE", Expression: fmt.Sprintf("%02d%s", i, strings.Repeat(`<`, 14))})
	}
	n := policy.Normalize(largest)
	if got := policy.Validate(n); len(got) != 0 {
		t.Fatalf("the largest content: %v", fieldsOfFaults(got))
	}
	if size := len(n.Content.Encode()); size > policy.MaxContentBytes {
		t.Errorf("the largest content is %d bytes, over %d", size, policy.MaxContentBytes)
	}
	// Bytes that are no UTF-8 are written as three or six each, as the encoder of the toolchain does: the values are within their limits and the content is not.
	n = policy.Normalize(policy.Policy{Name: "p", Kinds: []scope.Kind{}, Content: policy.Content{
		Terms: []policy.Terms{{Label: "PROJECT", Values: values(2000, 128, "\xff")}},
		Allow: values(200, 256, "\xff"),
	}})
	want := []policy.Fault{{Field: "terms", Message: "make the content larger than a policy can hold"}}
	if got := policy.Validate(n); !slices.Equal(got, want) {
		t.Errorf("a content over the limit: %v", fieldsOfFaults(got))
	}
}
