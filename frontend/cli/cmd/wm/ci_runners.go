package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// wm ci runners: a repository's runners of its person's own - listed, made and withdrawn - each a token that computers of the
// person's own start wm ci runner with (ci_runner.go), to do the work of the repository's runs. A person makes and withdraws
// them with their own sign-in, as every other command is done; an agent's key is refused by the API.

const ciRunnersHelp = `Usage: wm ci runners <command> [arguments] [flags]

  <repo>                      its runners: each one's id, name and when it was made, how many of its
                              computers are linked now and how many of those are busy, and each computer
  add <repo> [--name <name>]  make one: its token is shown this once, with how to start a computer with it
  rm <repo> <runner>          withdraw one: its token works no more, and its computers stop taking work

A runner lets computers of your own - a laptop, a server, a sandbox anywhere - do the work of a
repository's runs: start wm ci runner on each, with the runner's token (wm ci runner -h). A person
makes and withdraws runners, never an agent. A repository is named by its id (ci_...) or its path
(owner/name); a runner by its id (crn_...).
`

var ciRunnersCommands = map[string]subcommand{
	"ls":  (*app).ciRunnersList,
	"add": (*app).ciRunnersAdd,
	"rm":  (*app).ciRunnersRemove,
}

func (a *app) ciRunnersCmd(ctx context.Context, args []string) error {
	// (wm ci runners <repo>: its runners, as wm ci runners ls <repo> is)
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "-help", "help":
		default:
			if _, ok := ciRunnersCommands[args[0]]; !ok {
				return a.ciRunnersList(ctx, args)
			}
		}
	}
	return a.group(ctx, "ci runners", ciRunnersHelp, ciRunnersCommands, args)
}

func (a *app) ciRunnersList(ctx context.Context, args []string) error {
	fs := a.flags("ci runners", "wm ci runners <repo>", "A repository's runners, the oldest first, never their tokens: each one's id, "+
		"name and when it was made, how many of its computers are linked now and how many of those are busy with a run's work, and "+
		"when one was last seen; then each computer linked, as it said itself as it linked.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which repository"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	runners, err := c.CIRunners(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(runners)
	case a.quiet:
		for _, r := range runners {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	if len(runners) == 0 {
		fmt.Fprintf(a.stdout, "No runner: wm ci runners add %s makes one.\n", words[0])
		return nil
	}
	now := a.now()
	t := a.table("ID", "NAME", "MADE", "LINKED", "BUSY", "LAST SEEN")
	linked := false
	for _, r := range runners {
		seen := "never"
		if r.SeenAt != nil {
			seen = age(*r.SeenAt, now) + " ago"
		}
		t.row(r.ID, r.Name, r.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"), strconv.Itoa(r.Linked), strconv.Itoa(r.Busy), seen)
		linked = linked || len(r.Computers) > 0
	}
	if err := t.flush(); err != nil || !linked {
		return err
	}
	fmt.Fprintln(a.stdout)
	t = a.table("COMPUTER", "RUNNER", "SYSTEM", "CPUS", "MEMORY", "FREE DISK", "RUN", "LINKED FOR", "WM")
	for _, r := range runners {
		for _, m := range r.Computers {
			run := "free"
			if m.CIRun != nil {
				run = *m.CIRun
			}
			t.row(m.ID, r.ID, m.OS+"/"+m.Arch, strconv.Itoa(m.CPUs), mebibytes(m.MemoryMB), mebibytes(m.DiskFreeMB), run, span(m.LinkedS),
				m.Version)
		}
	}
	return t.flush()
}

// mebibytes is a size a computer said in MiB, as a table shows it: "16.0 GiB", or "" (a "-") where it said none.
func mebibytes(n int64) string {
	if n <= 0 {
		return ""
	}
	return humanBytes(float64(n) * (1 << 20))
}

func (a *app) ciRunnersAdd(ctx context.Context, args []string) error {
	fs := a.flags("ci runners add", "wm ci runners add <repo> [--name <name>]", "Make a runner for a repository: computers of your "+
		"own started with its token (wm ci runner) do the work of the repository's runs, each one run's part at a time. Its token "+
		"is shown this once: keep it as a secret. A person makes a runner, never an agent; in an organisation, its owners and "+
		"admins do. A repository has 64 runners at most.")
	name := fs.String("name", "", "what it is called (runner when left out)")
	fs.Lookup("quiet").Usage = "print the token only"
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which repository"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	r, err := c.CreateCIRunner(ctx, id, strings.TrimSpace(*name))
	if err != nil {
		return err
	}
	switch {
	case a.quiet:
		fmt.Fprintln(a.stdout, r.Token)
		return nil
	case a.json:
		if err := a.printJSON(r); err != nil {
			return err
		}
		fmt.Fprintln(a.stderr, "wm: keep the token now, as a secret: it is shown only this once, and cannot be shown again.")
		return nil
	}
	return a.ciRunnerMadeOut(r)
}

// A runner just made, as a person reads it: its token, said to be shown this once, and how a computer is started with it - the
// token in the environment or in a file, never a word of the command line.
func (a *app) ciRunnerMadeOut(r *api.CIRunner) error {
	d := a.detail()
	d.line("id", r.ID)
	d.line("name", r.Name)
	d.line("token", r.Token)
	if err := d.flush(); err != nil {
		return err
	}
	_, err := fmt.Fprint(a.stdout, "\nThe token is shown only this once: keep it as a secret. Start each computer that is to do the\n"+
		"work with it, the token in "+envRunnerToken+" or on the first line of a file only you can read:\n"+
		"  "+envRunnerToken+"=<token> wm ci runner\n"+
		"  wm ci runner --token-file <file>\n")
	return err
}

func (a *app) ciRunnersRemove(ctx context.Context, args []string) error {
	fs := a.flags("ci runners rm", "wm ci runners rm <repo> <runner>", "Withdraw a repository's runner: its token works no more, "+
		"each of its computers stops taking work, and a run's part one of them was doing is done again elsewhere. A person "+
		"withdraws a runner, never an agent.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which runner"); err != nil {
		return err
	}
	if !strings.HasPrefix(words[1], "crn_") {
		return usagef("a runner is named by its id (crn_...), as wm ci runners %s lists them: not %s", words[0], words[1])
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	if err := c.DeleteCIRunner(ctx, id, words[1]); err != nil {
		return err
	}
	a.say("Withdrew %s: its token works no more, and its computers take no more of the repository's work.", words[1])
	return nil
}
