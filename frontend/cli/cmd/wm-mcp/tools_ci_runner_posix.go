//go:build linux || darwin

package main

import (
	"os/exec"
	"syscall"
)

// A runner works on Linux and macOS (wm ci runner): start_ci_runner starts one here.
func runnerRunsHere() bool { return true }

// The runner in a session of its own, apart from this server's: whatever ends this server, and the program that started it, does
// not end the runner with it.
func apart(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
