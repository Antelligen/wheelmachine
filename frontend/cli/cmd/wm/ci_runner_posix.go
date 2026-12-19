//go:build linux || darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// What a runner starts, on Linux and macOS. Each command runs in a process group of its own, so that it and all it leaves running
// in its group are found together; what moved out of its group - into a session of its own, as a run's steps do - is found by whose
// child it is. Ending them is done in two moves: every process found is stopped first, again and again until no new one turns
// up, so that none can start another, or end and give its number to a stranger, while the rest are found; then all are killed.
// On Linux this program also takes in what its commands leave behind as their parents end (a child subreaper), so that a step
// whose parent ended is still its to find and end, and waits for those as they end.

type posixProcs struct {
	mu     sync.Mutex
	self   int
	mine   map[int]bool // the commands started and not yet waited for, by process id
	groups map[int]bool // their process groups, by id, while a process of theirs may still be there
	// whether it takes in what its commands leave behind (Linux), and the end of what waits for those
	adopting bool
	done     chan struct{}
	closed   sync.Once
}

// One process, as the system lists it.
type runnerProc struct {
	pid, ppid, pgid int
	zombie          bool // it ended, and waits for its parent to see so
}

func newRunnerProcs() (runnerProcs, error) {
	p := &posixProcs{self: os.Getpid(), mine: map[int]bool{}, groups: map[int]bool{}, done: make(chan struct{})}
	if runnerAdopt() {
		p.adopting = true
		go p.reapLoop()
	}
	return p, nil
}

func (p *posixProcs) start(cmd *exec.Cmd) error {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	// (held across the start, so that what waits for the processes taken in never waits for this one before it is known)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	p.mine[cmd.Process.Pid] = true
	p.groups[cmd.Process.Pid] = true
	return nil
}

func (p *posixProcs) waited(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.mine, cmd.Process.Pid)
	p.pruneLocked()
}

func (p *posixProcs) kill(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	group := cmd.Process.Pid
	p.mu.Lock()
	defer p.mu.Unlock()
	p.endLocked(func(pr runnerProc) bool { return pr.pgid == group })
}

func (p *posixProcs) stopAll() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := p.endLocked(func(pr runnerProc) bool { return pr.ppid == p.self || p.groups[pr.pgid] })
	p.reapLocked()
	p.pruneLocked()
	return n
}

func (p *posixProcs) close() {
	p.stopAll()
	p.closed.Do(func() {
		close(p.done)
		if p.adopting {
			runnerUnadopt()
		}
	})
}

// endLocked ends every process root picks and every process below one of them - its children, theirs, and so on - and says how
// many of them had not already ended.
func (p *posixProcs) endLocked(root func(runnerProc) bool) int {
	stopped := map[int]bool{}
	living := 0
	for range 8 {
		list, err := runnerListProcs()
		if err != nil {
			break
		}
		fresh := false
		for _, pr := range runnerBelow(list, root, p.self) {
			if stopped[pr.pid] {
				continue
			}
			stopped[pr.pid], fresh = true, true
			if !pr.zombie {
				living++
				_ = syscall.Kill(pr.pid, syscall.SIGSTOP)
			}
		}
		if !fresh {
			break
		}
	}
	for pid := range stopped {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	// (a kill takes a moment: they are waited for to end, for a while, so that what comes next finds them gone)
	for deadline := time.Now().Add(2 * time.Second); len(stopped) > 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		list, err := runnerListProcs()
		if err != nil {
			break
		}
		going := false
		for _, pr := range list {
			going = going || stopped[pr.pid] && !pr.zombie
		}
		if !going {
			break
		}
	}
	return living
}

// runnerBelow is every process root picks and every process below one, never this program itself nor the system's first.
func runnerBelow(list []runnerProc, root func(runnerProc) bool, self int) []runnerProc {
	children := map[int][]runnerProc{}
	for _, pr := range list {
		children[pr.ppid] = append(children[pr.ppid], pr)
	}
	var out, next []runnerProc
	seen := map[int]bool{}
	for _, pr := range list {
		if root(pr) {
			next = append(next, pr)
		}
	}
	for len(next) > 0 {
		pr := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[pr.pid] || pr.pid == self || pr.pid <= 1 {
			continue
		}
		seen[pr.pid] = true
		out = append(out, pr)
		next = append(next, children[pr.pid]...)
	}
	return out
}

// reapLocked waits for what this program took in and has ended, never for a command a start still waits for.
func (p *posixProcs) reapLocked() {
	if !p.adopting {
		return
	}
	list, err := runnerListProcs()
	if err != nil {
		return
	}
	for _, pr := range list {
		if pr.ppid == p.self && pr.zombie && !p.mine[pr.pid] {
			var ws syscall.WaitStatus
			_, _ = syscall.Wait4(pr.pid, &ws, syscall.WNOHANG, nil)
		}
	}
}

// pruneLocked lets go of the groups no process is in any more: a group's id is a process's, and may be given to another.
func (p *posixProcs) pruneLocked() {
	if len(p.groups) == 0 {
		return
	}
	list, err := runnerListProcs()
	if err != nil {
		return
	}
	held := map[int]bool{}
	for _, pr := range list {
		held[pr.pgid] = true
	}
	for g := range p.groups {
		if !held[g] && !p.mine[g] {
			delete(p.groups, g)
		}
	}
}

// reapLoop waits for what this program took in as each ends, and now and then all the same.
func (p *posixProcs) reapLoop() {
	ended := make(chan os.Signal, 1)
	signal.Notify(ended, syscall.SIGCHLD)
	defer signal.Stop(ended)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-ended:
		case <-tick.C:
		}
		p.mu.Lock()
		p.reapLocked()
		p.mu.Unlock()
	}
}

// runnerLock marks the folder as one a runner works in, for as long as this program runs: two in one folder would end each
// other's work.
func runnerLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("its folder could not be marked as taken: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("another wm ci runner works in %s: give each its own folder with --dir", filepath.Dir(filepath.Dir(path)))
		}
		return nil, fmt.Errorf("its folder could not be marked as taken: %w", err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// runnerDiskFreeMB is the room left on the folder's disk for this program's user, in MiB.
func runnerDiskFreeMB(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize) >> 20
}

// exitCodeOf is a command's exit code, as a shell says it: 128 and its signal's number where a signal ended it.
func exitCodeOf(ps *os.ProcessState) int {
	if ps == nil {
		return -1
	}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ps.ExitCode()
}

// runnerStopSignals are the signals besides Ctrl-C that stop a runner, so that it ends what it started: its terminal's end - but
// not where it was started not to stop at that (nohup).
func runnerStopSignals() []os.Signal {
	if signal.Ignored(syscall.SIGHUP) {
		return nil
	}
	return []os.Signal{syscall.SIGHUP}
}
