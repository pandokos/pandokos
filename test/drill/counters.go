//go:build drill

package drill

// The counter store of the drill (sprint 8.1, section 5.21, case R1). Scaffolding: part D4 makes the world
// start its instances with limits.store.kind valkey on the test Valkey when Options.Counters is set, and gives
// the two methods below their bodies.

// CounterCount returns what the counter store counts for the requests-per-day quota of the tenant, read from
// the store directly, as the tenant's day is now.
func (w *World) CounterCount(tenant string) int64 {
	w.T.Helper()
	w.T.Fatal("the counter store of the drill is not implemented yet (sprint 8.1, part D4)")
	return 0
}

// DropCounterGeneration is the step the backup guide gains (sprint 8.1, section 5.21): the generation key of
// the counter store is deleted, which makes every instance reload its counters from the ledger at its first
// request.
func (w *World) DropCounterGeneration() {
	w.T.Helper()
	w.T.Fatal("the counter store of the drill is not implemented yet (sprint 8.1, part D4)")
}
