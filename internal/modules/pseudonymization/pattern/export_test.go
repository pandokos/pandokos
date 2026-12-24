package pattern

// Work is how many parts of the text Find judges, with every kind asked for.
func Work(text string) int {
	var work int
	find(text, 0, len(text), All, &work)
	return work
}
