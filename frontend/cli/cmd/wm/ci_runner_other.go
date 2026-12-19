//go:build !linux && !darwin

package main

import (
	"errors"
	"os"
	"runtime"
)

// A runner's computer is one of Linux or macOS: on any other, wm ci runner says so and does nothing.

func newRunnerProcs() (runnerProcs, error) {
	return nil, errors.New("wm ci runner works on Linux and macOS: on Windows, run it in WSL")
}

func runnerLock(string) (func(), error) { return func() {}, nil }
func runnerCPUs() int                   { return runtime.NumCPU() }
func runnerMemoryMB() int64             { return 0 }
func runnerDiskFreeMB(string) int64     { return 0 }
func runnerStopSignals() []os.Signal    { return nil }

func exitCodeOf(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	return ps.ExitCode()
}
