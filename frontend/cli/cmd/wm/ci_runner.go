package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci runner: this computer linked to a CI repository's runner of the person's own (contracts/openapi.yaml, linkCIRunner), taking
// shares of its runs' steps for as long as it stays linked. It does only what the link asks - a command run in its folder, a file
// of its folder read or written, all it started ended - and asks nothing of the API but its link and its repository's code.

const ciRunnerAbout = "Link this computer to a CI repository's runner of your own: the repository's runs give it a share of their " +
	"steps at a time, for as long as it stays linked. Make the runner first with wm ci runners add <repo>, which shows its token " +
	"once. Give the token here in " + envRunnerToken + ", or on the first line of a file named by --token-file - never on the " +
	"command line, where anyone on this computer can read it. Or, for a runner asked for (wm ci runners ask, or an agent's ask), " +
	"give the ask's code in " + envRunnerClaim + " - " + envRunnerClaim + "=<code> wm ci runner - or on the first line of a " +
	"file named by --claim-file (--claim takes it too, where anyone on this computer can read it): it waits for a person to " +
	"approve the ask on the dashboard's Requests page, takes the runner's token once, keeps it in a file only you can read under " +
	"wm's own folder, and links with it - the token is never shown. The first computer that claims the code is the only one that " +
	"can take the token, and the Requests page names it. The computer needs git and Python 3. It works in your home folder, " +
	"as a computer made for it does: on a computer you use yourself, give it a folder of its own with --dir. Commands it runs see " +
	"that folder as their home, and none of this program's environment but where programs are, the language and the time zone, " +
	"a proxy and where tools are installed. It links again by itself when its link drops, and stops when the runner is withdrawn. " +
	"Ctrl-C stops it, and what it started is ended. Linux and macOS."

const (
	// the environment variable that holds the runner's token, where --token-file names no file
	envRunnerToken = "WM_CI_RUNNER_TOKEN"
	// the most of a token's file read for its first line
	runnerTokenFileMost = 4 << 10
	// the folders and files of the folder the runs' commands use: the runs' own (its state, its temporary files), and this
	// program's mark that a runner works there
	runnerOwnDir   = ".wm-ci"
	runnerLockFile = ".wm-ci/link.lock"
	// a command's output kept, each of its two streams, at most: its last part
	runnerOutputMost = 8 << 20
	// a file read over the link at most, in one answer: its data goes as base64, 4/3 of its size, so 16 MiB of the answer - room
	// left under the 24 MiB the API takes in one message
	runnerReadMost = 12 << 20
	// an answer sent over the link at most: the API takes 24 MiB in one message, and this leaves room under it (fit cuts a
	// command's answer that would be more)
	runnerAnswerMost = 20 << 20
	// how long a command may run where its ask says nothing, and the longest any may
	runnerExecDefault = 10 * time.Minute
	runnerExecLongest = 24 * time.Hour
	// how long a link may take to open
	runnerOpenWithin = 30 * time.Second
	// the longest wait between tries to link
	runnerWaitMost = time.Minute
)

