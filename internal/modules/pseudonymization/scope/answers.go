package scope

// What an answer and its audit row say of a state and of the tokens of texts, beside what the changes report.

import (
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// PersonNumber is the number of a person in its tokens, 0 for a person the scope does not have.
func (s *State) PersonNumber(id string) int {
	if x := s.people[id]; x != nil {
		return x.number
	}
	return 0
}

// TakenFor is the number of the word whose token the name word of this number takes, 0 for its own.
func (s *State) TakenFor(number int) int {
	if e := s.entries[Ref{Kind: canon.Name, Number: number}]; e != nil {
		return e.aliasOf
	}
	return 0
}

// WrittenWord is a word of a token: what it names and the label and number as written, such as "NAME_1".
type WrittenWord struct {
	Ref     Ref
	Written string
}

// Tally gives the words of the tokens that Restore replaces with what is shown, each value once, and how many
// tokens and near misses it leaves as written, each occurrence counted.
func Tally(views []jsontext.View, shown map[Ref]Shown, near func(string) bool) (words []WrittenWord, left int) {
	seen := map[Ref]bool{}
	for _, v := range views {
		scan(v, near, func(s token.Span, _ string, deep bool) {
			if deep && s.Near {
				return
			}
			restored := !deep && !s.Near && len(s.Token.Words) > 0
			for _, w := range s.Token.Words {
				_, ok := shown[refOf(w)]
				restored = restored && ok
			}
			if !restored {
				left++
				return
			}
			for _, w := range s.Token.Words {
				if ref := refOf(w); !seen[ref] {
					seen[ref] = true
					words = append(words, WrittenWord{Ref: ref, Written: w.Label + "_" + strconv.Itoa(w.Number)})
				}
			}
		})
	}
	return words, left
}

// Bare gives the tokens written without their brackets, for the labels that near accepts, each once and a bounded
// number of them.
func Bare(views []jsontext.View, near func(string) bool) (out []string) {
	listed := lists{}
	for _, v := range views {
		text := v.Text()
		region := func(start, end int) {
			for _, s := range token.ScanBare(text[start:end], near) {
				listed.add("near", &out, text[start+s.Start:start+s.End])
			}
		}
		leaves := v.Leaves()
		if len(leaves) == 0 {
			region(0, len(text))
			continue
		}
		for _, l := range leaves {
			if !l.Deep {
				region(l.Start, l.End)
			}
		}
	}
	return out
}

// Shown gives what the token of a stored entry is replaced with in the answer of a call. A phone that is known by its
// digits is given without the other words that it may have been stored with.
func (s *State) Shown(ref Ref) (Shown, bool) {
	e := s.entries[ref]
	if e == nil {
		return Shown{}, false
	}
	text := e.shown
	if ref.Kind == canon.Phone && !canon.WrittenAsPhone(text) && e.key == canon.Key(canon.Phone, canon.Normalized, text) {
		text = canon.PhoneOf(text)
	}
	return Shown{Text: text, AsNumber: e.asNumber}, true
}

// With gives what is looked for by k and by more: what a call learns beside what its scope holds.
func (k Known) With(more Known) Known {
	k.Values = append(slices.Clip(k.Values), more.Values...)
	k.Names = append(slices.Clip(k.Names), more.Names...)
	slices.Sort(k.Names)
	k.Names = slices.Compact(k.Names)
	return k
}

// Labels are those of the known values of the kind "other", as often as values have them.
func (k Known) Labels() (out []string) {
	for _, v := range k.Values {
		if v.Ref.Kind == canon.Other {
			out = append(out, v.Ref.Label)
		}
	}
	return out
}
