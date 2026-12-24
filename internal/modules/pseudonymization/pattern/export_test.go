package pattern

// Candidates are what each kind takes from text, before one of two that overlap is chosen.
func Candidates(text string) []Match {
	var work int
	return candidates(text, 0, len(text), All, &work)
}

// Work is how many parts of the text Find judges, with every kind asked for.
func Work(text string) int {
	var work int
	find(text, 0, len(text), All, &work)
	return work
}