func (a *app) ciRunner(ctx context.Context, args []string) error {
	fs := a.flags("ci runner", "wm ci runner [--token-file <file> | --claim-file <file>] [--dir <folder>] [--id <name>]", ciRunnerAbout)
	tokenFile := fs.String("token-file", "", "a `file` whose first line is the runner's token (wmcr_...), read in place of "+envRunnerToken)
	claim := fs.String("claim", "", "the `code` (wmcc_...) of a runner asked for: wait for its approval, then take its token once and link "+
		"(where anyone on this computer can read it: "+envRunnerClaim+" or --claim-file keep it to you)")
	claimFile := fs.String("claim-file", "", "a `file` whose first line is the code of a runner asked for, read in place of --claim and "+
		envRunnerClaim)
	dir := fs.String("dir", "", "the folder it works in (your home folder when left out)")
	id := fs.String("id", "", "this computer's name among the runner's computers: letters, digits, '.', '_' and '-' (its host's\nname and a few letters when left out)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 0, ""); err != nil {
		return err
	}
	code, err := a.runnerClaimCode(*claim, *claimFile)
	if err != nil {
		return err
	}
	if code != "" && *tokenFile != "" {
		return usagef("give the runner's token with --token-file, or the code of a runner asked for in " + envRunnerClaim +
			" or with --claim-file: not both")
	}
	if code != "" {
		// (a runner asked for: its token claimed once it is approved, kept in a file of its own, and read from there as
		// --token-file reads one - ci_runner_claim.go)
		if *tokenFile, err = a.claimRunner(ctx, code); err != nil {
			return err
		}
	}
	tok, err := a.runnerToken(*tokenFile)
	if err != nil {
		return err
	}
	procs, err := newRunnerProcs()
	if err != nil {
		return err
	}
	defer procs.close()
	if sigs := runnerStopSignals(); len(sigs) > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, sigs...)
		defer stop()
	}
	home := a.getenv("HOME")
	if home == "" {
		if home, err = os.UserHomeDir(); err != nil {
			return errors.New("this computer's home folder is not known: say a folder with --dir")
		}
	}
	folder := home
	if *dir != "" {
		folder = *dir
	}
	if folder, err = runnerFolder(folder); err != nil {
		return err
	}
	name := *id
	if name == "" {
		name = runnerOwnID()
	} else if !runnerIDWell(name) {
		return usagef("--id is letters, digits, '.', '_' and '-', up to 64 of them")
	}
	release, err := runnerLock(filepath.Join(folder, filepath.FromSlash(runnerLockFile)))
	if err != nil {
		return err
	}
	defer release()
	opts := []api.Option{api.WithBaseURL(api.BaseURL(a.getenv)), api.WithKey(tok), api.WithUserAgent("wm/" + api.Version)}
	c, err := api.New(append(opts, a.options...)...)
	if err != nil {
		return err
	}
	r := &runner{a: a, c: c, procs: procs, folder: folder, home: home, token: tok, id: name}
	return r.run(ctx)
}

// The runner's token: the first line of the file --token-file names, else what WM_CI_RUNNER_TOKEN holds. It is never a word of
// the command line, which every user of the computer can read in its list of processes; and the commands the runner runs are
// not given the variable (runnerEnvKept).
func (a *app) runnerToken(file string) (string, error) {
	if file == "" {
		switch tok := strings.TrimSpace(a.getenv(envRunnerToken)); {
		case tok == "":
			return "", usagef("give the runner's token in %s, or on the first line of a file named by --token-file - never on the "+
				"command line, where anyone on this computer can read it", envRunnerToken)
		case !strings.HasPrefix(tok, "wmcr_"):
			return "", usagef("%s holds no runner's token: a runner's token begins wmcr_, and an API key is not one", envRunnerToken)
		default:
			return tok, nil
		}
	}
	f, err := os.Open(file)
	if err != nil {
		return "", fmt.Errorf("the runner's token could not be read: %w", err)
	}
	defer f.Close()
	// (its first line alone, and nothing past it read: the file may be a pipe, or far longer than a token)
	line, err := bufio.NewReader(io.LimitReader(f, runnerTokenFileMost)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("the runner's token could not be read: %w", err)
	}
	switch tok := strings.TrimSpace(line); {
	case tok == "":
		return "", usagef("%s holds no token on its first line: put the runner's token there, as wm ci runners add showed it", file)
	case !strings.HasPrefix(tok, "wmcr_"):
		return "", usagef("the first line of %s is no runner's token: a runner's token begins wmcr_, and an API key is not one", file)
	default:
		return tok, nil
	}
}

// A runner's computer at work: the link it keeps, and what it runs for it.
type runner struct {
	a      *app
	c      *api.Client
	procs  runnerProcs
	folder string // where it works, its links followed
	home   string // the person's own home folder
	token  string
	id     string
}

