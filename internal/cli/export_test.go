package cli

import "time"

// SetBounds sets the two bounds of the client for a test and returns what puts them back.
func SetBounds(request, idle time.Duration) (restore func()) {
	r, i := requestTimeout, streamIdle
	requestTimeout, streamIdle = request, idle
	return func() { requestTimeout, streamIdle = r, i }
}
