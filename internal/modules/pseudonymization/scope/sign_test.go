package scope

import "testing"

// TestSignInside is the table of T-2781.
func TestSignInside(t *testing.T) {
	for s, want := range map[string]bool{
		"+393420001234": false, "j.doe1@example.com": true, "IT60X0542811101000000123456": false, "a b": true,
		"": false, "...": false, "(ab)": false, "a-1": true, "cafe\u0301": false, "e\u0301-a": true, "1\u00bd": false,
		" ab ": false,
	} {
		if got := signInside(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}
