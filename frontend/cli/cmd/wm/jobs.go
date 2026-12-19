package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

var jobCommands = map[string]subcommand{
	"start": (*app).jobStart,
	"ls":    (*app).jobList,
	"get":   (*app).jobGet,
	"wait":  (*app).jobWait,
	"logs":  (*app).jobLogs,
	"stop":  (*app).jobStop,
}

const jobHelp = `Usage: wm job <command> [arguments] [flags]

  start <machine> [flags] -- <command> [args...]
                              start a long command in the machine and leave it running there
  start <machine> --shell '<line>'
                              ...a line of shell
  ls <machine>                its jobs, the newest first
  get <machine> <job>         how a job stands, and the end of its log
  wait <machine> <job>        wait for a job to end, then say how it ended and print the end of its log
  logs <machine> <job>        its log; -f follows it until the job ends
  stop <machine> <job>        stop a job and everything it started

A job has no time limit, and goes on when wm ends or the connection drops: its log is kept in
the machine, and read from anywhere. It gets the machine's secrets, as a command does.
`

// How often a log followed is read again, while its job runs.
var jobFollowEvery = time.Second

func (a *app) jobStart(ctx context.Context, args []string) error {
	fs := a.flags("job start", "wm job start <machine> [flags] -- <command> [args...]", "Start a long command in a machine and "+
		"leave it running there: it has no time limit, and goes on when wm ends. It prints the job's id; follow it with wm job "+
		"logs -f, and end it with wm job stop.")
	shell := fs.String("shell", "", "a `line` of shell to run (sh -lc), instead of a command")
	cwd := fs.String("cwd", "", "where it starts, an absolute `path`; the work folder when left out")
	env := labelFlag{}
	fs.Var(env, "env", "a `KEY=VALUE` for its environment; repeat for more")
	// (its flags wherever they are, and the command after --: wm job start box --shell '...', or box --cwd /x -- make)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(words) == 0 {
		return usagef("say which machine")
	}
	machine, words := words[0], words[1:]
	s := api.JobStart{Cwd: *cwd}
	switch {
	case *shell != "" && len(words) > 0:
		return usagef("give a command after --, or --shell, not both")
	case *shell != "":
		s.Shell = shell
	case len(words) > 0:
		s.Command = words
	default:
		return usagef("say what to run: wm job start %s -- <command> [args...]", machine)
	}
	if len(env) > 0 {
		s.Env = env
	}
	c, id, err := a.machine(ctx, machine)
	if err != nil {
		return err
	}
	j, err := c.StartJob(ctx, id, s)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(j)
	}
	fmt.Fprintln(a.stdout, j.ID)
	return nil
}

