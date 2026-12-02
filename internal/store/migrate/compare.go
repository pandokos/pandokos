package migrate

import "fmt"

// compare checks that the ledger is a prefix of ms and returns the migrations that are not in it.
// Order of the checks: gaps, a newer schema, a different name or checksum.
func compare(applied []Applied, ms []Migration) ([]Migration, error) {
	prev := 0
	for _, a := range applied {
		if a.Version != prev+1 {
			return nil, fmt.Errorf("%w: version %d follows version %d", ErrLedger, a.Version, prev)
		}
		prev = a.Version
	}
	if k, n := len(applied), len(ms); k > n {
		return nil, fmt.Errorf("%w: schema version %d, this binary knows version %d; upgrade Pandokos", ErrSchemaNewer, k, n)
	}
	for _, a := range applied {
		m := ms[a.Version-1]
		if a.Name != m.Name || a.Checksum != m.Checksum {
			return nil, fmt.Errorf("%w: %s", ErrChecksum, m.ID())
		}
	}
	return ms[len(applied):], nil
}

// compareAccepting is compare for a reader that tolerates a newer schema (Check, ReadStatus and the readiness
// check of a running instance): with n migrations in the binary and k rows in the ledger, the rows 1 to
// min(k, n) must be the binary's; k < n leaves migrations pending; for k > n every row n+1 to k must declare
// 0 < CompatibleFrom <= n, else the schema is newer than this binary. ahead is k - n when it is accepted.
// Order of the checks: gaps, a different name or checksum, a newer schema that does not allow this binary.
func compareAccepting(applied []Applied, ms []Migration) (pending []Migration, ahead int, err error) {
	prev := 0
	for _, a := range applied {
		if a.Version != prev+1 {
			return nil, 0, fmt.Errorf("%w: version %d follows version %d", ErrLedger, a.Version, prev)
		}
		prev = a.Version
	}
	k, n := len(applied), len(ms)
	for _, a := range applied[:min(k, n)] {
		m := ms[a.Version-1]
		if a.Name != m.Name || a.Checksum != m.Checksum {
			return nil, 0, fmt.Errorf("%w: %s", ErrChecksum, m.ID())
		}
	}
	if k <= n {
		return ms[k:], 0, nil
	}
	if err := AllowsSchema(applied[n:], n); err != nil {
		return nil, 0, fmt.Errorf("%w: schema version %d, this binary knows version %d; upgrade Pandokos", ErrSchemaNewer, k, n)
	}
	return nil, k - n, nil
}

// AllowsSchema reports whether every ledger row beyond a binary of schema version n declares that a binary of
// that version may run on it: 0 < CompatibleFrom <= n. The error names the first row that does not.
func AllowsSchema(beyond []Applied, n int) error {
	for _, a := range beyond {
		if a.CompatibleFrom <= 0 || a.CompatibleFrom > n {
			return fmt.Errorf("migration %d (%s) allows only binaries of schema version %d or later", a.Version, a.Name, max(a.CompatibleFrom, a.Version))
		}
	}
	return nil
}
