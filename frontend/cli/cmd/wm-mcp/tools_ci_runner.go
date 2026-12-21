package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A runner asked for a CI repository (POST /v1/requests with kind runner): ask_for_ci_runner asks, as the hosted server's tool of
// the same name does, and answers the one command to run on the computer that is to do the work; start_ci_runner asks, and starts
// that command on this computer itself - wm ci runner, in the background - handing it the claim's code in its environment alone.
// The command waits for the person's approval on the dashboard's Requests page, takes the runner's token itself and links: the
// first computer that claims the code is the only one that can take the token. Neither the code nor the token is ever in
// start_ci_runner's answer, its log or a command line: the agent never holds the token, and on this computer only the runner's own
// process reads the code - never the key this server was started with, nor the person's settings this server reads its key from.

// What ask_for_ci_runner and start_ci_runner are given: the repository, the runner's name, and why.
type askCIRunnerArgs struct {
	Repo string `json:"repo"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

func (a *askCIRunnerArgs) check() error { return needCIRepo(a.Repo) }

func (a *askCIRunnerArgs) ask() api.CIRunnerAsk {
	return api.CIRunnerAsk{Repo: strings.TrimSpace(a.Repo), Name: strings.TrimSpace(a.Name), Why: a.Why}
}

// A runner asked for, as the hosted server asks: the API's answer - the ask, with its claim - and the one command to run, in the
// words both servers give (runnerAskNote).
func askForCIRunner(ctx context.Context, c *api.Client, a *askCIRunnerArgs) (any, error) {
	var raw json.RawMessage
	if _, err := c.AskCIRunner(api.KeepAnswer(ctx, &raw), a.ask()); err != nil {
		return nil, err
	}
	out, err := plain(raw, false)
	if err != nil {
		return nil, err
	}
	return dbWithNote(out, runnerAskNote(raw)), nil
}

// What comes next of a runner asked, in the words both servers give an agent (the hosted server's mcpRunnerAskNote): the one
// command to run on the computer that is to do the work, which waits for a person's approval on the dashboard's Requests page,
// and how wm is put there where it is not.
func runnerAskNote(raw []byte) string {
	var q struct {
		State string `json:"state"`
		Claim *struct {
			Command string `json:"command"`
		} `json:"claim"`
	}
	if json.Unmarshal(raw, &q) != nil || q.Claim == nil || q.Claim.Command == "" {
		return ""
	}
	waits := "it waits for your person's approval on the dashboard's Requests page, https://app.wheelmachine.ai/requests, then "
	if q.State == "approved" || q.State == "done" {
		waits = "it "
	}
	return "Run this once on the computer that is to do the work: " + q.Claim.Command + " - " + waits + "takes the runner's token " +
		"itself, keeps it in a file only that computer's user can read, and links; the token is never shown. The first computer that " +
		"runs it is the only one that can take the token, and your person sees its name on the Requests page. Where wm is not on that " +
		"computer, put it there first: curl -fsSL https://wheelmachine.ai/install.sh | sh"
}

// What start_ci_runner keeps from the runner it starts: a claim's code or a runner's token this server was started with, and the
// key it calls the API with.
var runnerEnvKept = []string{"WM_CI_RUNNER_CLAIM", "WM_CI_RUNNER_TOKEN", api.EnvAPIKey}

// A request's id, as the API makes them: the only form start_ci_runner makes a folder or a log of.
var requestIDWell = regexp.MustCompile(`^rq_[A-Za-z0-9]{1,64}$`)

// The folders start_ci_runner uses: under the home folder, each runner's own work folder - a runner's commands see it as their home,
// never the person's own - and under wm's own folder, beside the tokens wm keeps, each runner's log.
const (
	runnersWorkDir = "wm-ci-runners"
	runnersLogDir  = "ci-runners"
)

// The wm that start_ci_runner starts: the one beside this program, as the install puts them, else the one on PATH. A test sets its
// own.
var wmProgram = func() (string, error) {
	name := "wm"
	if runtime.GOOS == "windows" {
		name = "wm.exe"
	}
	if self, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(self), name); isProgram(p) {
			return p, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", &api.Error{Code: api.CodeUnavailable, Detail: "wm is not on this computer: put it there with " +
		"curl -fsSL https://wheelmachine.ai/install.sh | sh, or ask with ask_for_ci_runner and run its command where wm is"}
}

func isProgram(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// What start_ci_runner answers: the ask - never its claim - where its runner works and where what it does is written, and what
// comes next.
type startedRunner struct {
	Request    string          `json:"request"`
	State      string          `json:"state"`
	WaitingOn  json.RawMessage `json:"waiting_on"`
	Repo       string          `json:"repo"`
	CIRepo     string          `json:"ci_repo"`
	RunnerName string          `json:"runner_name"`
	Folder     string          `json:"folder"`
	Log        string          `json:"log"`
	Note       string          `json:"note"`
}

// A runner asked for, and started on this computer: wm ci runner, in the background and on its own, the claim's code in its
// environment alone (WM_CI_RUNNER_CLAIM), working in a folder of its own and writing what it does to a log only this
// computer's user reads. It waits for the approval, takes the runner's token itself, links, and keeps working once this server
// ends. Nothing is asked where it could not be started here: no wm, or a system a runner does not run on.
func startCIRunner(ctx context.Context, c *api.Client, a *askCIRunnerArgs) (any, error) {
	if !runnerRunsHere() {
		return nil, &api.Error{Code: api.CodeUnavailable, Detail: "a runner works on Linux and macOS: on this computer, ask with " +
			"ask_for_ci_runner and run its command on one of those, or in WSL"}
	}
	wm, err := wmProgram()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, &api.Error{Code: api.CodeUnavailable, Detail: "this computer's home folder is not known: ask with ask_for_ci_runner and run its command"}
	}
	config, err := api.ConfigPath(os.Getenv)
	if err != nil {
		return nil, &api.Error{Code: api.CodeUnavailable, Detail: err.Error()}
	}
	logs := filepath.Join(filepath.Dir(config), runnersLogDir)
	for _, d := range []string{logs, filepath.Join(home, runnersWorkDir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, &api.Error{Code: api.CodeUnavailable, Detail: "a folder for the runner could not be made: " + err.Error()}
		}
	}
	var raw json.RawMessage
	q, err := c.AskCIRunner(api.KeepAnswer(ctx, &raw), a.ask())
	if err != nil {
		return nil, err
	}
	if !requestIDWell.MatchString(q.ID) {
		// (the ask's id names its folder and its log: one that is no request's id is never made a path)
		return nil, &api.Error{Code: api.CodeInternal, Detail: "the API answered the ask with no request's id: take it back on the " +
			"dashboard's Requests page, https://app.wheelmachine.ai/requests"}
	}
	if q.Claim == nil || !strings.HasPrefix(q.Claim.Code, "wmcc_") {
		return nil, &api.Error{Code: api.CodeInternal, Detail: "the API answered the ask " + q.ID + " with no claim: take it back and ask again"}
	}
	folder := filepath.Join(home, runnersWorkDir, q.ID)
	log := filepath.Join(logs, q.ID+".log")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, &api.Error{Code: api.CodeUnavailable, Detail: "the runner's folder could not be made: " + err.Error()}
	}
	if err := startRunner(wm, folder, log, q.Claim.Code); err != nil {
		return nil, &api.Error{Code: api.CodeUnavailable, Detail: "the runner of the ask " + q.ID + " could not be started here (" + err.Error() +
			"): take the ask back on the dashboard's Requests page, and ask with ask_for_ci_runner to run its command on a computer where wm runs"}
	}
	var view struct {
		WaitingOn json.RawMessage `json:"waiting_on"`
	}
	_ = json.Unmarshal(raw, &view)
	out := startedRunner{Request: q.ID, State: q.State, WaitingOn: view.WaitingOn, Repo: deref(q.Repo), CIRepo: deref(q.CIRepo),
		RunnerName: deref(q.RunnerName), Folder: folder, Log: log}
	waits := "it waits for your person's approval on the dashboard's Requests page, https://app.wheelmachine.ai/requests, then "
	if q.State == "approved" || q.State == "done" {
		waits = "it "
	}
	out.Note = "Started on this computer, in the background: " + waits + "takes the runner's token itself and links - the token is " +
		"never shown. It works in the folder named here, writes what it does to the log named here, and goes on once this server " +
		"ends; list_ci_runners shows the runner once it is made, and this computer once it is linked."
	if len(out.WaitingOn) == 0 {
		out.WaitingOn = json.RawMessage("null")
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// The runner started: its program with its folder, the claim's code in its environment alone, what it says appended to its log,
// and nothing read from this server's own input. It is a process of its own, in a session of its own, so that it goes on once
// this server ends; this server takes its end where it ends first, and leaves it otherwise.
func startRunner(wm, folder, log, code string) error {
	out, err := os.OpenFile(log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := out.Chmod(0o600); err != nil {
		return err
	}
	cmd := exec.Command(wm, "ci", "runner", "--dir", folder)
	cmd.Dir = folder
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, out, out
	env := []string{}
	for _, e := range os.Environ() {
		// (an earlier code, or a runner's token, this server was started with, is not this runner's; nor is its key, which the
		// runner needs none of - it claims with the code - and which no step it runs is to find in its environment)
		if name, _, _ := strings.Cut(e, "="); !slices.Contains(runnerEnvKept, name) {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "WM_CI_RUNNER_CLAIM="+code)
	apart(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
