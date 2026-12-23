//go:build race

package rules

import "time"

// longTextLimit is wider under the race detector, which makes this code about ten times slower: it still stops
// work that is quadratic in the text, which takes minutes.
const longTextLimit = 15 * time.Second