// The folder made where it is not, and said with its links followed: every path the API names is checked against it.
func runnerFolder(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(abs, runnerOwnDir), 0o755); err != nil {
		return "", fmt.Errorf("its folder could not be made: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return real, nil
}

// This computer's own id where none is said: its host's name, kept to the letters an id may hold, and a few of its own, so that
// two computers of the same name - sandboxes made from one template - are two.
func runnerOwnID() string {
	host, _ := os.Hostname()
	host = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, host)
	host = strings.Trim(host, "-.")
	if len(host) > 48 {
		host = host[:48]
	}
	if host == "" {
		host = "computer"
	}
	var b [3]byte
	_, _ = rand.Read(b[:])
	return host + "-" + hex.EncodeToString(b[:])
}

func runnerIDWell(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// Linked, kept linked, and linked again where its link drops, until the runner is withdrawn, the computer is replaced, or ctx
// ends; what it started is ended each time its link ends, as its runs then give that work to other computers.
func (r *runner) run(ctx context.Context) error {
	wait := time.Duration(0)
	linkedOnce := false
	for {
		if wait > 0 {
			select {
			case <-ctx.Done():
				return r.stopped()
			case <-time.After(wait):
			}
		}
		open, cancel := context.WithTimeout(ctx, runnerOpenWithin)
		link, err := r.c.LinkCIRunner(open, r.hello())
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return r.stopped()
			}
			var ae *api.Error
			var bye *api.RunnerByeError
			switch {
			case errors.As(err, &bye):
				if bye.Bye.Code != api.RunnerByeFull {
					return r.byeEnd(bye.Bye)
				}
				wait = runnerWaitMost
				r.say("%s; trying again in %s", bye.Bye.Words, wait)
				continue
			case errors.As(err, &ae) && ae.Status == 429:
				wait = max(ae.RetryAfter, time.Second)
			case errors.As(err, &ae) && ae.Status < 500:
				// the token is not taken, or the API offers no runner here: trying again changes nothing
				return err
			default:
				wait = min(max(2*wait, time.Second), runnerWaitMost)
			}
			r.say("could not link (%s); trying again in %s", runnerWords(err), wait.Round(time.Second))
			continue
		}
		w := link.Welcome
		if !linkedOnce {
			r.say("linked to the runner %s of %s as %s: waiting for its runs' work. Ctrl-C stops it.", w.Name, w.Repo, w.Computer)
			linkedOnce = true
		} else {
			r.say("linked again")
		}
		since := time.Now()
		bye, err := r.serve(ctx, link)
		r.procs.stopAll()
		if ctx.Err() != nil {
			return r.stopped()
		}
		if bye != nil && bye.Code != api.RunnerByeEnded && bye.Code != "" {
			if bye.Code != api.RunnerByeFull {
				return r.byeEnd(*bye)
			}
			wait = runnerWaitMost
			r.say("%s; trying again in %s", bye.Words, wait)
			continue
		}
		// a link that stood a while is linked again at once - but a moment apart from every other computer the API let go of
		// at once; one that dropped soon after it opened, after a longer wait each time
		if time.Since(since) >= runnerWaitMost {
			wait = time.Duration(mrand.Int64N(int64(time.Second)))
		} else {
			wait = min(max(2*wait, time.Second), runnerWaitMost)
		}
		why := "it dropped"
		if bye != nil {
			why = bye.Words
		} else if err != nil {
			why = runnerWords(err)
		}
		r.say("the link ended (%s); linking again", why)
	}
}

// The words a link's failure is said in.
func runnerWords(err error) string {
	var ae *api.Error
	if errors.As(err, &ae) {
		return or(ae.Detail, ae.Code)
	}
	return err.Error()
}

// The end of a runner the API will not take again: withdrawn, a clean end; any other, a failure.
func (r *runner) byeEnd(bye api.RunnerBye) error {
	if bye.Code == api.RunnerByeWithdrawn {
		r.say("%s: this computer takes no more of its work", or(bye.Words, "the runner was withdrawn"))
		return nil
	}
	if bye.Code == api.RunnerByeReplaced {
		return fmt.Errorf("%s: this computer's id (%s) was linked by another runner, so this one stops - give each its own --id", or(bye.Words, "linked again"), r.id)
	}
	return errors.New(or(bye.Words, "the link was refused"))
}

