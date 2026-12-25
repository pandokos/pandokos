//go:build !linux

package mock

import "time"

// Now is the wall clock in nanoseconds; the figures of the harness are taken on Linux.
func Now() int64 { return time.Now().UnixNano() }
