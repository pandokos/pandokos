package detect_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// TestTerms is T-2790 for terms: a term is a value that the tenant gave, and an occurrence of it is found as a
// declared value is.
func TestTerms(t *testing.T) {
	with := []func(*policy.Policy){terms("TT", "Citt\u00e0 Alta", "ORD 2024", "C++", "Acme S.p.A.", "A%20B1")}
	play(t, []scene{
		{what: "capitals, accents and white space", with: with, text: "in CITTA \n alta",
			wants: []want{labelled("TT", "CITTA \n alta")}},
		{what: "separators of a term with a digit", with: with, text: "ord-2024, Ord/2024 e ORD2024",
			wants: []want{labelled("TT", "ord-2024"), labelled("TT", "Ord/2024"), labelled("TT", "ORD2024")}},
		{what: "not across four characters", with: with, text: "ORD -- 2024"},
		{what: "signs of a term without a digit", with: with, text: "c, C+ e c++", wants: []want{labelled("TT", "c++")}},
		{what: "every sign counts", with: with, text: "Acme SpA, Acme S p A"},
		{what: "a percent escape", with: with, text: "x?q=a%20b1", wants: []want{labelled("TT", "a%20b1")}},
		{what: "as it is written", with: with, text: "Acme s.p.a.", wants: []want{labelled("TT", "Acme s.p.a.")}},
	})
}

// TestAllowAsWritten is T-2790 for the allow list: capitals and white space apart, it leaves a value only as it writes it.
func TestAllowAsWritten(t *testing.T) {
	with := []func(*policy.Policy){terms("TT", "ORD 2024", "Citt\u00e0", "Via Roma"),
		allowed("ord 2024", "citta", "via, roma", "L\u2019Aquila"), terms("UU", "L'Aquila")}
	play(t, []scene{
		{what: "capitals and white space", with: with, text: "Ord \n 2024"},
		{what: "another separator", with: with, text: "ord-2024", wants: []want{labelled("TT", "ord-2024")}},
		{what: "accents count", with: with, text: "Citt\u00e0", wants: []want{labelled("TT", "Citt\u00e0")}},
		{what: "signs count", with: with, text: "via roma", wants: []want{labelled("TT", "via roma")}},
		{what: "one apostrophe", with: with, text: "l'aquila"},
	})
}