func (r *runner) stopped() error {
	r.say("stopped: what it started was ended")
	return nil
}

func (r *runner) say(format string, args ...any) {
	if r.a.quiet {
		return
	}
	fmt.Fprintf(r.a.stderr, "wm: "+format+"\n", args...)
}

// What the computer says of itself.
func (r *runner) hello() api.RunnerHello {
	return api.RunnerHello{Computer: r.id, Version: api.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runnerCPUs(),
		MemoryMB: runnerMemoryMB(), DiskFreeMB: runnerDiskFreeMB(r.folder), Home: r.folder}
}

// Each ask answered, each in its own goroutine, until the link ends: its last word, where the API said one.
func (r *runner) serve(ctx context.Context, link *api.RunnerLink) (*api.RunnerBye, error) {
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = link.Close()
		case <-done:
		}
	}()
	var asks sync.WaitGroup
	defer func() {
		// (what the asks still going started is ended by the caller; they then end soon, and are waited for a little)
		ended := make(chan struct{})
		go func() { asks.Wait(); close(ended) }()
		r.procs.stopAll()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
		}
	}()
	for {
		ask, err := link.Next()
		if err != nil {
			_ = link.Close()
			return nil, err
		}
		if ask.Bye != nil {
			_ = link.Close()
			return ask.Bye, nil
		}
		if ask.ID == 0 {
			continue
		}
		asks.Add(1)
		go func() {
			defer asks.Done()
			_ = link.Answer(r.fit(r.answer(ask)))
		}()
	}
}

// The answer to one ask.
func (r *runner) answer(ask api.RunnerAsk) api.RunnerAnswer {
	out := api.RunnerAnswer{ID: ask.ID}
	switch {
	case ask.Exec != nil:
		ans, err := r.exec(*ask.Exec)
		if err != nil {
			out.Error = err.Error()
		} else {
			out.Exec = ans
		}
	case ask.Read != nil:
		ans, err := r.read(*ask.Read)
		if err != nil {
			out.Error = err.Error()
		} else {
			out.Read = ans
		}
	case ask.Write != nil:
		if err := r.write(*ask.Write); err != nil {
			out.Error = err.Error()
		} else {
			out.Write = &api.RunnerWriteAnswer{OK: true}
		}
	case ask.Stop != nil:
		out.Stop = &api.RunnerStopAnswer{Ended: r.procs.stopAll()}
	default:
		out.Error = "an ask this computer does not know: wm may need to be brought up to date"
	}
	return out
}

// An answer kept within what the API takes in one message: a command's output that would not fit, cut to its last part.
func (r *runner) fit(ans api.RunnerAnswer) api.RunnerAnswer {
	if ans.Exec == nil {
		return ans
	}
	if b, err := json.Marshal(ans); err == nil && len(b) <= runnerAnswerMost {
		return ans
	}
	ex := *ans.Exec
	ex.Stdout, ex.Stderr, ex.Cut = tailOf(ex.Stdout, 1<<20), tailOf(ex.Stderr, 1<<20), true
	ans.Exec = &ex
	return ans
}

func tailOf(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return s[len(s)-most:]
}

