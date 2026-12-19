package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci fix: Wheelflow's clash fixer, for a repository on GitHub - a pull request's clashes with the branch it merges into, fixed by
// a model on the account's own Anthropic key, checked, and pushed to the pull request's own branch; a fix read with its steps, and
// undone within a day. wm ci fixes lists them.

const ciFixHelp = `Usage: wm ci fix <command> [arguments] [flags]

  <repo> <pr> [--watch]       fix a pull request's clashes with the branch it merges into: a model fixes the
                              clashing lines on the account's own Anthropic key, the checks the change reaches
                              run, and one merge commit by Wheelflow is pushed to the pull request's branch
  show <fix> [--log]          a fix: what it chose, the files it changed, the run of its checks and what it
                              cost - and with --log, each step it took
  undo <fix>                  set its pull request's branch back to where it was before the fix: within a day
                              of its push, while nothing was pushed on top of it

wm ci fixes [<repo>] lists them. The account keeps its Anthropic key as the secret ANTHROPIC_API_KEY: the
model's use is the account's, on that key, and Wheelmachine bills none of it. wm ci set <repo> --fix-clashes
queue|off has the fixer fix a queued pull request that clashes, or not; --fix-scope, --fix-model, --fix-cap
and --fix-month say how far a fix may reach, its model and what it may cost; --fix-failures pulls has it fix
a pull request whose checks failed, with nobody asking; --revert-breaks pulls has a push that broke the branch
its worker follows reverted, in a pull request of its own - never undone: close it instead. A repository is
named by its id (ci_...) or its path (owner/name); a pull request by its number (12 or #12); a fix by its id
(cfx_...).
`

var ciFixCommands = map[string]subcommand{
	"show": (*app).ciFixShow,
	"undo": (*app).ciFixUndo,
}

// How often wm ci fix --watch reads a fix going: a variable, so that the tests wait less.
var ciFixPollEvery = 3 * time.Second

func (a *app) ciFixCmd(ctx context.Context, args []string) error {
	// (wm ci fix <repo> <pr>: a fix asked for)
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "-help", "help":
		default:
			if _, ok := ciFixCommands[args[0]]; !ok {
				return a.ciFixMake(ctx, args)
			}
		}
	}
	return a.group(ctx, "ci fix", ciFixHelp, ciFixCommands, args)
}

// Whether a fix goes: its model at work, or its checks running before its push.
func ciFixGoes(state string) bool { return state == "working" || state == "checking" }

func (a *app) ciFixMake(ctx context.Context, args []string) error {
	fs := a.flags("ci fix", "wm ci fix <repo> <pr> [--watch]",
		"Fix a pull request's clashes with the branch it merges into, for a repository on GitHub: that branch's newest commit is "+
			"merged into the pull request in a copy of the repository's worker given no secret, and a model fixes the clashing lines "+
			"there on the account's own Anthropic key - its secret ANTHROPIC_API_KEY - whose use is the account's, never billed by "+
			"Wheelmachine. Once no clash marker is left, only the clashing lines were changed and the checks the change reaches pass, "+
			"one merge commit by Wheelflow is pushed to the pull request's own branch. It answers at once: --watch follows it to its end.")
	watch := fs.Bool("watch", false, "follow it to its end: pushed, or failed and why")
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
	x, err := c.CreateCIFix(ctx, id, pull)
	if err != nil {
		return err
	}
	for said := x.State; *watch && ciFixGoes(x.State); {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(ciFixPollEvery):
		}
		if x, err = c.CIFix(ctx, x.ID); err != nil {
			return err
		}
		if x.State != said && ciFixGoes(x.State) && !a.json && !a.quiet {
			fmt.Fprintln(a.stderr, x.ID+": "+ciFixStateSaid(x))
		}
		said = x.State
	}
	return a.ciFixOut(x, nil)
}

func (a *app) ciFixShow(ctx context.Context, args []string) error {
	fs := a.flags("ci fix show", "wm ci fix show <fix> [--log]",
		"A clash fix as it stands: what it chose, the files it changed, the run of its checks, its model's tokens and what they "+
			"cost on the account's Anthropic key - an estimate - and until when it can be undone. With --log, each step it took: "+
			"its copy made, the fetch and the merge, each of the model's answers and each tool it used, its checks and its push.")
	steps := fs.Bool("log", false, "each step it took, in its order")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which fix, such as cfx_..."); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	x, err := c.CIFix(ctx, words[0])
	if err != nil {
		return err
	}
	var log *api.CIFixLog
	if *steps {
		if log, err = c.CIFixLog(ctx, x.ID); err != nil {
			return err
		}
	}
	return a.ciFixOut(x, log)
}

