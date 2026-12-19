package main

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// prctl's option that makes a process take in, as their parent, the processes below it whose own parent ended.
const prSetChildSubreaper = 36

func runnerAdopt() bool {
	_, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prSetChildSubreaper, 1, 0)
	return e == 0
}

func runnerUnadopt() {
	_, _, _ = syscall.RawSyscall(syscall.SYS_PRCTL, prSetChildSubreaper, 0, 0)
}

// runnerListProcs is every process, from /proc: what follows the last ')' of a process's stat is its state, its parent and its
// group (its name, before, may hold anything).
func runnerListProcs() ([]runnerProc, error) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	list := make([]runnerProc, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // (it ended meanwhile)
		}
		if pr, ok := runnerParseStat(pid, string(b)); ok {
			list = append(list, pr)
		}
	}
	return list, nil
}

func runnerParseStat(pid int, stat string) (runnerProc, bool) {
	at := strings.LastIndexByte(stat, ')')
	if at < 0 {
		return runnerProc{}, false
	}
	f := strings.Fields(stat[at+1:])
	if len(f) < 3 {
		return runnerProc{}, false
	}
	ppid, err1 := strconv.Atoi(f[1])
	pgid, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil {
		return runnerProc{}, false
	}
	return runnerProc{pid: pid, ppid: ppid, pgid: pgid, zombie: f[0] == "Z" || f[0] == "X"}, true
}

// runnerCPUs is how many processors this program may use: those it may run on, or fewer where its container gives it less time
// (as Go's own count of them says).
func runnerCPUs() int { return max(1, min(runtime.NumCPU(), runtime.GOMAXPROCS(0))) }

// runnerMemoryMB is the computer's memory, in MiB.
func runnerMemoryMB() int64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			if f := strings.Fields(rest); len(f) > 0 {
				if kb, err := strconv.ParseInt(f[0], 10, 64); err == nil {
					return kb >> 10
				}
			}
			return 0
		}
	}
	return 0
}