// A command run in the folder, as this program's own user, with the environment runnerEnv gives it: how it ended, or why it
// could not be run or did not end in its time.
func (r *runner) exec(ex api.RunnerExec) (*api.RunnerExecAnswer, error) {
	if len(ex.Cmd) == 0 || ex.Cmd[0] == "" {
		return nil, errors.New("no command")
	}
	limit := runnerExecDefault
	if ex.TimeoutS > 0 {
		limit = min(time.Duration(ex.TimeoutS*float64(time.Second)), runnerExecLongest)
	}
	env, err := r.env(ex)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(ex.Cmd[0], ex.Cmd[1:]...)
	cmd.Dir = r.folder
	cmd.Env = env
	stdout, stderr := &tailBuffer{most: runnerOutputMost}, &tailBuffer{most: runnerOutputMost}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// (what it leaves running in the background with its output still open is not waited for long)
	cmd.WaitDelay = 5 * time.Second
	t0 := time.Now()
	if err := r.procs.start(cmd); err != nil {
		return nil, fmt.Errorf("it could not be run: %w", err)
	}
	var late bool
	var mu sync.Mutex
	timer := time.AfterFunc(limit, func() {
		mu.Lock()
		late = true
		mu.Unlock()
		r.procs.kill(cmd)
	})
	waitErr := cmd.Wait()
	timer.Stop()
	r.procs.waited(cmd)
	mu.Lock()
	wasLate := late
	mu.Unlock()
	if wasLate {
		return nil, fmt.Errorf("it did not end in %s, and was ended", limit)
	}
	var ee *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &ee) && !errors.Is(waitErr, exec.ErrWaitDelay) {
		return nil, waitErr
	}
	code := exitCodeOf(cmd.ProcessState)
	so, sc := stdout.take()
	se, ec := stderr.take()
	return &api.RunnerExecAnswer{Code: &code, Stdout: so, Stderr: se, MS: time.Since(t0).Milliseconds(), Cut: sc || ec}, nil
}

// The environment a command is given: of this program's own, only where programs are, the language and the time zone, a proxy
// and its certificates, and where tools are installed - no key or secret the person keeps in their environment reaches a run's
// code, nor WM_CI_RUNNER_TOKEN, which may hold the runner's own token - then the folder as its home, with its temporary files and
// the runs' state in it; what its ask gives; and the runner's token, as WM_RUNNER_TOKEN, where the ask says so, to fetch its
// repository's code with. Where the folder is not the person's home, tools installed in their home stay found there.
func (r *runner) env(ex api.RunnerExec) ([]string, error) {
	tmp := filepath.Join(r.folder, runnerOwnDir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	kept := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if ok && runnerEnvKept(k) {
			kept[k] = v
		}
	}
	if r.folder != r.home {
		for k, rel := range runnerToolHomes {
			if _, set := kept[k]; set {
				continue
			}
			p := filepath.Join(r.home, filepath.FromSlash(rel))
			if fi, err := os.Stat(p); err == nil && fi.IsDir() {
				if k == "GHCUP_INSTALL_BASE_PREFIX" {
					p = r.home // (ghcup's is the folder its .ghcup is in)
				}
				kept[k] = p
			}
		}
	}
	kept["HOME"] = r.folder
	kept["TMPDIR"] = tmp
	kept["WM_CI_STATE"] = filepath.Join(r.folder, runnerOwnDir, "state")
	for k, v := range ex.Env {
		if k != "" && !strings.ContainsAny(k, "=\x00") {
			kept[k] = v
		}
	}
	delete(kept, "WM_RUNNER_TOKEN")
	if ex.Token {
		kept["WM_RUNNER_TOKEN"] = r.token
	}
	env := make([]string, 0, len(kept))
	for k, v := range kept {
		env = append(env, k+"="+v)
	}
	return env, nil
}

// The variables of this program's own environment a command is given.
func runnerEnvKept(k string) bool {
	switch k {
	case "PATH", "LANG", "LANGUAGE", "TZ", "USER", "LOGNAME", "SHELL",
		"http_proxy", "https_proxy", "no_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "GIT_SSL_CAINFO",
		"JAVA_HOME", "GOROOT", "ANDROID_HOME", "ANDROID_SDK_ROOT", "DOTNET_ROOT", "DOCKER_HOST", "XDG_RUNTIME_DIR",
		"GOMODCACHE", "PNPM_HOME":
		return true
	}
	if strings.HasPrefix(k, "LC_") {
		return true
	}
	_, tool := runnerToolHomes[k]
	return tool
}

