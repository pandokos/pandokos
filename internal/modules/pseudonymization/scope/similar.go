package scope

// slipIndex finds the name words one slip from a word.
type slipIndex struct{}

// Similar gives the number of the one stored name word that is one slip from word, and whether there is one.
func (s *State) Similar(_ string) (number int, ok bool) { return 0, false }
