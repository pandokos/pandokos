//go:build !race

package rules

import "time"

// longTextLimit is the time that a text of 100,000 characters may take.
const longTextLimit = time.Second