// Where tools installed in a person's home keep themselves, by the variable that says so, from the home: given to a command where
// the variable is not set and the folder is there, as a command's home is not the person's.
var runnerToolHomes = map[string]string{
	"CARGO_HOME": ".cargo", "RUSTUP_HOME": ".rustup", "GOPATH": "go", "PYENV_ROOT": ".pyenv", "RBENV_ROOT": ".rbenv",
	"NVM_DIR": ".nvm", "VOLTA_HOME": ".volta", "ASDF_DATA_DIR": ".asdf", "SDKMAN_DIR": ".sdkman", "BUN_INSTALL": ".bun",
	"DENO_INSTALL": ".deno", "CABAL_DIR": ".cabal", "STACK_ROOT": ".stack", "GHCUP_INSTALL_BASE_PREFIX": ".ghcup",
	"ELAN_HOME": ".elan", "OPAMROOT": ".opam", "MISE_DATA_DIR": ".local/share/mise", "GRADLE_USER_HOME": ".gradle",
}

// The file a path the API names is, in the folder: refused where it leaves the folder - by "..", by a path from the root, or
// by a link in it that points out.
func (r *runner) under(rel string) (string, error) {
	refused := errors.New("that path leaves the runner's folder")
	if rel == "" || strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", refused
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", refused
	}
	p := filepath.Join(r.folder, clean)
	// the deepest part of it that is there, its links followed, must still be in the folder
	have, rest := p, ""
	for {
		if _, err := os.Lstat(have); err == nil {
			break
		}
		parent := filepath.Dir(have)
		if parent == have {
			return "", refused
		}
		rest = filepath.Join(filepath.Base(have), rest)
		have = parent
	}
	real, err := filepath.EvalSymlinks(have)
	if err != nil || !within(r.folder, filepath.Join(real, rest)) {
		return "", refused
	}
	return p, nil
}

// Whether path is folder or under it.
func within(folder, path string) bool {
	back, err := filepath.Rel(folder, path)
	return err == nil && back != ".." && !strings.HasPrefix(back, ".."+string(filepath.Separator)) && !filepath.IsAbs(back)
}

// A file of the folder read: from the byte asked on, as much as asked and the link takes; not found where it is not there.
func (r *runner) read(rd api.RunnerRead) (*api.RunnerReadAnswer, error) {
	p, err := r.under(rd.Path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &api.RunnerReadAnswer{Found: false}, nil
		}
		return nil, fmt.Errorf("it could not be read: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return &api.RunnerReadAnswer{Found: false}, nil
	}
	size := fi.Size()
	from := min(max(rd.From, 0), size)
	most := int64(runnerReadMost)
	if rd.Most > 0 {
		most = min(rd.Most, most)
	}
	data := make([]byte, min(size-from, most))
	n, err := f.ReadAt(data, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("it could not be read: %w", err)
	}
	return &api.RunnerReadAnswer{Found: true, Data: data[:n], Size: size}, nil
}

// A file of the folder written whole, its folders made: never seen half written, as it is written beside and then put in its
// place.
func (r *runner) write(wr api.RunnerWrite) error {
	p, err := r.under(wr.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("its folder could not be made: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".wm-writing-*")
	if err != nil {
		return fmt.Errorf("it could not be written: %w", err)
	}
	_, err = f.Write(wr.Data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("it could not be written: %w", err)
	}
	return nil
}

// tailBuffer keeps the last `most` bytes written to it, and whether any were let go.
type tailBuffer struct {
	mu   sync.Mutex
	most int
	buf  []byte
	cut  bool
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	// (let go of in halves, not at each write: what is kept is copied once each time it doubles)
	if len(t.buf) > 2*t.most {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.most:]...)
		t.cut = true
	}
	return len(p), nil
}

func (t *tailBuffer) take() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.buf) > t.most {
		return string(t.buf[len(t.buf)-t.most:]), true
	}
	return string(t.buf), t.cut
}

// The processes a runner starts, kept so that they and all they left running can be ended (ci_runner_posix.go).
type runnerProcs interface {
	// start starts a command in a process group of its own
	start(cmd *exec.Cmd) error
	// waited says a command started was waited for
	waited(cmd *exec.Cmd)
	// kill ends a command and its process group at once
	kill(cmd *exec.Cmd)
	// stopAll ends everything the runner started, and all of it left running: how many processes
	stopAll() int
	close()
}
