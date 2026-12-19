package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm code search | run | runs | stop: Code Mode, one short program run beside the API (the Code Mode page of the docs). They sit under
// `wm code` with the code hosts' own commands, which share none of their words.

const codeModeHelp = `
Code Mode - one short TypeScript program that does many things at once, run beside the API:

  search [words]                              the typed calls that match the words, best first; with none, the namespaces of wm
  run <file.ts | ->                           run a program (the body of an async function given wm) and print what it returned
        --timeout 5m   how long it may run (at most 1h)       --wait 2m   how long to wait for it (at most 10m)
        --json         the whole answer: id, state, result, logs, error, calls
  runs                                        your key's runs, the newest first
  stop <run>                                  stop a run

A program is the key's own: the same checks and limits, and it reaches machines, sandboxes, jobs, files and CI/CD to read, no more.
Search first, then write: wm code search sandbox run.
`

var codeModeWords = map[string]bool{"search": true, "run": true, "runs": true, "stop": true}

func (a *app) codeModeCmd(ctx context.Context, args []string) error {
	switch args[0] {
	case "search":
		fs := a.flags("code search", "wm code search [words]", "The typed calls a program is written with, found by their words.")
		words, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		c, err := a.client()
		if err != nil {
			return err
		}
		found, err := c.SearchCode(ctx, strings.Join(words, " "))
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(found)
		}
		fmt.Fprint(a.stdout, found.Text)
		return nil
	case "run":
		return a.codeRun(ctx, args[1:])
	case "runs":
		fs := a.flags("code runs", "wm code runs", "Your key's Code Mode runs, the newest first.")
		words, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if err := count(words, 0, 0, ""); err != nil {
			return err
		}
		c, err := a.client()
		if err != nil {
			return err
		}
		list, err := c.CodeRuns(ctx)
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(list)
		}
		t := a.table("RUN", "STATE", "TOOK", "STARTED")
		for _, r := range list.Data {
			t.row(r.ID, r.State, (time.Duration(r.DurationMS) * time.Millisecond).Round(time.Millisecond).String(), r.CreatedAt.Local().Format("Jan 2 15:04:05"))
		}
		t.flush()
		return nil
	case "stop":
		fs := a.flags("code stop", "wm code stop <run>", "Stop a Code Mode run: its program is asked to end, and made to after 5 seconds.")
		words, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if err := count(words, 1, 1, "which run to stop"); err != nil {
			return err
		}
		c, err := a.client()
		if err != nil {
			return err
		}
		run, err := c.StopCodeRun(ctx, words[0])
		if err != nil {
			return err
		}
		if a.json {
			return a.printJSON(run)
		}
		fmt.Fprintf(a.stdout, "%s: %s\n", run.ID, run.State)
		return nil
	}
	return usagef("wm code search | run | runs | stop")
}

// The program of a file, or of standard input for `-`.
func (a *app) codeOfFile(name string) (string, error) {
	var raw []byte
	var err error
	if name == "-" {
		raw, err = io.ReadAll(io.LimitReader(a.stdin, 256<<10+1))
	} else {
		raw, err = os.ReadFile(name)
	}
	if err != nil {
		return "", err
	}
	if len(raw) > 256<<10 {
		return "", errors.New("the program is more than 256 KB: keep it short")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", errors.New("the program is empty")
	}
	return string(raw), nil
}

func (a *app) codeRun(ctx context.Context, args []string) error {
	fs := a.flags("code run", "wm code run <file.ts | -> [flags]", "Run a program: the body of an async function given wm, a client signed in as "+
		"your key with machines, sandboxes, jobs, files and CI/CD to read. What it returns is printed; --json prints the whole answer. "+
		"A program still running when --wait ends is left running: wm code runs and wm code stop follow it.")
	timeout := fs.Duration("timeout", 5*time.Minute, "how long the program may run, at most 1h")
	wait := fs.Duration("wait", 2*time.Minute, "how long to wait for it to end, at most 10m")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "the file to run, or - for standard input"); err != nil {
		return err
	}
	if *timeout < time.Second || *timeout > time.Hour {
		return usagef("--timeout is 1s to 1h")
	}
	if *wait < 0 || *wait > 10*time.Minute {
		return usagef("--wait is 0s to 10m")
	}
	code, err := a.codeOfFile(words[0])
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	t, w := timeout.Seconds(), wait.Seconds()
	run, err := c.RunCode(ctx, api.CodeRunRequest{Code: code, TimeoutS: &t, WaitS: &w})
	if err != nil {
		return err
	}
	if a.json {
		if err := a.printJSON(run); err != nil {
			return err
		}
	} else {
		a.sayRun(run)
	}
	if run.State != "done" && run.State != "running" {
		return &exitError{code: 1}
	}
	return nil
}

// A run in words: its console, then what it returned or how it failed, and the calls it made.
func (a *app) sayRun(run *api.CodeRun) {
	if run.Logs != "" {
		fmt.Fprint(a.stderr, run.Logs)
		if !strings.HasSuffix(run.Logs, "\n") {
			fmt.Fprintln(a.stderr)
		}
	}
	switch run.State {
	case "running":
		fmt.Fprintf(a.stdout, "still running: %s\nwm code runs shows it; wm code stop %s ends it\n", run.ID, run.ID)
	case "done":
		var pretty bytes.Buffer
		if json.Indent(&pretty, run.Result, "", "  ") == nil {
			fmt.Fprintln(a.stdout, pretty.String())
		} else {
			fmt.Fprintln(a.stdout, string(run.Result))
		}
	default:
		var e struct {
			Message string `json:"message"`
			Line    *int   `json:"line"`
		}
		_ = json.Unmarshal(run.Error, &e)
		at := ""
		if e.Line != nil {
			at = fmt.Sprintf(" (line %d)", *e.Line)
		}
		fmt.Fprintf(a.stderr, "%s: %s%s\n", run.State, e.Message, at)
	}
	var calls struct {
		Total  int               `json:"total"`
		Failed []json.RawMessage `json:"failed"`
	}
	if json.Unmarshal(run.Calls, &calls) == nil && calls.Total > 0 {
		fmt.Fprintf(a.stderr, "%d API calls, %d failed, %s\n", calls.Total, len(calls.Failed), (time.Duration(run.DurationMS) * time.Millisecond).Round(time.Millisecond))
	}
}
