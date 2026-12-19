package main

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// (macOS lets no process take in what is left below it: what a command leaves behind as its parent ends is found while it stays in
// its command's group, or below a process that does.)
func runnerAdopt() bool { return false }
func runnerUnadopt()    {}

// runnerListProcs is every process, as ps lists them - but ps itself.
func runnerListProcs() ([]runnerProc, error) {
	cmd := exec.Command("/bin/ps", "-axo", "pid=,ppid=,pgid=,stat=")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	own := cmd.Process.Pid
	var list []runnerProc
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		pgid, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil || pid == own {
			continue
		}
		list = append(list, runnerProc{pid: pid, ppid: ppid, pgid: pgid, zombie: strings.HasPrefix(f[3], "Z")})
	}
	return list, nil
}

func runnerCPUs() int { return runtime.NumCPU() }

// runnerMemoryMB is the computer's memory, in MiB. (hw.memsize is a 64-bit number, its bytes from the least; the system's call
// drops the last of them where it is a zero, and any more are zeros too.)
func runnerMemoryMB() int64 {
	s, err := syscall.Sysctl("hw.memsize")
	if err != nil || len(s) > 8 {
		return 0
	}
	var n uint64
	for i := len(s) - 1; i >= 0; i-- {
		n = n<<8 | uint64(s[i])
	}
	return int64(n >> 20)
}
