package psgateway

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
)

// segment is a stretch of a text: protect says that it is given to the rules. pair is what the marker of the
// stretch says of its language and country.
type segment struct {
	text    string
	protect bool
	pair    detect.Pair
}

// markerStart is what the markers of a code start with.
func markerStart(code string) string { return "<<pandokos:" + code + ":" }

// marked divides a text at the markers of a code and drops them. ok is false for a marker without its other one,
// and for one that opens a part and is not written as it must be.
func marked(text, code string) (out []segment, ok bool) {
	open, end := markerStart(code)+"protect", markerStart(code)+"end>>"
	for {
		i := strings.Index(text, open)
		before := text
		if i >= 0 {
			before = text[:i]
		}
		if strings.Contains(before, end) {
			return nil, false
		}
		if before != "" {
			out = append(out, segment{text: before})
		}
		if i < 0 {
			return out, true
		}
		pair, rest, ok := attributes(text[i+len(open):])
		if !ok {
			return nil, false
		}
		j := strings.Index(rest, end)
		if j < 0 || strings.Contains(rest[:j], open) {
			return nil, false
		}
		out = append(out, segment{text: rest[:j], protect: true, pair: pair})
		text = rest[j+len(end):]
	}
}

// attributes reads the rest of the marker that opens a part, " language=xx" and " country=XX", each at most once
// and after one space, then ">>". rest is what follows the marker.
func attributes(s string) (pair detect.Pair, rest string, ok bool) {
	for {
		if rest, ok = strings.CutPrefix(s, ">>"); ok {
			return pair, rest, true
		}
		into, first, name := &pair.Language, byte('a'), " language="
		if strings.HasPrefix(s, " country=") {
			into, first, name = &pair.Country, 'A', " country="
		}
		value, found := strings.CutPrefix(s, name)
		if !found || *into != "" || len(value) < 2 || !twoLetters(value[:2], first) {
			return pair, "", false
		}
		*into, s = value[:2], value[2:]
	}
}