func (a *app) ciFixUndo(ctx context.Context, args []string) error {
	fs := a.flags("ci fix undo", "wm ci fix undo <fix>",
		"Undo a clash fix within a day of its push, while nothing was pushed on top of it: its pull request's branch is set back "+
			"to where it was before the fix, by a push that never drops a commit pushed meanwhile, and the pull request is told. A "+
			"pull request in the merge queue at the fix's commit leaves it.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which fix, such as cfx_..."); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	x, err := c.UndoCIFix(ctx, words[0])
	if err != nil {
		return err
	}
	return a.ciFixOut(x, nil)
}

func (a *app) ciFixList(ctx context.Context, args []string) error {
	fs := a.flags("ci fixes", "wm ci fixes [<repo>] [--pr <n>] [--state working|checking|pushed|undone|failed] [--limit <n>]",
		"The fixes of the repositories you reach - of clashes, of failing checks, and the reverts of a push that broke a branch - "+
			"the newest first, each kept 90 days: of one repository, of its pull request, in a state.")
	pr := fs.String("pr", "", "one pull request's alone, of the repository named: its number")
	state := fs.String("state", "", "those in one state alone: working, checking, pushed, undone or failed")
	limit := fs.Int("limit", 0, "how many, 1 to 200: 50 at first")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, ""); err != nil {
		return err
	}
	q := api.CIFixQuery{State: strings.ToLower(strings.TrimSpace(*state)), Limit: *limit}
	switch q.State {
	case "", "working", "checking", "pushed", "undone", "failed":
	default:
		return usagef("--state is working, checking, pushed, undone or failed")
	}
	if q.Limit < 0 || q.Limit > 200 {
		return usagef("--limit is 1 to 200")
	}
	if strings.TrimSpace(*pr) != "" {
		if len(words) == 0 {
			return usagef("--pr goes with a repository: a pull request's number is its repository's")
		}
		if q.Pull, err = ciPullArg(*pr); err != nil {
			return err
		}
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	if len(words) == 1 {
		if q.Repo, err = ciRepoID(ctx, c, words[0]); err != nil {
			return err
		}
	}
	fixes, err := c.CIFixes(ctx, q)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(fixes)
	case a.quiet:
		for _, x := range fixes {
			fmt.Fprintln(a.stdout, x.ID)
		}
		return nil
	}
	if len(fixes) == 0 {
		fmt.Fprintln(a.stdout, "No fixes: wm ci fix <repo> <pr> asks for one.")
		return nil
	}
	now := a.now()
	t := a.table("FIX", "REPOSITORY", "PR", "OF", "STATE", "COST", "BEGUN", "SAID")
	for _, x := range fixes {
		state := x.State
		if x.Why != nil {
			state += " (" + *x.Why + ")"
		}
		of, pull := "clashes", fmt.Sprintf("#%d", x.Pull)
		switch x.Kind {
		case "failure":
			of = "failing checks"
		case "revert":
			of = "a revert"
			// (a revert's pull request: none until it opened one)
			if x.Pull == 0 {
				pull = "-"
			}
		}
		t.row(x.ID, x.Repo, pull, of, state, dollars(x.SpendUSD), age(x.CreatedAt, now)+" ago", ciFixHead(x.Words, 80))
	}
	return t.flush()
}

// A fix's state in words: what it does now, or how it ended.
func ciFixStateSaid(x *api.CIFix) string {
	switch x.State {
	case "working":
		switch x.Kind {
		case "failure":
			return "working: the model fixes its failing checks in its copy"
		case "revert":
			return "working: the commit is reverted in its copy"
		}
		return "working: the model fixes its clashes in its copy"
	case "checking":
		if x.Kind == "revert" {
			return "checking: every check runs on the revert before its pull request opens"
		}
		return "checking: its checks run before its push"
	case "pushed":
		if x.Kind == "revert" {
			return fmt.Sprintf("opened #%d: %s, %s into %s", x.Pull, x.PullBranch, short(x.HeadAfter), x.Branch)
		}
		return "pushed to " + x.PullBranch + " as " + short(x.HeadAfter)
	case "undone":
		return "undone: " + x.PullBranch + " set back to " + short(&x.HeadBefore)
	case "failed":
		if x.Why != nil {
			return "failed (" + *x.Why + ")"
		}
	}
	return x.State
}

// How many of a thing: "1 clash", "3 clashes".
func ciFixCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// The start of words, cut to most characters: the rest said to be left out.
func ciFixHead(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most-3]) + "..."
	}
	return s
}

