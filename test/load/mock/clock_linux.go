package mock

import (
	"syscall"
	"unsafe"
)

// Now is CLOCK_MONOTONIC in nanoseconds: two processes of one host share it, so a time written by the mock can be
// compared with one read by the driver there.
func Now() int64 {
	var ts syscall.Timespec
	const clockMonotonic = 1
	_, _, _ = syscall.Syscall(syscall.SYS_CLOCK_GETTIME, clockMonotonic, uintptr(unsafe.Pointer(&ts)), 0) //nolint:gosec // the address of a local, for the system call
	return ts.Nano()
}
