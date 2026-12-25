//go:build profile

package main

// A build for finding where the time and the memory go, made with the tag "profile". The released binary does not have
// this file: the product has no profile endpoint.

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"syscall"
	"time"
)

// profileDirectory names the variable with the directory the profiles are written to. Without it the build behaves as
// the released one. It is not a variable of the configuration.
const profileDirectory = "LOAD_PROFILE_DIR"

// profileDuration is how long the CPU profile runs after the signal.
const profileDuration = 20 * time.Second

// init listens for SIGUSR2 when the directory is set: each signal writes a CPU profile of 20 s and then the heap. A
// signal that comes while a profile is written is kept for after it, one at most.
func init() {
	dir := os.Getenv(profileDirectory)
	if dir == "" {
		return
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR2)
	go func() {
		for range signals {
			if err := writeProfiles(dir, profileDuration); err != nil {
				fmt.Fprintln(os.Stderr, "profile:", err)
			}
		}
	}()
}

// writeProfiles writes cpu-<process>-<time>.pprof, of the duration from now, and then heap-<process>-<time>.pprof.
func writeProfiles(dir string, duration time.Duration) error {
	name := func(kind string) string {
		return filepath.Join(dir, fmt.Sprintf("%s-%d-%s.pprof", kind, os.Getpid(), time.Now().UTC().Format("20060102T150405")))
	}
	cpu, err := os.Create(name("cpu"))
	if err != nil {
		return err
	}
	defer cpu.Close() //nolint:errcheck // the error of the close below is returned
	if err := pprof.StartCPUProfile(cpu); err != nil {
		return err
	}
	time.Sleep(duration)
	pprof.StopCPUProfile()
	if err := cpu.Close(); err != nil {
		return err
	}
	heap, err := os.Create(name("heap"))
	if err != nil {
		return err
	}
	defer heap.Close() //nolint:errcheck // the error of the close below is returned
	runtime.GC()       // so that the profile holds what is in use now
	if err := pprof.WriteHeapProfile(heap); err != nil {
		return err
	}
	return heap.Close()
}
