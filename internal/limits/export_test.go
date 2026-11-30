package limits

import "time"

// SetSharedClocks gives a Shared the clock of its instance and, when server is not nil, a clock that
// replaces the server's in every script (ARGV[1]). It exists for the tests of package limits_test; the
// override is never set outside _test.go files (T-R105).
func SetSharedClocks(s *Shared, instance, server func() time.Time) {
	s.now, s.serverClock = instance, server
}
