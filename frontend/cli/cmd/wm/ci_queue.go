package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// wm ci queue: Wheelflow's own merge queue, for a repository on GitHub - a branch's line of pull requests, each tested as the
// branch will be once it merges and merged once its test passed; a pull request added - first, with --jump - read, and taken out.

const ciQueueHelp = `Usage: wm ci queue <command> [arguments] [flags]

  <repo> [--branch <name>]    a branch's line: its pull requests in their order, the first merging next,
                              each tested with those ahead of it merged on top
  add <repo> <pr> [--jump]    add a pull request to the line of the branch it merges into, last - or
                              first, with --jump: the tests going start again, and it says how many
  show <repo> <pr>            a pull request's place in its line, or why it left
  rm <repo> <pr>              take a pull request out of its line, its test stopped: added again within
                              10 minutes, it is back in its place

Turn it on with wm ci set <repo> --queue on. Each pull request is merged on GitHub at the head tested,
in the name of whoever added it, through their linked GitHub account - else by Wheelmachine's GitHub
App - and a push to it takes it out. A repository is named by its id (ci_...) or its path (owner/name);
a pull request by its number (12 or #12).
`

var ciQueueCommands = map[string]subcommand{
	"ls":   (*app).ciQueueLine,
	"add":  (*app).ciQueueAdd,
	"show": (*app).ciQueueShow,
	"rm":   (*app).ciQueueRemove,
}

func (a *app) ciQueueCmd(ctx context.Context, args []string) error {
	// (wm ci queue <repo>: a branch's line, as wm ci queue ls <repo> is)
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "-help", "help":
		default:
			if _, ok := ciQueueCommands[args[0]]; !ok {
				return a.ciQueueLine(ctx, args)
			}
		}
	}
	return a.group(ctx, "ci queue", ciQueueHelp, ciQueueCommands, args)
}

// A pull request, as a command names it: 12 or #12.
func ciPullArg(word string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(word), "#"))
	if err != nil || n <= 0 {
		return 0, usagef("a pull request is named by its number, such as 12 or #12: not %s", word)
	}
	return n, nil
}

func (a *app) ciQueueLine(ctx context.Context, args []string) error {
	fs := a.flags("ci queue", "wm ci queue <repo> [--branch <name>]",
		"A branch's line in a repository's merge queue: its pull requests in their order, the first merging next - each tested as "+
			"the branch will be once it merges, with those ahead of it merged on top - how many are tested and how many wait, and "+
			"how many it merged today.")
	branch := fs.String("branch", "", "the branch whose line to show: the first the queue is on for, at first")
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
	q, err := c.CIQueue(ctx, id, strings.TrimSpace(*branch))
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(q)
	case a.quiet:
		for _, e := range q.Entries {
			fmt.Fprintln(a.stdout, e.Pull)
		}
		return nil
	}
	d := a.detail()
	d.line("repository", q.Repo)
	d.line("branch", q.Branch)
	switch {
	case !q.On:
		d.line("queue", "off for "+q.Branch+": wm ci set "+q.Repo+" --queue on turns it on")
	case q.Paused:
		d.line("queue", "paused: nothing is tested or merged, every place kept - wm ci set "+q.Repo+" --resume")
	default:
		d.line("queue", fmt.Sprintf("on: %d tested at once, merged by %s", q.Depth, q.Method))
	}
	if q.Words != nil {
		d.line("said", *q.Words)
	}
	d.line("in line", fmt.Sprintf("%d testing, %d waiting", q.Testing, q.Waiting))
	merged := fmt.Sprintf("%d today", q.MergedToday)
	if q.TypicalWaitMS != nil {
		merged += ", typically " + tookWords(*q.TypicalWaitMS) + " from added to merged"
	}
	d.line("merged", merged)
	if err := d.flush(); err != nil {
		return err
	}
	if len(q.Entries) == 0 {
		fmt.Fprintln(a.stdout, "\nNo pull request in line: wm ci queue add "+q.Repo+" <pr> adds one.")
		return nil
	}
	fmt.Fprintln(a.stdout)
	t := a.table("PLACE", "PR", "STATE", "AHEAD", "ADDED BY", "SAID")
	for _, e := range q.Entries {
		place := "-"
		if e.Place != nil {
			place = strconv.Itoa(*e.Place)
		}
		t.row(place, fmt.Sprintf("#%d", e.Pull), e.State, ciAheadSaid(e.Ahead), ciAdderSaid(e.AddedBy, e.Jumped), e.Words)
	}
	return t.flush()
}

