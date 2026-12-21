//go:build !linux && !darwin

package main

import "os/exec"

// A runner works on Linux and macOS alone (wm ci runner): start_ci_runner says so here, and starts nothing.
func runnerRunsHere() bool { return false }

func apart(*exec.Cmd) {}
