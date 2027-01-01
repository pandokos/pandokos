package psgateway

import (
	"slices"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// The language and the country of the texts of a call: those of a marked part, else those of the headers of the
// call, else those of the tenant, each on its own.

// The headers that give them, as a refusal names them.
const (
	headerLanguage = "X-Pandokos-Language"
	headerCountry  = "X-Pandokos-Country"
)

// twoLetters reports whether s is two letters of ASCII from first, 'a' or 'A': the form of a language and of a
// country.
func twoLetters(s string, first byte) bool {
	return len(s) == 2 && s[0]-first < 26 && s[1]-first < 26
}

// filled is the pair of near, each of its members from far where near has none.
func filled(near, far detect.Pair) detect.Pair {
	if near.Language == "" {
		near.Language = far.Language
	}
	if near.Country == "" {
		near.Country = far.Country
	}
	return near
}

// installation is what is known of the recognizer now, and its catalogue when one is held.
func (g *Gateway) installation() (policy.Installation, recognizer.Catalogue) {
	var c recognizer.Catalogue
	in := policy.Installation{Configured: g.catalogue != nil}
	if in.Configured {
		c, in.Held = g.catalogue()
	}
	in.Kinds = make(map[string]bool, len(c.Kinds))
	for k, info := range c.Kinds {
		in.Kinds[k] = len(info.Countries) > 0
	}
	return in, c
}

// unlisted gives "language" or "country" for the one of the pair that the recognizer does not list, and "" when
// both are listed or not given, or when no recognizer is configured. With one configured and no catalogue of it a
// pair cannot be checked: the call is refused.
func (g *Gateway) unlisted(p detect.Pair) (string, error) {
	in, c := g.installation()
	if p == (detect.Pair{}) || !in.Configured {
		return "", nil
	}
	if !in.Held {
		return "", refuse(codeUnavailable, reasonRecognizer)
	}
	if _, ok := c.Languages[p.Language]; p.Language != "" && !ok {
		return "language", nil
	}
	if p.Country != "" && !slices.Contains(c.Countries, p.Country) {
		return "country", nil
	}
	return "", nil
}

// headers checks the two headers of a call: their form, then against the catalogue.
func (g *Gateway) headers(c Call) error {
	refused := func(which string) error {
		member := headerLanguage
		if which == "country" {
			member = headerCountry
		}
		return &Refusal{Code: codeInvalidRequest, Reason: which, Member: member}
	}
	if c.Language != "" && !twoLetters(c.Language, 'a') {
		return refused("language")
	}
	if c.Country != "" && !twoLetters(c.Country, 'A') {
		return refused("country")
	}
	which, err := g.unlisted(detect.Pair{Language: c.Language, Country: c.Country})
	if err != nil || which == "" {
		return err
	}
	return refused(which)
}