func (a *app) ciQueueAdd(ctx context.Context, args []string) error {
	fs := a.flags("ci queue add", "wm ci queue add <repo> <pr> [--jump]",
		"Add an open pull request, not a draft, to the line of the branch it merges into, last - or first, with --jump, which an "+
			"agent may do as a person may: the tests going start again. It is tested as the branch will be once it merges, and "+
			"merged on GitHub at the head tested once its test passed and every pull request ahead of it merged; a push to it takes "+
			"it out. One from a fork is tested with the repository's secrets, and added only by someone GitHub says may write to "+
			"the repository, through their linked GitHub account.")
	jump := fs.Bool("jump", false, "put it first in its line: every test going starts again, and it says how many")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which pull request"); err != nil {
		return err
	}
	pull, err := ciPullArg(words[1])
	if err != nil {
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
	e, err := c.AddToCIQueue(ctx, id, pull, *jump)
	if err != nil {
		return err
	}
	return a.ciQueueEntryOut(e)
}

func (a *app) ciQueueShow(ctx context.Context, args []string) error {
	fs := a.flags("ci queue show", "wm ci queue show <repo> <pr>",
		"A pull request's place in its line and how it stands, or why it left: kept 30 days.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which pull request"); err != nil {
		return err
	}
	pull, err := ciPullArg(words[1])
	if err != nil {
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
	e, err := c.CIQueueEntry(ctx, id, pull)
	if err != nil {
		return err
	}
	return a.ciQueueEntryOut(e)
}

func (a *app) ciQueueRemove(ctx context.Context, args []string) error {
	fs := a.flags("ci queue rm", "wm ci queue rm <repo> <pr>",
		"Take a pull request out of its line, its test stopped: the tests behind it start again without it. Added again within "+
			"10 minutes, it is back in its place. One being merged on GitHub now is not taken out.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which pull request"); err != nil {
		return err
	}
	pull, err := ciPullArg(words[1])
	if err != nil {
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
	e, err := c.RemoveFromCIQueue(ctx, id, pull)
	if err != nil {
		return err
	}
	return a.ciQueueEntryOut(e)
}

func (a *app) ciQueueEntryOut(e *api.CIQueueEntry) error {
	switch {
	case a.json:
		return a.printJSON(e)
	case a.quiet:
		fmt.Fprintln(a.stdout, e.Pull)
		return nil
	}
	d := a.detail()
	d.line("pull request", strings.TrimSpace(fmt.Sprintf("#%d %s", e.Pull, e.Title)))
	if e.URL != nil {
		d.line("on GitHub", *e.URL)
	}
	d.line("into", e.Branch)
	if e.Place != nil {
		d.line("place", strconv.Itoa(*e.Place)+" (1 merges next)")
	}
	d.line("state", e.State)
	if e.Why != nil {
		d.line("why", *e.Why)
	}
	d.line("said", e.Words)
	if len(e.Ahead) > 0 {
		d.line("tested with", ciAheadSaid(e.Ahead)+" merged first")
	}
	if e.Run != nil {
		d.line("its test", *e.Run+" - wm ci watch "+*e.Run)
	}
	if e.MergedAs != nil {
		d.line("merged as", *e.MergedAs)
	}
	if e.Fix != nil {
		d.line("clash fix", *e.Fix+" - wm ci fix show "+*e.Fix)
	}
	if e.Fork {
		d.line("fork", "from a fork: tested with the repository's secrets, its head pinned")
	}
	d.line("added by", ciAdderSaid(e.AddedBy, e.Jumped))
	if e.Restarted != nil {
		d.line("put first", fmt.Sprintf("%d tests started again for it", *e.Restarted))
	}
	if e.Why != nil && *e.Why == "removed" {
		d.line("undo", fmt.Sprintf("wm ci queue add %s %d within 10 minutes puts it back in its place", e.Repo, e.Pull))
	}
	return d.flush()
}

// The pull requests merged before one's own in its test: "#11 #12", or "-" for none.
func ciAheadSaid(ahead []int) string {
	if len(ahead) == 0 {
		return "-"
	}
	said := make([]string, len(ahead))
	for i, n := range ahead {
		said[i] = fmt.Sprintf("#%d", n)
	}
	return strings.Join(said, " ")
}

// Who added a pull request to its line - a person or an agent - and whether it was put first.
func ciAdderSaid(by api.CIQueueAdder, jumped bool) string {
	said := "a person"
	if by.Agent != nil {
		said = "an agent"
	}
	if jumped {
		said += ", put first"
	}
	return said
}