func (a *app) jobList(ctx context.Context, args []string) error {
	fs := a.flags("job ls", "wm job ls <machine>", "List a machine's jobs, the newest first: each one's state, how it ended, "+
		"when it began and its command.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which machine"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	jobs, err := c.ListJobs(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if jobs == nil {
			jobs = []api.Job{}
		}
		return a.printJSON(jobs)
	case a.quiet:
		for _, j := range jobs {
			fmt.Fprintln(a.stdout, j.ID)
		}
		return nil
	}
	t := a.table("ID", "STATE", "EXIT", "STARTED", "COMMAND")
	for _, j := range jobs {
		t.row(j.ID, j.State, exitOf(j), j.StartedAt, commandOf(j))
	}
	return t.flush()
}

func (a *app) jobGet(ctx context.Context, args []string) error {
	fs := a.flags("job get", "wm job get <machine> <job>", "Say how a job stands - running, exited, stopped, or lost if the "+
		"machine stopped under it - and print the end of its log.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine, and which job"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	j, err := c.GetJob(ctx, id, words[1], -4096, 0)
	if err != nil {
		return err
	}
	return a.printJob(j)
}

// printJob says how a job stands and prints the end of its log it was given.
func (a *app) printJob(j *api.JobLog) error {
	if a.json {
		return a.printJSON(j)
	}
	d := a.detail()
	d.line("Job", j.ID)
	d.line("State", j.State)
	d.line("Exit code", exitOf(j.Job))
	d.line("Started", j.StartedAt)
	if j.EndedAt != nil {
		d.line("Ended", *j.EndedAt)
	}
	d.line("Command", commandOf(j.Job))
	d.line("Log", strconv.FormatInt(j.LogBytes, 10)+" bytes")
	if j.Warning != "" {
		d.line("Warning", j.Warning)
	}
	if err := d.flush(); err != nil {
		return err
	}
	if j.Log != "" {
		fmt.Fprintln(a.stdout)
		_, err := io.WriteString(a.stdout, j.Log)
		return err
	}
	return nil
}

func (a *app) jobWait(ctx context.Context, args []string) error {
	fs := a.flags("job wait", "wm job wait <machine> <job> [--timeout 10m]", "Wait for a job to end - exited, stopped or lost - and "+
		"say how it ended, with the end of its log. It ends with the job's own exit code. Nothing is asked again and again: the "+
		"wait is held by the API, up to 10 minutes at a time. A job still running when --timeout is out is said to be running, and "+
		"wm ends with 124.")
	timeout := fs.Duration("timeout", 10*time.Minute, "the longest to wait, such as 90s or 2h; 0 for as long as the job runs")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine, and which job"); err != nil {
		return err
	}
	if *timeout < 0 {
		return usagef("--timeout is not below 0")
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	end := time.Now().Add(*timeout)
	var j *api.JobLog
	for {
		wait := 10 * time.Minute
		if *timeout > 0 {
			wait = min(wait, time.Until(end))
		}
		wait = max(wait.Round(time.Second), time.Second)
		if j, err = c.GetJobWait(ctx, id, words[1], -4096, 0, wait); err != nil {
			return err
		}
		if j.Ended() || (*timeout > 0 && !time.Now().Before(end)) {
			break
		}
	}
	if err := a.printJob(j); err != nil {
		return err
	}
	switch {
	case !j.Ended():
		return &exitError{code: 124}
	case j.State == "lost":
		return fmt.Errorf("the job was lost: its machine stopped under it")
	case j.ExitCode != nil && *j.ExitCode != 0:
		return &exitError{code: min(*j.ExitCode, 255)}
	}
	return nil
}

func (a *app) jobLogs(ctx context.Context, args []string) error {
	fs := a.flags("job logs", "wm job logs <machine> <job> [-f]", "Print a job's log, stdout and stderr together, from its "+
		"beginning. With -f it follows the log as the job writes it, and ends when the job does, with the job's exit code.")
	follow := fs.Bool("f", false, "follow the log until the job ends")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine, and which job"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	offset := int64(0)
	for {
		j, err := c.GetJob(ctx, id, words[1], offset, 1<<20)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(a.stdout, j.Log); err != nil {
			return err
		}
		read := j.NextOffset > offset
		offset = j.NextOffset
		switch {
		case read && offset < j.LogBytes:
			continue // more is there already
		case !*follow:
			return nil
		case j.Ended():
			if j.ExitCode != nil && *j.ExitCode != 0 {
				return &exitError{code: min(*j.ExitCode, 255)}
			}
			if j.State == "lost" {
				return fmt.Errorf("the job was lost: its machine stopped under it")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(jobFollowEvery):
		}
	}
}

func (a *app) jobStop(ctx context.Context, args []string) error {
	fs := a.flags("job stop", "wm job stop <machine> <job>", "Stop a job and everything it started: it is asked to end, and "+
		"made to after 5 seconds.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which machine, and which job"); err != nil {
		return err
	}
	c, id, err := a.machine(ctx, words[0])
	if err != nil {
		return err
	}
	j, err := c.StopJob(ctx, id, words[1])
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(j)
	}
	fmt.Fprintf(a.stdout, "%s %s (exit %s)\n", j.ID, j.State, exitOf(*j))
	return nil
}

// A job's exit code as words: none yet.
func exitOf(j api.Job) string {
	if j.ExitCode == nil {
		return "-"
	}
	return strconv.Itoa(*j.ExitCode)
}

// A job's command, in one line: a shell line as itself.
func commandOf(j api.Job) string {
	if len(j.Command) == 3 && j.Command[0] == "/bin/sh" && j.Command[1] == "-lc" {
		return j.Command[2]
	}
	return strings.Join(j.Command, " ")
}
