package limits

import "time"

// SetSharedClocks gives a Shared the clock of its instance and, when server is not nil, a clock that
// replaces the server's in every script (ARGV[1]). It exists for the tests of package limits_test; the
// override is never set outside _test.go files (T-R105).
func SetSharedClocks(s *Shared, instance, server func() time.Time) {
	s.now, s.serverClock = instance, server
}

// CounterKey is the store key of the counter of l: a test deletes it to lose one key, as an eviction would.
func CounterKey(s *Shared, l Limit) string { return s.keys.limitKey(l) }
