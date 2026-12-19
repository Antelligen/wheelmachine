//go:build linux || darwin

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

const testRunnerToken = "wmcr_" + "0123456789abcdef0123456789abcdef"

var runnerWithdrawn = &api.RunnerBye{Code: api.RunnerByeWithdrawn, Words: "the runner was withdrawn"}

// A harness whose API takes testRunnerToken for a runner's computer's link, each link opened going as links says, in turn - and
// whose environment gives wm that token, as a person gives it (WM_CI_RUNNER_TOKEN).
func newRunnerHarness(t *testing.T, links ...fakeapi.RunnerLink) *harness {
	h := newHarness(t)
	h.api.RunnerToken = testRunnerToken
	h.api.RunnerLinks = links
	h.env[envRunnerToken] = testRunnerToken
	return h
}

func runnerSh(id uint64, script string) api.RunnerAsk {
	return api.RunnerAsk{ID: id, Exec: &api.RunnerExec{Cmd: []string{"sh", "-c", script}}}
}

// The answers of a link, by their asks' ids.
func runnerAnswersByID(t *testing.T, answers []api.RunnerAnswer) map[uint64]api.RunnerAnswer {
	t.Helper()
	by := map[uint64]api.RunnerAnswer{}
	for _, a := range answers {
		if _, twice := by[a.ID]; twice {
			t.Fatalf("ask %d was answered twice", a.ID)
		}
		by[a.ID] = a
	}
	return by
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestCIRunnerDoesWhatItsLinkAsksInItsFolderAlone(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("not the runs'"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	// (a variable of the person's own, which no command is given)
	t.Setenv("SECRET_THING", "kept from runs")
	asks := []api.RunnerAsk{
		{ID: 1, Write: &api.RunnerWrite{Path: "sub/hello.txt", Data: []byte("hi there")}},
		{ID: 2, Read: &api.RunnerRead{Path: "sub/hello.txt", Most: 100}},
		{ID: 3, Read: &api.RunnerRead{Path: "sub/hello.txt", From: 3, Most: 2}},
		{ID: 4, Read: &api.RunnerRead{Path: "missing.txt", Most: 10}},
		runnerSh(5, `printf '%s|%s|%s|%s' "$HOME" "$WM_CI_STATE" "$PWD" "$TMPDIR"; echo oops >&2; exit 3`),
		{ID: 6, Exec: &api.RunnerExec{Cmd: []string{"sh", "-c", `echo "${WM_RUNNER_TOKEN:-none} ${SECRET_THING:-gone} $GIVEN"`},
			Env: map[string]string{"GIVEN": "yes", "WM_RUNNER_TOKEN": "forged"}}},
		{ID: 7, Exec: &api.RunnerExec{Cmd: []string{"sh", "-c", `echo "$WM_RUNNER_TOKEN"`}, Token: true}},
		{ID: 8, Read: &api.RunnerRead{Path: "../" + filepath.Base(outside) + "/secret", Most: 100}},
		{ID: 9, Read: &api.RunnerRead{Path: "out/secret", Most: 100}},
		{ID: 10, Write: &api.RunnerWrite{Path: filepath.Join(outside, "planted"), Data: []byte("x")}},
		{ID: 11, Write: &api.RunnerWrite{Path: "out/planted", Data: []byte("x")}},
		{ID: 12, Exec: &api.RunnerExec{Cmd: []string{"sh", "-c", "sleep 30"}, TimeoutS: 0.5}},
		{ID: 13, Exec: &api.RunnerExec{Cmd: []string{"no-such-program-for-wm-tests"}}},
		{ID: 14},
		runnerSh(15, `kill -TERM $$`),
	}
	h := newRunnerHarness(t, fakeapi.RunnerLink{Asks: asks, Bye: runnerWithdrawn})
	t0 := time.Now()
	r := h.wm("", "ci", "runner", "--dir", dir, "--id", "box-1").must(t, 0)
	// (its command over its time was ended as its time ran out, not let run its 30 seconds)
	if took := time.Since(t0); took > 20*time.Second {
		t.Fatalf("it took %s", took)
	}
	if !strings.Contains(r.stderr, "linked to the runner laptop of ci_test as box-1") ||
		!strings.Contains(r.stderr, "the runner was withdrawn: this computer takes no more of its work") {
		t.Fatalf("it said:\n%s", r.stderr)
	}
	real := realPath(t, dir)
	hellos := h.api.RunnerHellos()
	if len(hellos) != 1 {
		t.Fatalf("hellos: %+v", hellos)
	}
	if hl := hellos[0]; hl.Computer != "box-1" || hl.OS != runtime.GOOS || hl.Arch != runtime.GOARCH || hl.Home != real ||
		hl.Version != api.Version || hl.CPUs < 1 || hl.MemoryMB <= 0 || hl.DiskFreeMB <= 0 {
		t.Fatalf("hello: %+v", hl)
	}
	for _, rq := range h.api.Requests() {
		if rq.Path == "/v1/ci/runners/link" && rq.Header.Get("Authorization") != "Bearer "+testRunnerToken {
			t.Fatalf("the link was opened with another key")
		}
	}
	by := runnerAnswersByID(t, h.api.RunnerAnswers()[0])
	if len(by) != len(asks) {
		t.Fatalf("%d answers to %d asks: %+v", len(by), len(asks), by)
	}
	if a := by[1]; a.Write == nil || !a.Write.OK || a.Error != "" {
		t.Fatalf("write: %+v", a)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sub", "hello.txt")); err != nil || string(b) != "hi there" {
		t.Fatalf("the file written holds %q (%v)", b, err)
	}
	if a := by[2]; a.Read == nil || !a.Read.Found || string(a.Read.Data) != "hi there" || a.Read.Size != 8 {
		t.Fatalf("read: %+v", a)
	}
	if a := by[3]; a.Read == nil || !a.Read.Found || string(a.Read.Data) != "th" || a.Read.Size != 8 {
		t.Fatalf("read from 3: %+v", a)
	}
	if a := by[4]; a.Read == nil || a.Read.Found || a.Error != "" {
		t.Fatalf("a missing file: %+v", a)
	}
	want := strings.Join([]string{real, filepath.Join(real, ".wm-ci", "state"), real, filepath.Join(real, ".wm-ci", "tmp")}, "|")
	if a := by[5]; a.Exec == nil || a.Exec.Code == nil || *a.Exec.Code != 3 || a.Exec.Stdout != want || a.Exec.Stderr != "oops\n" {
		t.Fatalf("exec: %+v, want stdout %q", a.Exec, want)
	}
	if a := by[6]; a.Exec == nil || a.Exec.Stdout != "none gone yes\n" {
		t.Fatalf("a command given no token, nor the person's own variables: %+v", a.Exec)
	}
	if a := by[7]; a.Exec == nil || a.Exec.Stdout != testRunnerToken+"\n" {
		t.Fatalf("a command given the token: %+v", a.Exec)
	}
	for _, id := range []uint64{8, 9, 10, 11} {
		if a := by[id]; a.Error != "that path leaves the runner's folder" || a.Read != nil || a.Write != nil {
			t.Fatalf("ask %d, out of the folder: %+v", id, a)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "planted")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file was written outside the folder (%v)", err)
	}
	if a := by[12]; !strings.Contains(a.Error, "did not end in 500ms") {
		t.Fatalf("a command over its time: %+v", a)
	}
	if a := by[13]; !strings.HasPrefix(a.Error, "it could not be run") {
		t.Fatalf("a command that is not there: %+v", a)
	}
	if a := by[14]; !strings.HasPrefix(a.Error, "an ask this computer does not know") {
		t.Fatalf("an ask of nothing: %+v", a)
	}
	if a := by[15]; a.Exec == nil || a.Exec.Code == nil || *a.Exec.Code != 128+int(syscall.SIGTERM) {
		t.Fatalf("a command a signal ended: %+v", a.Exec)
	}
	for _, p := range []string{".wm-ci/tmp", ".wm-ci/link.lock"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

// waitGone waits for a process to be gone - not even ended and unseen by its parent.
func waitGone(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("process %d was left running", pid)
}

func readPid(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 {
		t.Fatalf("%s holds %q", file, b)
	}
	return pid
}

func TestCIRunnerEndsAllItStartedWhenAsked(t *testing.T) {
	dir := t.TempDir()
	// a process left in its command's group, its parent gone
	asks := []api.RunnerAsk{runnerSh(1, `nohup sleep 300 > /dev/null 2>&1 < /dev/null & echo $! > grouped.pid`)}
	files := []string{"grouped.pid"}
	if runtime.GOOS == "linux" {
		// and one left in a session of its own, as a run's steps are, its parent gone too (found on Linux alone: on macOS
		// nothing takes in what its parent left)
		asks = append(asks, runnerSh(2, `python3 -c 'import os, time; os.setsid(); open("alone.pid", "w").write(str(os.getpid())); time.sleep(300)' > /dev/null 2>&1 < /dev/null &
for i in $(seq 200); do [ -s alone.pid ] && exit 0; sleep 0.05; done; exit 1`))
		files = append(files, "alone.pid")
	}
	// and one in a session of its own whose parent stays, in its command's group, as a run's steps are below the program that
	// runs them: the script waits for it, and the command leaves the script behind
	script := `python3 -c 'import os, time; os.setsid(); open("deep.pid", "w").write(str(os.getpid())); time.sleep(300)' &
echo $$ > keeper.pid
wait
`
	asks = append(asks, api.RunnerAsk{ID: 3, Write: &api.RunnerWrite{Path: "deep.sh", Data: []byte(script)}},
		runnerSh(4, `nohup sh deep.sh > /dev/null 2>&1 < /dev/null &
for i in $(seq 200); do [ -s deep.pid ] && exit 0; sleep 0.05; done; exit 1`))
	files = append(files, "keeper.pid", "deep.pid")
	asks = append(asks, api.RunnerAsk{ID: 9, Stop: &struct{}{}})
	h := newRunnerHarness(t, fakeapi.RunnerLink{Asks: asks, Bye: runnerWithdrawn})
	h.wm("", "ci", "runner", "--dir", dir).must(t, 0)
	by := runnerAnswersByID(t, h.api.RunnerAnswers()[0])
	for _, ask := range asks {
		if a := by[ask.ID]; ask.Exec != nil && (a.Exec == nil || a.Exec.Code == nil || *a.Exec.Code != 0) || ask.Write != nil && a.Write == nil {
			t.Fatalf("ask %d: %+v", ask.ID, a)
		}
	}
	if a := by[9]; a.Stop == nil || a.Stop.Ended != len(files) {
		t.Fatalf("stop: %+v, want %d ended", a, len(files))
	}
	for _, f := range files {
		waitGone(t, readPid(t, filepath.Join(dir, f)))
	}
}

func TestCIRunnerEndsWhatItStartedAsItStops(t *testing.T) {
	dir := t.TempDir()
	// its last word comes as a command it started still runs, with a process of its own left behind
	h := newRunnerHarness(t, fakeapi.RunnerLink{Together: []api.RunnerAsk{
		runnerSh(1, `nohup sleep 300 > /dev/null 2>&1 < /dev/null & echo $! > left.pid; exit 0`),
	}, Bye: runnerWithdrawn})
	h.wm("", "ci", "runner", "--dir", dir).must(t, 0)
	waitGone(t, readPid(t, filepath.Join(dir, "left.pid")))
}

func TestCIRunnerLinksAgainUntilItsRunnerIsWithdrawn(t *testing.T) {
	dir := t.TempDir()
	h := newRunnerHarness(t,
		fakeapi.RunnerLink{Asks: []api.RunnerAsk{runnerSh(1, "echo one")}, Bye: &api.RunnerBye{Code: api.RunnerByeEnded, Words: "the runner's link ended"}},
		fakeapi.RunnerLink{}, // (dropped with no word)
		fakeapi.RunnerLink{Asks: []api.RunnerAsk{runnerSh(1, "echo two")}, Bye: runnerWithdrawn},
	)
	r := h.wm("", "ci", "runner", "--dir", dir).must(t, 0)
	hellos := h.api.RunnerHellos()
	if len(hellos) != 3 || hellos[0].Computer == "" || hellos[1].Computer != hellos[0].Computer || hellos[2].Computer != hellos[0].Computer {
		t.Fatalf("hellos: %+v", hellos)
	}
	answers := h.api.RunnerAnswers()
	if len(answers) != 3 || len(answers[0]) != 1 || answers[0][0].Exec.Stdout != "one\n" || len(answers[2]) != 1 || answers[2][0].Exec.Stdout != "two\n" {
		t.Fatalf("answers: %+v", answers)
	}
	for _, said := range []string{"the link ended (the runner's link ended); linking again", "linked again", "takes no more of its work"} {
		if !strings.Contains(r.stderr, said) {
			t.Fatalf("it did not say %q:\n%s", said, r.stderr)
		}
	}
}

func TestCIRunnerStopsWhereItIsNotToLinkAgain(t *testing.T) {
	for _, c := range []struct {
		name  string
		link  fakeapi.RunnerLink
		token string
		said  string
	}{
		{"replaced", fakeapi.RunnerLink{Refuse: &api.RunnerBye{Code: api.RunnerByeReplaced, Words: "the computer linked again"}}, testRunnerToken,
			"give each its own --id"},
		{"hello", fakeapi.RunnerLink{Refuse: &api.RunnerBye{Code: api.RunnerByeHello, Words: "say the computer's own id"}}, testRunnerToken,
			"say the computer's own id"},
		{"token", fakeapi.RunnerLink{}, "wmcr_" + strings.Repeat("9", 32), "this token is not known"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newRunnerHarness(t, c.link)
			h.env[envRunnerToken] = c.token
			r := h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 1)
			if !strings.Contains(r.stderr, c.said) {
				t.Fatalf("it said:\n%s", r.stderr)
			}
		})
	}
}

// wm ci runner takes its token from WM_CI_RUNNER_TOKEN, or from the first line of the file --token-file names - never from a word
// of its command line, where every user of the computer can read it. Given none, or one that is no runner's token, it says how to
// give one and calls nothing; and it never says what a file it was given holds.
func TestCIRunnerSaysWhatItNeeds(t *testing.T) {
	h := newRunnerHarness(t)
	apiKey := "ak_live_" + strings.Repeat("abcd", 10)
	files := t.TempDir()
	file := func(name, text string) string {
		p := filepath.Join(files, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	empty, key := file("empty", "\n"+testRunnerToken+"\n"), file("key", apiKey+"\n"+testRunnerToken+"\n")
	for _, c := range []struct {
		env  string
		args []string
		code int
		said string
	}{
		{"", nil, 2, "give the runner's token in WM_CI_RUNNER_TOKEN, or on the first line of a file named by --token-file - never on the command line"},
		{"", []string{"--token", testRunnerToken}, 2, "no flag -token here"},
		{apiKey, nil, 2, "WM_CI_RUNNER_TOKEN holds no runner's token: a runner's token begins wmcr_"},
		{"", []string{"--token-file", filepath.Join(files, "missing")}, 1, "the runner's token could not be read"},
		{"", []string{"--token-file", empty}, 2, empty + " holds no token on its first line"},
		{testRunnerToken, []string{"--token-file", key}, 2, "the first line of " + key + " is no runner's token"},
		{testRunnerToken, []string{"--id", "box 1"}, 2, "--id is letters, digits"},
		{testRunnerToken, []string{"extra"}, 2, "too many words: extra"},
	} {
		h.env[envRunnerToken] = c.env
		r := h.wm("", append([]string{"ci", "runner", "--dir", t.TempDir()}, c.args...)...).must(t, c.code)
		if !strings.Contains(r.stderr, c.said) || strings.Contains(r.stderr, apiKey) || strings.Contains(r.stderr, testRunnerToken) {
			t.Fatalf("%v: it said:\n%s", c.args, r.stderr)
		}
	}
	if rq := h.api.Requests(); len(rq) != 0 {
		t.Fatalf("a runner with no token to link with called the API: %+v", rq)
	}
}

// The token's file is read for its first line alone, trimmed - ended as Windows ends a line, too - and its token is the one that
// links, not one WM_CI_RUNNER_TOKEN holds beside it. What the runner says never shows the token.
func TestCIRunnerTakesItsTokenFromAFile(t *testing.T) {
	h := newRunnerHarness(t, fakeapi.RunnerLink{Bye: runnerWithdrawn})
	h.env[envRunnerToken] = "wmcr_" + strings.Repeat("9", 32)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("  "+testRunnerToken+" \r\nnot read\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := h.wm("", "ci", "runner", "--token-file", file, "--dir", t.TempDir()).must(t, 0)
	if !strings.Contains(r.stderr, "takes no more of its work") || strings.Contains(r.stdout+r.stderr, testRunnerToken) {
		t.Fatalf("it said:\n%s%s", r.stdout, r.stderr)
	}
	links := 0
	for _, rq := range h.api.Requests() {
		if rq.Path == "/v1/ci/runners/link" {
			links++
			if rq.Header.Get("Authorization") != "Bearer "+testRunnerToken {
				t.Fatalf("the link was opened with another token")
			}
		}
	}
	if links != 1 {
		t.Fatalf("%d links opened", links)
	}
}

// The runner's own token never reaches a command it runs for a share. Started as a person starts it, the token in
// WM_CI_RUNNER_TOKEN in its own environment, it gives no command that variable, nor the token in any other - but the one its ask
// gives the token, to fetch the repository's code with, which has it as WM_RUNNER_TOKEN alone.
func TestCIRunnerGivesNoCommandItsOwnToken(t *testing.T) {
	// (in this program's own environment, as wm is started with it: a command's environment is made from it)
	t.Setenv(envRunnerToken, testRunnerToken)
	h := newRunnerHarness(t, fakeapi.RunnerLink{Asks: []api.RunnerAsk{
		{ID: 1, Exec: &api.RunnerExec{Cmd: []string{"env"}}},
		{ID: 2, Exec: &api.RunnerExec{Cmd: []string{"sh", "-c", `echo "${WM_CI_RUNNER_TOKEN:-none} $GIVEN"`}, Env: map[string]string{"GIVEN": "yes"}}},
		{ID: 3, Exec: &api.RunnerExec{Cmd: []string{"env"}, Token: true}},
	}, Bye: runnerWithdrawn})
	r := h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 0)
	by := runnerAnswersByID(t, h.api.RunnerAnswers()[0])
	if a := by[1]; a.Exec == nil || a.Exec.Code == nil || *a.Exec.Code != 0 || !strings.Contains(a.Exec.Stdout, "HOME=") ||
		strings.Contains(a.Exec.Stdout, testRunnerToken) || strings.Contains(a.Exec.Stdout, envRunnerToken) {
		t.Fatalf("a command's environment: %+v", a)
	}
	if a := by[2]; a.Exec == nil || a.Exec.Stdout != "none yes\n" {
		t.Fatalf("a shell's: %+v", a)
	}
	a := by[3]
	if a.Exec == nil || strings.Contains(a.Exec.Stdout, envRunnerToken) || strings.Count(a.Exec.Stdout, testRunnerToken) != 1 ||
		!slices.Contains(strings.Split(a.Exec.Stdout, "\n"), "WM_RUNNER_TOKEN="+testRunnerToken) {
		t.Fatalf("the command given the token to fetch with: %+v", a)
	}
	if strings.Contains(r.stdout+r.stderr, testRunnerToken) {
		t.Fatalf("it showed its token:\n%s%s", r.stdout, r.stderr)
	}
}

func TestCIRunnerTakesItsFolderAlone(t *testing.T) {
	dir := t.TempDir()
	folder, err := runnerFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	release, err := runnerLock(filepath.Join(folder, filepath.FromSlash(runnerLockFile)))
	if err != nil {
		t.Fatal(err)
	}
	h := newRunnerHarness(t, fakeapi.RunnerLink{Bye: runnerWithdrawn})
	r := h.wm("", "ci", "runner", "--dir", dir).must(t, 1)
	if !strings.Contains(r.stderr, "another wm ci runner works in") {
		t.Fatalf("it said:\n%s", r.stderr)
	}
	release()
	h.wm("", "ci", "runner", "--dir", dir).must(t, 0)
}

func TestCIRunnerKeepsToolsInstalledInTheHomeFound(t *testing.T) {
	t.Setenv("CARGO_HOME", "")
	_ = os.Unsetenv("CARGO_HOME")
	h := newRunnerHarness(t,
		fakeapi.RunnerLink{Asks: []api.RunnerAsk{runnerSh(1, `echo "${CARGO_HOME:-unset}"`)}, Bye: runnerWithdrawn},
		fakeapi.RunnerLink{Asks: []api.RunnerAsk{runnerSh(1, `echo "${CARGO_HOME:-unset}"`)}, Bye: runnerWithdrawn},
	)
	home := h.env["HOME"]
	if err := os.MkdirAll(filepath.Join(home, ".cargo"), 0o755); err != nil {
		t.Fatal(err)
	}
	// a folder of its own: tools in the home are where they are
	h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 0)
	// the home itself: the home is a command's own, and its tools are found there
	h.wm("", "ci", "runner").must(t, 0)
	answers := h.api.RunnerAnswers()
	if got := answers[0][0].Exec.Stdout; got != filepath.Join(home, ".cargo")+"\n" {
		t.Fatalf("with a folder of its own, CARGO_HOME is %q", got)
	}
	if got := answers[1][0].Exec.Stdout; got != "unset\n" {
		t.Fatalf("in the home, CARGO_HOME is %q", got)
	}
}

// The API takes 24 MiB in one message from a computer, and ends the link on one more. An answer that would be more than
// runnerAnswerMost, under that, is cut - a command's output to the last of each of its streams - and one that is not goes whole;
// the most a command's streams keep, cut, and the most of a file read, as base64, fit under it.
func TestCIRunnerAnswersFitTheLink(t *testing.T) {
	const apiTakesMost = 24 << 20
	if runnerAnswerMost >= apiTakesMost {
		t.Fatalf("an answer of %d bytes is not under the %d the API takes in one message", runnerAnswerMost, apiTakesMost)
	}
	r := &runner{}
	small := api.RunnerAnswer{ID: 1, Exec: &api.RunnerExecAnswer{Stdout: "fine"}}
	if got := r.fit(small); got.Exec.Stdout != "fine" || got.Exec.Cut {
		t.Fatalf("a small answer was changed: %+v", got.Exec)
	}
	// (a byte JSON writes as six: one answer just under the most, and one just over it)
	fits := runnerAnswerMost/6 - 1<<10
	if got := r.fit(api.RunnerAnswer{ID: 2, Exec: &api.RunnerExecAnswer{Stdout: strings.Repeat("\x01", fits)}}); got.Exec.Cut ||
		len(got.Exec.Stdout) != fits {
		t.Fatalf("an answer that fits was cut to %d bytes", len(got.Exec.Stdout))
	}
	big := api.RunnerAnswer{ID: 3, Exec: &api.RunnerExecAnswer{Stdout: strings.Repeat("\x01", runnerAnswerMost/6) + "end", Stderr: "err"}}
	got := r.fit(big)
	b, err := json.Marshal(got)
	if err != nil || len(b) > runnerAnswerMost || !got.Exec.Cut || !strings.HasSuffix(got.Exec.Stdout, "end") || got.Exec.Stderr != "err" {
		t.Fatalf("a big answer: %d bytes, cut %v, err %v", len(b), got.Exec.Cut, err)
	}
	most := strings.Repeat("\x01", runnerOutputMost)
	if b, err := json.Marshal(r.fit(api.RunnerAnswer{ID: 4, Exec: &api.RunnerExecAnswer{Stdout: most, Stderr: most}})); err != nil ||
		len(b) > runnerAnswerMost {
		t.Fatalf("the most a command's streams keep, cut: %d bytes (%v)", len(b), err)
	}
	read := api.RunnerAnswer{ID: 5, Read: &api.RunnerReadAnswer{Found: true, Data: make([]byte, runnerReadMost), Size: 1 << 40}}
	if b, err := json.Marshal(r.fit(read)); err != nil || len(b) > runnerAnswerMost {
		t.Fatalf("the most of a file read: %d bytes (%v)", len(b), err)
	}
}

func TestCIRunnerKeepsTheLastOfACommandsOutput(t *testing.T) {
	tb := &tailBuffer{most: 10}
	for i := range 7 {
		_, _ = tb.Write([]byte(strconv.Itoa(i) + "abcd"))
	}
	if got, cut := tb.take(); got != "5abcd6abcd" || !cut {
		t.Fatalf("kept %q, cut %v", got, cut)
	}
	tb = &tailBuffer{most: 10}
	_, _ = tb.Write([]byte("short"))
	if got, cut := tb.take(); got != "short" || cut {
		t.Fatalf("kept %q, cut %v", got, cut)
	}
}