func (a *app) ciFixOut(x *api.CIFix, log *api.CIFixLog) error {
	switch {
	case a.json && log != nil:
		return a.printJSON(map[string]any{"fix": x, "log": log})
	case a.json:
		return a.printJSON(x)
	case a.quiet:
		fmt.Fprintln(a.stdout, x.ID)
		return nil
	}
	now := a.now()
	d := a.detail()
	d.line("fix", x.ID)
	switch {
	case x.Kind == "revert" && x.Pull == 0:
		d.line("pull request", fmt.Sprintf("none opened, of %s into %s", x.Repo, x.Branch))
	default:
		d.line("pull request", fmt.Sprintf("#%d of %s, into %s", x.Pull, x.Repo, x.Branch))
	}
	if x.URL != nil {
		d.line("on GitHub", *x.URL)
	}
	switch {
	case x.Kind == "failure" && x.FailedRun != nil:
		d.line("fixes", "its failing checks, as run "+*x.FailedRun+" failed - wm ci show "+*x.FailedRun)
	case x.Kind == "revert" && x.FailedRun != nil:
		d.line("reverts", short(&x.HeadBefore)+" on "+x.Branch+", as run "+*x.FailedRun+" failed at it - wm ci show "+*x.FailedRun)
	}
	d.line("state", ciFixStateSaid(x))
	if x.Words != "" {
		d.line("said", x.Words)
	}
	for _, f := range x.Files {
		changed := fmt.Sprintf("%s: %s, %s changed", f.Path, ciFixCount(f.Clashes, "clash", "clashes"), plural(f.Lines, "line"))
		if x.Kind == "failure" || x.Kind == "revert" {
			changed = fmt.Sprintf("%s: %s changed", f.Path, plural(f.Lines, "line"))
		}
		if f.Chose != "" {
			changed += " - " + f.Chose
		}
		d.line("file", changed)
	}
	if x.Run != nil {
		d.line("its checks", *x.Run+" - wm ci show "+*x.Run)
	}
	// (a revert asks no model: it costs nothing on the account's key)
	if x.Kind != "revert" {
		model := x.Model
		if x.Turns > 0 {
			model += fmt.Sprintf(": %s, %d tokens in and %d out, %d read from its cache", plural(x.Turns, "answer"),
				x.Tokens.Input+x.Tokens.CacheWrite, x.Tokens.Output, x.Tokens.CacheRead)
		}
		d.line("model", model)
		d.line("cost", dollars(x.SpendUSD)+" on the account's Anthropic key, by Wheelmachine's table of its prices: its bill is exact")
	}
	switch x.StartedBy.By {
	case "agent":
		d.line("begun by", "an agent")
	case "queue":
		d.line("begun by", "the merge queue")
	case "checks":
		if x.Kind == "revert" {
			d.line("begun by", "the run that failed at the commit it reverts")
			break
		}
		d.line("begun by", "its failing checks")
	default:
		d.line("begun by", "a person")
	}
	d.line("begun", when(x.CreatedAt, now))
	if x.EndedAt != nil {
		d.line("ended", when(*x.EndedAt, now)+", took "+tookWords(x.TookMS))
	}
	switch {
	case ciFixGoes(x.State):
		d.line("follow", "wm ci fix show "+x.ID)
	case x.UndoUntil != nil:
		d.line("undo", "wm ci fix undo "+x.ID+" until "+when(*x.UndoUntil, now))
	}
	if err := d.flush(); err != nil {
		return err
	}
	if log == nil {
		return nil
	}
	fmt.Fprintln(a.stdout)
	if len(log.Steps) == 0 {
		fmt.Fprintln(a.stdout, "No steps: it ended before it began.")
		return nil
	}
	t := a.table("AT", "STEP", "TOOK", "WHAT")
	for _, s := range log.Steps {
		what := s.What
		if s.Code != nil {
			what += " (ended " + strconv.Itoa(*s.Code) + ")"
		}
		t.row(s.At.UTC().Format("15:04:05"), s.Kind, tookWords(s.TookMS), ciFixHead(what, 120))
	}
	if err := t.flush(); err != nil {
		return err
	}
	if log.Cut {
		fmt.Fprintln(a.stdout, "Its log was cut at 3 MB.")
	}
	return nil
}

// The fixer of a repository, as wm ci show says it: on for its merge queue or off, how far a fix may reach, by which model, and what
// a fix and a month of fixes may cost - "" where the API does not say.
func ciFixerSaid(r *api.CIRepo) string {
	switch r.FixClashes {
	case "off":
		return "off for its merge queue: wm ci fix <repo> <pr> fixes one, and wm ci set " + r.Repo + " --fix-clashes queue turns it on"
	case "queue":
	default:
		return ""
	}
	said := "a queued pull request that clashes is fixed on the account's own Anthropic key"
	if r.FixScope == "wide" {
		said += ", a little past its clashing lines"
	}
	if r.FixModel != "" {
		said += ", by " + r.FixModel
	}
	if r.FixCapUSD != nil && r.FixMonthUSD != nil {
		said += fmt.Sprintf(", at most %s a fix and %s a month", dollars(*r.FixCapUSD), dollars(*r.FixMonthUSD))
	}
	if r.FixesMonthUSD != nil {
		said += fmt.Sprintf(" - %s this month", dollars(*r.FixesMonthUSD))
	}
	return said
}
