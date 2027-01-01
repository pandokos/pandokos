package psgateway

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

const (
	// batchChars is the most characters, as code points, of one request to the recognizer, and so of one part of a
	// text: a batch must be answered well within the time of a request, or a retry would never go on. The recognizer
	// reads about 1,000 characters a second on two cores, and less on a busy machine.
	batchChars = 3_000
	// batchTexts is the most texts of one request.
	batchTexts = 256
	// cutOverlap is the longest name, in characters, that is never lost where a long text is cut: no name of a person
	// and hardly any address is longer, and what two parts share is read twice.
	cutOverlap = 200
	// recognizerTextChars is the longest text that the recognizer takes.
	recognizerTextChars = 20_000
)

// These do not compile when batchChars is changed to a size that the cuts do not work with: a part must be longer
// than what two parts share, and no longer than what the recognizer takes.
const (
	_ = uint(batchChars - 5*cutOverlap)
	_ = uint(recognizerTextChars - batchChars)
)

// textPart is a piece of a text that is asked for on its own, as byte offsets of the text.
type textPart struct{ start, end int }

// forward and back are the place n characters after and before at, or the end of the text.
func forward(text string, at, n int) int {
	for ; n > 0 && at < len(text); n-- {
		_, size := utf8.DecodeRuneInString(text[at:])
		at += size
	}
	return at
}

func back(text string, at, n int) int {
	for ; n > 0 && at > 0; n-- {
		_, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
	}
	return at
}

// afterSpace is the place after the last white space of text[from:to], or to when there is none.
func afterSpace(text string, from, to int) int {
	i := strings.LastIndexFunc(text[from:to], unicode.IsSpace)
	if i < 0 {
		return to
	}
	_, size := utf8.DecodeRuneInString(text[from+i:])
	return from + i + size
}

// cut divides a text over batchChars characters into parts that begin and end at white space where there is some.
// Two parts that follow each other share more than cutOverlap characters, so a name of up to that length is inside
// one of them with something before and after it. A part depends only on what is before its end: a text that grows
// is cut as before.
func cut(text string) []textPart {
	var parts []textPart
	for start := 0; ; {
		end := forward(text, start, batchChars)
		if end == len(text) {
			return append(parts, textPart{start, end})
		}
		end = afterSpace(text, forward(text, start, batchChars/2), end)
		parts = append(parts, textPart{start, end})
		// Two characters more than the longest name: one before it and one after it.
		start = afterSpace(text, back(text, end, 2*cutOverlap), back(text, end, cutOverlap+2))
	}
}

// holds reports whether the part i of a text has the span from to with something that is not a space before and
// after it, unless the text itself starts or ends there. A span that is not held so may be a piece of a longer one.
func holds(text string, parts []textPart, i, from, to int) bool {
	p := parts[i]
	if from < p.start || to > p.end {
		return false
	}
	return (i == 0 || strings.TrimLeftFunc(text[p.start:from], unicode.IsSpace) != "") &&
		(i == len(parts)-1 || strings.TrimRightFunc(text[to:p.end], unicode.IsSpace) != "")
}

// within are the candidates of a text that a part holds whole, as offsets of the part.
func within(p textPart, candidates []recognizer.Candidate) []recognizer.Candidate {
	return nil // to be written
}

// join gives the result of a text from those of its parts, whose verdicts are on the candidates that within gives
// for each part. The findings are in the order of the text and do not overlap, and there is one verdict for each
// candidate of the text.
func join(text string, parts []textPart, candidates []recognizer.Candidate,
	results []recognizer.Result) recognizer.Result {
	return recognizer.Result{} // to be written
}
