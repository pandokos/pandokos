package declare

// Section is one top-level member of a document of a kind (sprint 14.3, section 5.7). Part C5 fills it with
// how the member is decoded, validated, read, planned and exported.
type Section struct {
	Key   string // "providers"
	Kind  string // KindPlatform or KindTenant
	Order int    // its place among the members of an exported document, unique across owners (D-3)
	Steps []Step // what it adds to a plan
}

// Step is one step of a plan.
type Step struct {
	Order int // its place among the steps of a plan, unique across owners (D-3)
}
