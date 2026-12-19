package main

import "testing"

func TestCIRunnerReadsAProcessWhateverItsName(t *testing.T) {
	for _, c := range []struct {
		pid  int
		stat string
		want runnerProc
		ok   bool
	}{
		{42, "42 (sleep) S 7 42 42 0 -1", runnerProc{pid: 42, ppid: 7, pgid: 42}, true},
		{43, "43 (a) (b c) Z 1 9 9 0", runnerProc{pid: 43, ppid: 1, pgid: 9, zombie: true}, true},
		{44, "44 (no end", runnerProc{}, false},
		{45, "45 (x) R", runnerProc{}, false},
	} {
		got, ok := runnerParseStat(c.pid, c.stat)
		if ok != c.ok || ok && got != c.want {
			t.Fatalf("%q: %+v %v", c.stat, got, ok)
		}
	}
}
