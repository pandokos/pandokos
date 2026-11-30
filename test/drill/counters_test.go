//go:build drill

package drill

// A restore with a counter store that kept its data (sprint 8.1, T-1214, section 5.21): the restored
// database is older than the counters Valkey still holds, and the counters must be rebuilt from the
// ledger, not trusted. Scaffolding: the case, TestRestoreWithCounterStore, is written in part B and made
// to pass in part D4, with a valkey service (profile counters) in compose.yaml.
