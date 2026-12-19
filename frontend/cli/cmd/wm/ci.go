package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci: a repository's checks on a copy of a machine kept warm for it - set up, run, watched to their end, and a failed run's
// machine kept longer.

const ciHelp = `Usage: wm ci <command> [arguments] [flags]

  ls                          the repositories set up for CI, and their newest runs
  setup <repo>                set a repository up: its worker is made, the repository cloned there,
                              its dependencies installed and every step run once
  run [<repo>]                run its checks: in a folder where you work on it, on the changes there not
                              pushed yet; or on a commit (--commit), a branch's newest (--branch) - with
                              pull requests merged on it first, in their order (--stack 12,13)
  watch <run>                 follow a run to its end: each failure, with its file and line, as it happens
  show <run>|<repo>           one run, with each of its steps; or a repository, with its settings and the
                              issuer and subject its runs sign in to clouds with, for a cloud's trust rule
  tests <run> [--failed]      its tests, those that failed first: each one's state and time, and of one that
                              failed, where and what it said (--state, --name for some of them alone)
  files <run> [--get <name>]  the files it saved as it ended, those its settings name in [files] save; or
                              one of them, written here (--to for elsewhere, - for the output)
  log <run> [--job <name>]    the end of a step's log, passed or failed: the run's first failure's, or in a run
                              of a GitHub workflow its job's first failed step's - or the step --step names
  runs [<repo>]               runs, newest first
  keep <run> --minutes <n>    keep a failed run's copy longer, up to a day
  cancel <run>                stop a run
  rerun <run> [--job <name>]  run it again, or one job of it alone, every other job kept as it ended - in a
                              GitHub workflow's run, one leg or its failed legs (--failed), with the legs
                              that need them
  start <run> [--watch]       start a run that waits for a person, run sealed - read its change first: a
                              first-time contributor's pull request from a fork, or a Re-run on GitHub of a
                              fork's pull request by someone who may not write to the repository
  queue <repo>                its merge queue: a branch's line of pull requests, each tested as the branch
                              will be once it merges and merged once its test passed - wm ci queue add,
                              show and rm add a pull request, read one and take one out (wm ci queue -h)
  days <repo>                 its runs by day, the last 7 or --days of them: how many passed, failed, were
                              canceled or ended in an error, each error by its cause
  fix <repo> <pr>             fix a pull request's clashes with its branch on the account's own Anthropic
                              key, checked and pushed to its branch - wm ci fix show and undo read one and
                              undo it within a day (wm ci fix -h)
  fixes [<repo>]              the clash fixes, newest first (--pr, --state for some of them alone)
  secrets <repo> [<NAME>...]  the secrets its runs are given, by their names, all of them (--none for none)
  schedule <repo> "<when>"    when it runs by itself: five fields in UTC, such as "0 3 * * *" (--none for never)
  set <repo> <setting>...     change its settings: --timeout, how long a run may go before it is stopped;
                              --keep, how long its runs' logs are kept; --new-badge, a new badge address;
                              --pause, no run begins; --resume, they begin again; --skip-marked on|off,
                              whether a push whose newest commit says [skip ci] begins no run; --cancel-older
                              on|off, whether a newer commit on a branch cancels its runs still going there;
                              --agents-rerun on|off, whether agents may run its runs again and open failed ones;
                              --forks sealed|off, how a pull request from a fork runs; --first-timers ask|run,
                              whether a first-time contributor's waits for a person to start it, as does a
                              Re-run of a fork's pull request by someone who may not write;
                              --secrets-to all|workflows, whether its secrets go to every run or to its
                              workflow files' jobs alone, each step there given those it names;
                              --oidc on|off, whether its runs may sign in to clouds with no stored key;
                              --queue on|off, its merge queue, for a repository on GitHub, and
                              --queue-branches, --queue-depth, --queue-method and --queue-retry, the
                              branches it is on for, how many it tests at once, how it merges, and
                              whether a failed test runs once more;
                              --fix-clashes queue|off, whether a queued pull request that clashes is fixed,
                              and --fix-scope clashes|wide, --fix-model, --fix-cap and --fix-month, how far
                              a fix may reach, its model, and what a fix and a month of fixes may cost;
                              --fix-failures pulls|off, whether a pull request whose checks failed is fixed
                              with nobody asking (off at first);
                              --revert-breaks pulls|off, whether a push that broke the branch its worker
                              follows is reverted in a pull request of its own (off at first);
                              --cpus 2, the size of its worker and its runs' copies, Wheelflow's own CI
                              machines, 2 CPUs and 8 GB, from when it is next made warm (4 and 8 open later);
                              --webhook <url>, where each run's end is sent, signed (on, off, or none);
                              --alert-failed, --alert-fixed, --alert-slow, --alert-cant-start, --alert-email
                              and --alert-folded on|off, its alerts to the person who pushed; --slack <url>,
                              a Slack channel they go to as well (on, off, or none)
  refresh <repo>              bring its worker up to date with its branch now
  workflows <repo>            its GitHub workflow files as Wheelflow reads them: each one's problems, and each
                              check its jobs make, with whether it runs here or why not (--commit, at a commit)
  gitlab-hook <repo>          the webhook to add on GitLab, and its secret token (--new for a new one)
  runners <repo>              its runners of your own, whose computers do the work of its runs: wm ci runners
                              add makes one, its token shown once, and rm withdraws one (wm ci runners -h)
  runner                      link this computer to a repository's runner of your own, its token in
                              WM_CI_RUNNER_TOKEN or a file (--token-file): it takes a share of its runs' steps
                              at a time until it is stopped (--dir, the folder it works in)
  rm <repo>                   stop CI for it: its worker and its kept copies are deleted

A repository is named by its id (ci_...) or its path (owner/name); a run by its id (cir_...).
`

var ciCommands = map[string]subcommand{
	"ls":          (*app).ciList,
	"set":         (*app).ciSet,
	"setup":       (*app).ciSetup,
	"run":         (*app).ciRun,
	"watch":       (*app).ciWatch,
	"show":        (*app).ciShow,
	"tests":       (*app).ciTests,
	"files":       (*app).ciFiles,
	"log":         (*app).ciLog,
	"runs":        (*app).ciRuns,
	"keep":        (*app).ciKeep,
	"cancel":      (*app).ciCancel,
	"rerun":       (*app).ciRerun,
	"start":       (*app).ciStart,
	"refresh":     (*app).ciRefresh,
	"queue":       (*app).ciQueueCmd,
	"days":        (*app).ciDays,
	"fix":         (*app).ciFixCmd,
	"fixes":       (*app).ciFixList,
	"secrets":     (*app).ciSecrets,
	"schedule":    (*app).ciSchedule,
	"gitlab-hook": (*app).ciGitLabHook,
	"runner":      (*app).ciRunner,
	"runners":     (*app).ciRunnersCmd,
	"workflows":   (*app).ciWorkflows,
	"rm":          (*app).ciRemove,
}

func (a *app) ciCmd(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.ciList(ctx, args)
	}
	return a.group(ctx, "ci", ciHelp, ciCommands, args)
}

// ciRepoID is the id of the repository named by its id or its path.
func ciRepoID(ctx context.Context, c *api.Client, idOrPath string) (string, error) {
	if strings.HasPrefix(idOrPath, "ci_") {
		return idOrPath, nil
	}
	r, err := ciRepoOf(ctx, c, idOrPath)
	if err != nil {
		return "", err
	}
	return r.ID, nil
}

// The repository whole, as ciRepoID finds its id: by its id, or by its path among those set up.
func ciRepoOf(ctx context.Context, c *api.Client, idOrPath string) (*api.CIRepo, error) {
	if strings.HasPrefix(idOrPath, "ci_") {
		return c.CIRepo(ctx, idOrPath)
	}
	repos, err := c.CIRepos(ctx)
	if err != nil {
		return nil, err
	}
	want := strings.Trim(strings.TrimSuffix(idOrPath, ".git"), "/")
	for _, r := range repos {
		if strings.EqualFold(r.Repo, want) || strings.EqualFold(r.Host+"/"+r.Repo, want) {
			return &r, nil
		}
	}
	return nil, usagef("no repository %s is set up for CI: wm ci ls lists them, wm ci setup sets one up", idOrPath)
}

func (a *app) ciList(ctx context.Context, args []string) error {
	fs := a.flags("ci ls", "wm ci ls", "The repositories set up for CI, each with its worker's state, and the newest runs.")
	words, err := parse(fs, args)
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
	repos, err := c.CIRepos(ctx)
	if err != nil {
		return err
	}
	runs, err := c.CIRuns(ctx, "", 10)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(map[string]any{"repositories": repos, "runs": runs})
	case a.quiet:
		for _, r := range repos {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	// (first, where a repository's runs can't start)
	for _, r := range repos {
		if r.Alarm != nil && r.Alarm.FixedAt == nil {
			fmt.Fprintln(a.stdout, r.Host+"/"+r.Repo+": "+ciAlarmSaid(*r.Alarm))
		}
	}
	// (and where its branch's rules ask for a change - they do not hold a pull request until its run has passed, or wait for
	// Wheelflow CI's old name - what they wait for and what to change, with where to add the Wheelflow CI app where they ask for it)
	for _, r := range repos {
		if r.Rules != nil && r.Rules.Asking() {
			fmt.Fprintln(a.stdout, r.Host+"/"+r.Repo+": "+r.Rules.Words+ciAddAppSaid(r.Rules))
		}
	}
	t := a.table("ID", "REPOSITORY", "BRANCH", "WORKER", "READY IN")
	for _, r := range repos {
		ready := "-"
		if r.Worker.WarmS != nil {
			ready = fmt.Sprintf("%.0fs", *r.Worker.WarmS)
		}
		t.row(r.ID, r.Host+"/"+r.Repo, or(r.Branch, "-"), r.Worker.State, ready)
	}
	if err := t.flush(); err != nil {
		return err
	}
	if len(runs) > 0 {
		fmt.Fprintln(a.stdout)
		return a.ciRunTable(runs)
	}
	return nil
}

// Where the rules ask for the Wheelflow CI app to be added to the repository: the page to add it on, after their words.
func ciAddAppSaid(r *api.CIRules) string {
	if r.AddApp == nil {
		return ""
	}
	return " Add the app at " + *r.AddApp
}

// Why a repository's runs can't start, and since when - or that they start again.
func ciAlarmSaid(al api.CIAlarm) string {
	if al.FixedAt != nil {
		return "runs start again since " + al.FixedAt.UTC().Format("2006-01-02 15:04") + " UTC (" + al.Words + ")"
	}
	return al.Words + ", since " + al.Since.UTC().Format("2006-01-02 15:04") + " UTC"
}

func (a *app) ciRunTable(runs []api.CIRun) error {
	now := a.now()
	t := a.table("RUN", "REPOSITORY", "WHY", "COMMIT", "STATE", "STEPS", "FIRST FAILURE", "TOOK", "AGO")
	for _, r := range runs {
		commit := "-"
		if r.Commit != nil && len(*r.Commit) >= 8 {
			commit = (*r.Commit)[:8]
		}
		steps := ciCounts(r)
		if ciNothing(r) {
			steps = "nothing to test"
		}
		why := r.Why
		if r.Why == "merge_group" && r.PullRequest != nil {
			why += fmt.Sprintf(" #%d", *r.PullRequest)
		}
		if len(r.Stack) > 0 {
			why += " " + ciStackSaid(r.Stack, false)
		}
		if r.Sealed {
			why += ", sealed"
		}
		t.row(r.ID, r.Repo, why, commit, r.State, steps, secs(r.Timings.FirstFailureS), ciTook(r), age(r.CreatedAt, now))
	}
	return t.flush()
}

// What a run of a merge queue is of, as wm ci show says it - "GitHub's merge queue: #7 into main" for a group of GitHub's, and
// "Wheelflow's merge queue: #7 into main" for a test of Wheelflow's own - "" for any other run. The queue's branch for a group of
// GitHub's is gh-readonly-queue/<branch>/pr-<n>-<commit>; a test of Wheelflow's own is on the branch of its line.
func ciQueueSaid(r api.CIRun) string {
	if r.Why == "queue" {
		said := "Wheelflow's merge queue"
		if r.PullRequest != nil {
			said += fmt.Sprintf(": #%d", *r.PullRequest)
		}
		if r.Branch != nil {
			said += " into " + *r.Branch
		}
		return said
	}
	if r.Why != "merge_group" {
		return ""
	}
	said := "GitHub's merge queue"
	if r.PullRequest != nil {
		said += fmt.Sprintf(": #%d", *r.PullRequest)
	}
	if r.Branch != nil {
		rest, _ := strings.CutPrefix(*r.Branch, "gh-readonly-queue/")
		if i := strings.LastIndexByte(rest, '/'); i > 0 && rest != *r.Branch {
			said += " into " + rest[:i]
		}
	}
	return said
}

// A run's stack as a line: "+#12 +#13" - with the head of each merged, "+#12 (4f2a9c1e) +#13 (77b0e2d4)".
func ciStackSaid(stack []api.CIStacked, heads bool) string {
	said := make([]string, len(stack))
	for i, p := range stack {
		said[i] = fmt.Sprintf("+#%d", p.Pull)
		if heads && p.Head != nil && len(*p.Head) >= 8 {
			said[i] += " (" + (*p.Head)[:8] + ")"
		}
	}
	return strings.Join(said, " ")
}

// A stack's pull request that did not merge cleanly, as wm ci show says it: "#13 with #12 in a.go, b.go" - or "with the branch".
func ciClashSaid(cl api.CIClash) string {
	with := "the branch"
	if cl.With != nil {
		with = fmt.Sprintf("#%d", *cl.With)
	}
	said := fmt.Sprintf("#%d with %s", cl.Pull, with)
	if len(cl.Files) > 0 {
		said += " in " + strings.Join(cl.Files, ", ")
	}
	return said
}

// The pull requests --stack names, in its order: "12,13" - each by its number, or as 12@<commit> for the commit of it to merge.
func ciStackOf(said string) ([]api.CIStacked, error) {
	var out []api.CIStacked
	seen := map[int]bool{}
	for _, part := range strings.Split(said, ",") {
		num, head, pinned := strings.Cut(strings.TrimPrefix(strings.TrimSpace(part), "#"), "@")
		n, err := strconv.Atoi(num)
		if err != nil || n <= 0 || seen[n] || pinned && head == "" {
			return nil, usagef("--stack is pull requests' numbers, each once, in the order they merge - 12,13 - or 12@<commit> for the commit of one")
		}
		seen[n] = true
		p := api.CIStacked{Pull: n}
		if pinned {
			p.Head = &head
		}
		out = append(out, p)
	}
	return out, nil
}

// Whether a run ended passed with nothing to test: a push or pull request whose change reached no step, ended before any copy
// of its worker was made.
func ciNothing(r api.CIRun) bool {
	return r.State == "passed" && r.Steps.Total == 0 && r.Words != nil && strings.HasPrefix(*r.Words, "Nothing to test:")
}

// How long a run took, as a list says it: and where it was much slower than its usual, that usual.
func ciTook(r api.CIRun) string {
	took := secs(r.Timings.TotalS)
	if r.Slow != nil {
		took += fmt.Sprintf(" (slow: usual %.1fs)", float64(r.Slow.UsualMS)/1000)
	}
	return took
}

// By how much a run was slower than its usual, in its alert's words: "2 min 10 s, where it takes 48 s; go test ./api took 1 min
// 10 s more".
func ciSlowSaid(s api.CISlow) string {
	w := ciTookSaid(s.TookMS) + ", where it takes " + ciTookSaid(s.UsualMS)
	if s.Step != nil && s.StepMoreMS != nil {
		w += "; " + *s.Step + " took " + ciTookSaid(*s.StepMoreMS) + " more"
	}
	return w
}

// What a run waits for as it waits to start, in words: "for its copy: No host could take it just then (asked 3 times; next at
// 16:52:10 UTC; until 18:38 UTC at most)".
func ciWaitingSaid(w api.CIWaiting) string {
	s, ok := map[string]string{"worker": "for its worker to be ready", "turn": "its turn for its copy", "copy": "for its copy",
		"again": "to start again", "person": "for a person to start it"}[w.For]
	if !ok {
		s = w.For
	}
	if w.Why != nil {
		s += ": " + strings.TrimSuffix(*w.Why, ".")
	}
	var more []string
	if w.Ahead > 0 {
		more = append(more, fmt.Sprintf("%d ahead of it", w.Ahead))
	}
	if w.Tries > 0 {
		n := fmt.Sprintf("%d times", w.Tries)
		if w.Tries == 1 {
			n = "once"
		}
		if w.For == "again" {
			more = append(more, "started again "+n)
		} else {
			more = append(more, "asked "+n)
		}
	}
	if w.NextTryAt != nil {
		more = append(more, "next at "+w.NextTryAt.UTC().Format("15:04:05 UTC"))
	}
	// (its day too, where it may wait past a day: a person, 30 days)
	until := w.Until.UTC().Format("15:04 UTC")
	if !w.Since.IsZero() && w.Until.Sub(w.Since) > 24*time.Hour {
		until = w.Until.UTC().Format("15:04 UTC, 2 Jan")
	}
	more = append(more, "until "+until+" at most")
	return s + " (" + strings.Join(more, "; ") + ")"
}

// A time to the second: "48 s", "2 min 10 s", "1 h 5 min".
func ciTookSaid(ms int64) string {
	s := max((ms+500)/1000, 1)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600 && s%60 == 0:
		return fmt.Sprintf("%d min", s/60)
	case s < 3600:
		return fmt.Sprintf("%d min %d s", s/60, s%60)
	case s/60%60 == 0:
		return fmt.Sprintf("%d h", s/3600)
	}
	return fmt.Sprintf("%d h %d min", s/3600, s/60%60)
}

func secs(s *float64) string {
	if s == nil {
		return "-"
	}
	return fmt.Sprintf("%.1fs", *s)
}

func ciCounts(r api.CIRun) string {
	s := fmt.Sprintf("%d passed, %d failed", r.Steps.Passed, r.Steps.Failed)
	if r.Steps.Reused > 0 {
		s += fmt.Sprintf(", %d reused", r.Steps.Reused)
	}
	return s
}

func (a *app) ciSetup(ctx context.Context, args []string) error {
	fs := a.flags("ci setup", "wm ci setup <repo> [--branch <branch>] [--project <team>] [--cpus 2] [--secret <NAME>...] [--wait]",
		"Set a repository up for CI. It must be given to the team from a GitHub or GitLab connection first (wm code). Its own "+
			"worker is made - held by you, charged at its size's price and sleeping once idle - and the "+
			"repository is cloned there, its dependencies installed and every step run once, so that every run starts warm.")
	branch := fs.String("branch", "", "the branch its worker follows: the repository's default when left out")
	project := fs.String("project", "", "the team it is set up in: the account's first when left out")
	host := fs.String("host", "", "its host, such as github.com, where two connections have the same path")
	cpus := fs.Int("cpus", 2, "the size of its worker and of each run's copy, Wheelflow's own CI machine: 2 is 2 CPUs and 8 GB (4 and 8 open later)")
	var secrets listFlag
	fs.Var(&secrets, "secret", "a secret of the account its runs get, by its `NAME`; repeat for more (wm secrets)")
	wait := fs.Bool("wait", false, "wait until its worker is ready")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which repository, such as owner/name"); err != nil {
		return err
	}
	if err := ciSecretNames(secrets); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.CreateCIRepo(ctx, api.CIRepoCreate{Repo: words[0], Host: *host, Branch: *branch, Project: *project, CPUs: *cpus, Secrets: secrets})
	if err != nil {
		return err
	}
	for *wait && r.Worker.State != "ready" && r.Worker.State != "failed" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
		if r, err = c.CIRepo(ctx, r.ID); err != nil {
			return err
		}
	}
	return a.ciRepoOut(r)
}

func (a *app) ciRepoOut(r *api.CIRepo) error {
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	d := a.detail()
	d.line("id", r.ID)
	d.line("repository", r.Host+"/"+r.Repo)
	if r.Rules != nil {
		d.line("rules", r.Rules.Words)
		if r.Rules.AddApp != nil {
			d.line("add the app", *r.Rules.AddApp)
		}
	}
	if r.Alarm != nil {
		d.line("alarm", ciAlarmSaid(*r.Alarm))
	}
	d.line("branch", or(r.Branch, "its default"))
	if r.CPUs > 0 {
		// (its memory as the API says it: 4 GB for each CPU on Wheelflow's own CI machines; 2 where an API from before says none)
		memory := r.MemoryGB
		if memory <= 0 {
			memory = 2 * r.CPUs
		}
		d.line("size", fmt.Sprintf("%d CPUs, %d GB", r.CPUs, memory))
	}
	if len(r.Secrets) > 0 {
		to := ""
		if r.SecretsTo != nil && *r.SecretsTo == "workflows" {
			to = " - to its workflow files' jobs alone, each step those it names"
		}
		d.line("secrets", strings.Join(r.Secrets, ", ")+to)
	}
	if r.Schedule != "" {
		next := ""
		if r.ScheduleNext != nil {
			next = ", next " + r.ScheduleNext.UTC().Format("2006-01-02 15:04") + " UTC"
		}
		d.line("schedule", r.Schedule+" (UTC)"+next)
	}
	if r.Timeout != "" {
		d.line("timeout", r.Timeout)
	}
	if r.Keep != "" {
		d.line("logs kept", r.Keep)
	}
	if r.Paused {
		d.line("paused", "no run begins: wm ci set "+r.Repo+" --resume")
	}
	if r.SkipMarked != nil {
		d.line("skip marked", map[bool]string{true: "on", false: "off"}[*r.SkipMarked])
	}
	if r.CancelOlder != nil {
		d.line("older runs", map[bool]string{true: "canceled by a newer commit on their branch, but on " + or(r.Branch, "its default branch"),
			false: "run to their end"}[*r.CancelOlder])
	}
	if r.AgentsRerun != nil {
		d.line("agents", map[bool]string{true: "may run its runs again and open failed ones",
			false: "may not run its runs again or open failed ones; people may"}[*r.AgentsRerun])
	}
	if r.Forks != "" {
		d.line("forks", or(map[string]string{"sealed": "a pull request from a fork runs sealed: no secret, none of what its other runs reach - " +
			"but a workflow's pull_request_target run for it gets the repository's secrets, as on GitHub",
			"off": "a pull request from a fork runs nothing: neither its own runs nor a workflow's pull_request_target run for it"}[r.Forks], r.Forks))
	}
	if r.FirstTimers != "" {
		d.line("first-timers", or(map[string]string{"ask": "a first-time contributor's pull request from a fork, or a Re-run by someone who may not write, waits for a person: wm ci start",
			"run": "a first-time contributor's pull request from a fork, or a Re-run by someone who may not write, runs at once, sealed"}[r.FirstTimers], r.FirstTimers))
	}
	switch r.Queue {
	case "on":
		on := "on for " + or(strings.Join(r.QueueBranches, ", "), or(r.Branch, "its default branch"))
		on += fmt.Sprintf(": %d tested at once, merged by %s", r.QueueDepth, or(r.QueueMethod, "merge"))
		if r.QueueRetryOff {
			on += "; a pull request whose test failed leaves at once"
		} else {
			on += "; a failed test runs once more before its pull request leaves"
		}
		d.line("merge queue", on+" - wm ci queue "+r.Repo)
	case "off":
		d.line("merge queue", "off: wm ci set "+r.Repo+" --queue on")
	}
	if fix := ciFixerSaid(r); fix != "" {
		d.line("clash fixes", fix)
	}
	if r.FixFailures == "pulls" {
		d.line("failing checks", "a pull request whose checks failed is fixed on the account's own Anthropic key - wm ci fixes "+r.Repo)
	}
	if r.RevertBreaks == "pulls" {
		d.line("reverts", "a push that broke "+r.Branch+" is reverted in a pull request of its own - wm ci fixes "+r.Repo)
	}
	if r.Webhook != nil {
		hook := r.Webhook.URL
		if !r.Webhook.On {
			hook += " (off)"
		}
		d.line("webhook", hook)
		if r.Webhook.Secret != "" {
			d.line("its secret", r.Webhook.Secret+" (shown this once: each body's Wheelmachine-Signature is sha256= and its HMAC-SHA256 under it)")
		}
	}
	if r.Alerts != nil {
		al := r.Alerts
		of := []string{}
		for _, s := range []struct {
			on   bool
			name string
		}{{al.Failed, "failed"}, {al.Fixed, "fixed"}, {al.Slow, "slower than usual"}, {al.CantStart, "can't start"}} {
			if s.on {
				of = append(of, s.name)
			}
		}
		d.line("alerts", or(strings.Join(of, ", "), "none")+", to the person who pushed")
		by := []string{}
		if al.Email {
			by = append(by, "e-mail")
		}
		if al.Slack != nil {
			slack := "Slack (" + al.Slack.Host + ", ending " + al.Slack.Ends + ")"
			if !al.Slack.On {
				slack += " off"
			}
			by = append(by, slack)
		}
		d.line("told by", or(strings.Join(by, ", "), "nothing"))
		d.line("repeats", map[bool]string{true: "folded: a failing step is told once on its branch until a run passes there, a slow run once a day", false: "told on every run"}[al.Folded])
	}
	if r.Badge != nil {
		d.line("badge", r.Badge.URL)
		d.line("in a README", r.Badge.Markdown)
	}
	if o := r.OIDC; o != nil {
		// (what a cloud's trust rule names, to paste into it: its issuer, and the subject a run says)
		d.line("cloud sign-in", map[bool]string{true: "on: its runs may sign in to AWS, Google Cloud or Azure with no stored key",
			false: "off: its runs are given no token - wm ci set " + r.Repo + " --oidc on"}[o.On])
		d.line("issuer", o.Issuer)
		if o.Subject != nil {
			d.line("subject", *o.Subject+" (runs on "+or(r.Branch, "its default branch")+")")
		}
		d.line("pull requests", o.PullRequestSubject)
	}
	d.line("worker", r.Worker.State)
	if r.Worker.Machine != nil {
		d.line("machine", *r.Worker.Machine)
	}
	if r.Worker.Words != nil {
		d.line("said", *r.Worker.Words)
	}
	if r.Worker.WarmS != nil {
		d.line("ready in", fmt.Sprintf("%.0fs", *r.Worker.WarmS))
	}
	if b := r.Worker.Behind; b != nil {
		d.line("behind", b.Said(or(r.Branch, "its branch")))
	}
	return d.flush()
}

func (a *app) ciRun(ctx context.Context, args []string) error {
	fs := a.flags("ci run", "wm ci run [<repo>] [--path <folder>] [--commit <sha> | --branch <branch>] [--stack <pulls> | --workflow <file> [--input <name=value>... | --by-hand]] [--machine <id or name> [--folder <path>]] [--only-reached] [--keep-checking] [--watch [--until failure]]",
		"Run a repository's checks on a copy of its warm worker. Run in a folder where you work on the repository - on this "+
			"computer, in your computer in the cloud, or in a sandbox - it checks the changes there: the commits not pushed and the "+
			"files not committed, on the commit they grew from. The repository is the folder's own, and the folder . (--path). On "+
			"this computer the change is read here and sent, at most 4 MB. --machine takes the changes from another, by its id or "+
			"name. With --commit or --branch, or run outside a checkout of it, it checks that commit, or the branch's newest. With "+
			"--stack, pull requests are merged on it first, in their order, as the branch will be once each merges: one that does "+
			"not merge cleanly ends the run failed, saying the files and what it clashes with. With --workflow, one of its GitHub "+
			"workflow files runs alone - by its path, its file's name or its name - every job of it, as a push of the commit runs "+
			"it, each leg a check of its own on GitHub; with --input or --by-hand, as GitHub's Run workflow runs it, given those "+
			"inputs, each one not given its default. The steps the changes reach run first; a step that passed before with the same "+
			"inputs is not run again. With --keep-checking, in a computer in the cloud or a sandbox, its checkout is checked again "+
			"each time the commands and file writes there settle with a newer change: the steps that change reaches run, and the "+
			"answer of each command run there says how the newest run stands.")
	path := fs.String("path", "", "the folder whose changes are checked (default .)")
	machine := fs.String("machine", "", "take the changes from there instead: its id or name")
	folder := fs.String("folder", "", "where the checkout is there (home/... or work/...), where it is not found by itself")
	commit := fs.String("commit", "", "a commit's full hash")
	branch := fs.String("branch", "", "a branch: its newest commit")
	stacked := fs.String("stack", "", "pull requests merged on it first, in their order: 12,13 - 12@<commit> for the commit of one")
	only := fs.Bool("only-reached", false, "run only the steps the changes reach: a quick look, not the commit's check, so not posted to its pull request")
	keep := fs.Bool("keep-checking", false, "in a computer in the cloud or a sandbox, check the checkout again each time its commands and file writes settle with a newer change")
	workflow := fs.String("workflow", "", "one of its GitHub workflow files, run alone: its path, its file's name (ci.yml) or its name")
	var inputs inputFlag
	fs.Var(&inputs, "input", "with --workflow, run it by hand, given this input, as `name=value`; repeat for more (wm ci workflows lists them)")
	byHand := fs.Bool("by-hand", false, "with --workflow, run it by hand, as GitHub's Run workflow does: each input its default but those --input gives")
	watch := fs.Bool("watch", false, "follow it to its end, as wm ci watch does")
	until := fs.String("until", "end", "with --watch, follow it to its end, or to its first failed step: end or failure")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, "which repository"); err != nil {
		return err
	}
	if inputs.refused != "" {
		return usagef("%s", inputs.refused)
	}
	if (inputs.values != nil || *byHand) && *workflow == "" {
		return usagef("--input and --by-hand run a workflow file by hand: give --workflow, the file")
	}
	if *workflow != "" && (*machine != "" || *path != "" || *folder != "" || *stacked != "" || *only) {
		return usagef("--workflow runs every job of a workflow file at a pushed commit: give --commit or --branch with it, or neither for the branch's newest")
	}
	untilFailure, err := ciUntil(*until, *watch)
	if err != nil {
		return err
	}
	if *machine != "" && (*commit != "" || *branch != "") {
		return usagef("give --commit or --branch, or where the changes are: those are checked on the commit they grew from")
	}
	var stack []api.CIStacked
	if *stacked != "" {
		if *machine != "" || *path != "" || *folder != "" {
			return usagef("--stack merges pull requests on a pushed commit: give --commit or --branch with it, or neither for the branch's newest")
		}
		if stack, err = ciStackOf(*stacked); err != nil {
			return err
		}
	}
	// where the changes are, when it is told nothing else: in the computer of the account's or the sandbox it runs in, by the id
	// every command there is given - or else on this computer, where the change is read and sent whole (api.CIChangeOf), and run
	// as the API runs a change read in a machine: the same flags, and the same run
	here, local := "", false
	if *machine == "" && *commit == "" && *branch == "" && len(stack) == 0 && *workflow == "" {
		here = a.getenv(envMachineID)
		local = here == "" && *folder == ""
	}
	if *path != "" && here == "" && !local {
		return usagef("--path is the folder whose changes are checked: give it without --commit, --branch, --machine or --folder")
	}
	repo := ""
	if len(words) == 1 {
		repo = words[0]
	}
	where, checkout, checkoutOrigin := *folder, "", ""
	if here != "" || local || repo == "" {
		dir, err := filepath.Abs(or(*path, "."))
		if err != nil {
			return err
		}
		top, origin, err := checkoutOf(ctx, dir)
		switch {
		case err != nil && (repo == "" || *path != ""):
			return err
		case err == nil && repo == "" && origin == "":
			return usagef("the checkout at %s has no origin: give the repository (owner/name)", top)
		case err == nil && repo == "":
			repo = origin
		}
		if here != "" && err == nil && where == "" {
			where = or(a.folderHere(top), ".")
		}
		// (outside a checkout, as ever: the branch's newest)
		if local && err == nil {
			checkout, checkoutOrigin = top, origin
		}
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	var id string
	var change *api.CIChange
	if checkout != "" {
		// (the repository whole, which the checkout's origin must be; a checkout of another, where this one is named and no folder
		// is, is as outside a checkout of it, as ever: its branch's newest)
		r, err := ciRepoOf(ctx, c, repo)
		if err != nil {
			return err
		}
		if *path != "" || len(words) == 0 || strings.EqualFold(strings.Trim(checkoutOrigin, "/"), r.Repo) {
			if change, err = api.CIChangeOf(ctx, checkout, *r); err != nil {
				return err
			}
		}
		id = r.ID
	} else if id, err = ciRepoID(ctx, c, repo); err != nil {
		return err
	}
	ask := api.CIRunCreate{CIRepo: id, Commit: *commit, Branch: *branch, Folder: where, OnlyReached: *only, Stack: stack, Change: change,
		Workflow: *workflow, Inputs: inputs.values}
	if *byHand && ask.Inputs == nil {
		ask.Inputs = map[string]any{}
	}
	switch {
	case *machine != "":
		if ask.Machine, err = c.FindMachine(ctx, *machine); err != nil {
			return err
		}
	case here != "":
		ask.Machine = here
	}
	if *keep {
		if ask.Machine == "" {
			return usagef("--keep-checking keeps checking a checkout in a computer in the cloud or a sandbox: run it there, or give --machine")
		}
		ask.KeepChecking = true
	}
	r, err := c.CreateCIRun(ctx, ask)
	if err != nil {
		return err
	}
	if *watch {
		return a.ciFollow(ctx, c, r, untilFailure)
	}
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	case r.Workflow != nil:
		fmt.Fprintf(a.stdout, "%s begun, %s: wm ci watch %s\n", r.ID, ciWorkflowSaid(*r), r.ID)
		return nil
	}
	fmt.Fprintf(a.stdout, "%s begun: wm ci watch %s\n", r.ID, r.ID)
	return nil
}

func (a *app) ciWatch(ctx context.Context, args []string) error {
	fs := a.flags("ci watch", "wm ci watch <run> [--until failure]", "Follow a run to its end, each failure said with its file and line as it "+
		"happens - a Go test's said early, while its step still runs, with its test - or, with --until failure, to its first failed "+
		"step, while its other steps still run: a failure said early is shown and followed past, as its step decides. Ends with exit "+
		"code 1 where the run did not pass, or, with --until failure, failed a step. A "+
		"run waiting for a person to start it is said so, with how to start it.")
	until := fs.String("until", "end", "follow it to its end, or to its first failed step: end or failure")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	untilFailure, err := ciUntil(*until, true)
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.CIRun(ctx, words[0])
	if err != nil {
		return err
	}
	return a.ciFollow(ctx, c, r, untilFailure)
}

// Whether a run is followed to its first failed step (--until failure) rather than to its end (--until end, as at first): with
// --watch alone, where a command starts a run.
func ciUntil(until string, watch bool) (bool, error) {
	switch until {
	case "end":
		return false, nil
	case "failure":
		if !watch {
			return false, usagef("--until says how far --watch follows the run: give --watch with it")
		}
		return true, nil
	}
	return false, usagef("--until is end or failure")
}

// A failure said early, plainly: its test and its step, where it failed, and that the step - still running - decides, as its own
// failure takes this one's place, or, where it passes, this one is taken away.
func ciEarlyWords(f api.CIFailure, where string) string {
	test := f.Test
	if test == "" {
		test = "a test"
	}
	return fmt.Sprintf("%s failed in %s%s: its step still runs, and decides", test, f.Step, where)
}

// ciFollow says a run's progress as it comes, and its end - or, untilFailure, its first failed step, the run going on without it.
func (a *app) ciFollow(ctx context.Context, c *api.Client, r *api.CIRun, untilFailure bool) error {
	said := map[string]bool{}
	tell := func(r *api.CIRun) {
		if a.json || a.quiet {
			return
		}
		for _, f := range r.Failures {
			// (a failure said early stands for its step only until the step ends: the step's own failure is said as well, when it
			// comes)
			key := f.Step
			if f.Early {
				key += "\x00early"
			}
			if said[key] {
				continue
			}
			said[key] = true
			where := ""
			if f.File != nil && f.Line != nil {
				where = fmt.Sprintf(" at %s:%d", *f.File, *f.Line)
			}
			if f.Early {
				fmt.Fprintf(a.stdout, "EARLY %s\n", ciEarlyWords(f, where))
			} else {
				fmt.Fprintf(a.stdout, "FAIL %s%s\n", f.Step, where)
			}
			if f.Words != "" {
				fmt.Fprintf(a.stdout, "     %s\n", strings.ReplaceAll(strings.TrimSpace(f.Words), "\n", "\n     "))
			}
		}
	}
	// (a run waiting for a person is not followed: it begins once one starts it)
	if r.State == "waiting" {
		switch {
		case a.json:
			if err := a.printJSON(r); err != nil {
				return err
			}
		case a.quiet:
			fmt.Fprintln(a.stdout, r.ID)
		default:
			fmt.Fprintf(a.stdout, "%s waits for a person to start it: a pull request from a fork. Read its "+
				"change, then: wm ci start %s --watch\n", r.ID, r.ID)
		}
		return &exitError{code: 1}
	}
	state, ended := "", -1
	for r.Going() {
		if !a.json && !a.quiet && (r.State != state || r.Steps.Passed+r.Steps.Failed != ended) {
			fmt.Fprintf(a.stdout, "%s %s: %s of %d\n", r.ID, r.State, ciCounts(*r), r.Steps.Total)
			state, ended = r.State, r.Steps.Passed+r.Steps.Failed
		}
		// (a failure said early fails no step: its run's failures say it, while its step still runs)
		if r.Steps.Failed > 0 || len(r.Failures) > 0 {
			// (its failures as they come: read whole, for their words)
			whole, err := c.CIRun(ctx, r.ID)
			if err == nil {
				tell(whole)
			} else {
				whole = r
			}
			// (its first failure is said the moment its step fails, while the others still run: an agent, or a person, starts on
			// it then, and the run goes on without them - unless it ended meanwhile, and is said as any end is. One said early
			// is shown, and followed past: it fails no step, and its step, still running, may take it back - api.CIRun.StepFailed)
			if untilFailure && !whole.Going() {
				r = whole
				continue
			}
			if untilFailure && whole.StepFailed() {
				switch {
				case a.json:
					if err := a.printJSON(whole); err != nil {
						return err
					}
				case a.quiet:
					fmt.Fprintln(a.stdout, whole.ID)
				default:
					fmt.Fprintf(a.stdout, "%s failed a step and still runs: wm ci watch %s follows it to its end\n", whole.ID, whole.ID)
				}
				return &exitError{code: 1}
			}
		}
		next, err := c.WaitCIRun(ctx, r.ID, r, 60*time.Second)
		if err != nil {
			return err
		}
		r = next
	}
	whole, err := c.CIRun(ctx, r.ID)
	if err != nil {
		return err
	}
	if a.json {
		if err := a.printJSON(whole); err != nil {
			return err
		}
	} else {
		tell(whole)
		if !a.quiet {
			fmt.Fprintf(a.stdout, "%s %s: %s of %d in %s (first failure %s)\n", whole.ID, whole.State, ciCounts(*whole), whole.Steps.Total,
				secs(whole.Timings.TotalS), secs(whole.Timings.FirstFailureS))
			if whole.Words != nil {
				fmt.Fprintln(a.stdout, *whole.Words)
			}
			if whole.Machine != nil && whole.KeptUntil != nil {
				fmt.Fprintf(a.stdout, "its copy %s is kept until %s, the repository at home/ci/repo: wm ssh %s\n", *whole.Machine,
					whole.KeptUntil.Local().Format("15:04"), *whole.Machine)
			}
			// (a workflow's run's legs, those that failed first; and where a failed step's log is read)
			if len(whole.Jobs) > 0 {
				fmt.Fprintln(a.stdout)
				if err := a.ciJobsOut(whole.Jobs); err != nil {
					return err
				}
			}
			if whole.Workflow != nil && len(whole.Failures) > 0 {
				fmt.Fprintf(a.stdout, "\nthe end of its first failed step's log: wm ci log %s\n", whole.ID)
			}
		} else {
			fmt.Fprintln(a.stdout, whole.ID)
		}
	}
	if whole.State != "passed" {
		return &exitError{code: 1}
	}
	return nil
}

func (a *app) ciShow(ctx context.Context, args []string) error {
	fs := a.flags("ci show", "wm ci show <run>|<repo>", "One run: its state, its timings, each failure and each of its steps. Or one "+
		"repository, by its id or its path: its settings, and the issuer and subjects its runs sign in to AWS, Google Cloud or Azure "+
		"with - to paste into a cloud's trust rule.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run or repository"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	// (a repository, by its id or its path - a run is named by its id alone, cir_...)
	if !strings.HasPrefix(words[0], "cir_") {
		id, err := ciRepoID(ctx, c, words[0])
		if err != nil {
			return err
		}
		repo, err := c.CIRepo(ctx, id)
		if err != nil {
			return err
		}
		return a.ciRepoOut(repo)
	}
	r, err := c.CIRun(ctx, words[0])
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	d := a.detail()
	d.line("id", r.ID)
	d.line("repository", r.Repo)
	d.line("why", r.Why)
	if r.Workflow != nil {
		d.line("workflow", ciWorkflowSaid(*r))
		if r.Event != nil && *r.Event != r.Why {
			d.line("event", *r.Event)
		}
		for _, name := range slices.Sorted(maps.Keys(r.Inputs)) {
			d.line("input", fmt.Sprintf("%s = %v", name, r.Inputs[name]))
		}
	}
	if r.Title != nil {
		d.line("title", *r.Title)
	}
	if q := ciQueueSaid(*r); q != "" {
		d.line("queue", q)
	}
	if len(r.Stack) > 0 {
		d.line("stack", ciStackSaid(r.Stack, true))
	}
	if r.Tree != nil {
		d.line("tree", *r.Tree)
	}
	if r.Clash != nil {
		d.line("clash", ciClashSaid(*r.Clash))
	}
	if r.Sealed {
		d.line("sealed", "a pull request from a fork: run with no secret and none of what the repository's other runs reach")
	}
	if r.Commit != nil {
		d.line("commit", *r.Commit)
	}
	d.line("state", r.State)
	if r.Words != nil {
		d.line("said", *r.Words)
	}
	for _, t := range r.Retried {
		// (each time it was started again by itself, after it could not start on Wheelmachine's side: when, and why)
		d.line("started again", t.At.UTC().Format("2006-01-02 15:04")+" UTC, after: "+t.Words)
	}
	if r.State == "waiting" {
		d.line("start it", "wm ci start "+r.ID+" --watch, once you have read its change")
	}
	if r.Waiting != nil {
		// (what it waits for as it waits to start: why, how often it was tried and when next, its place, and until when at most)
		d.line("waiting", ciWaitingSaid(*r.Waiting))
	}
	if r.Workflow != nil {
		d.line("legs", ciCounts(*r)+fmt.Sprintf(" of %d", r.Steps.Total))
	} else {
		d.line("steps", ciCounts(*r)+fmt.Sprintf(" of %d", r.Steps.Total))
	}
	d.line("copy made in", secs(r.Timings.CopyS))
	if r.Timings.WaitedS != nil && *r.Timings.WaitedS >= 0.05 {
		d.line("waited to start", secs(r.Timings.WaitedS))
	}
	d.line("first failure", secs(r.Timings.FirstFailureS))
	d.line("took", secs(r.Timings.TotalS))
	if r.Slow != nil {
		d.line("slower than usual", ciSlowSaid(*r.Slow))
	}
	if r.CoveragePercent != nil {
		d.line("coverage", fmt.Sprintf("%.1f%%", *r.CoveragePercent))
	}
	if r.Tests != nil {
		d.line("tests", ciTestCountsSaid(*r.Tests))
	}
	if r.Machine != nil {
		d.line("machine", *r.Machine)
	}
	if r.RerunOf != nil {
		d.line("runs again", *r.RerunOf)
	}
	switch {
	case r.Job != nil && r.Workflow != nil:
		d.line("job", *r.Job+" and the jobs that need it, every other kept as it ended there")
	case r.Job != nil:
		d.line("job", *r.Job+" alone, every other job kept as it ended there")
	}
	for _, f := range r.Failures {
		where := ""
		if f.File != nil && f.Line != nil {
			where = fmt.Sprintf(" at %s:%d", *f.File, *f.Line)
		}
		if f.Early {
			d.line("failed early", ciEarlyWords(f, where))
			continue
		}
		d.line("failed", f.Step+where)
	}
	if err := d.flush(); err != nil {
		return err
	}
	if len(r.StepList) > 0 {
		fmt.Fprintln(a.stdout)
		t := a.table("STEP", "STATE", "TOOK", "WHEN")
		for _, s := range r.StepList {
			t.row(s.Step, s.State, fmt.Sprintf("%.1fs", s.S), s.Phase)
		}
		if err := t.flush(); err != nil {
			return err
		}
	}
	if len(r.Jobs) > 0 {
		fmt.Fprintln(a.stdout)
		return a.ciJobsOut(r.Jobs)
	}
	return nil
}

// The inputs a workflow file is run by hand with, by their names, as --input gives them: each name=value once.
type inputFlag struct {
	values map[string]any
	// the first refusal, said once every flag is read
	refused string
}

func (f *inputFlag) String() string { return "" }

func (f *inputFlag) Set(given string) error {
	name, value, ok := strings.Cut(given, "=")
	_, twice := f.values[name]
	switch {
	case f.refused != "":
	case !ok || strings.TrimSpace(name) == "":
		f.refused = "--input is name=value, such as --input environment=staging (name= for an empty value)"
	case twice:
		f.refused = "--input " + name + " is given twice: give it once"
	default:
		if f.values == nil {
			f.values = map[string]any{}
		}
		f.values[name] = value
	}
	return nil
}

// A workflow run's legs as a table, those that failed first: each one's state, how long it took and what was said of it - and of
// one a run of it again kept as it ended, the attempt it ran in.
func (a *app) ciJobsOut(jobs []api.CIJob) error {
	t := a.table("JOB", "STATE", "TOOK", "SAID")
	for _, j := range ciJobsFailedFirst(jobs) {
		said := ""
		if j.Words != nil {
			said = *j.Words
		}
		if j.ReusedFrom != nil {
			said = strings.TrimSuffix(fmt.Sprintf("kept as it ended in attempt %d: %s", j.Attempt, said), ": ")
		}
		t.row(j.Name, strings.ReplaceAll(j.State, "_", " "), secs(j.TookS), said)
	}
	return t.flush()
}

// A workflow's run as a line: "CI (.github/workflows/ci.yml), run 12" - and its attempt, where it is a run of it again.
func ciWorkflowSaid(r api.CIRun) string {
	said := r.Workflow.Name
	if r.Workflow.Path != r.Workflow.Name {
		said += " (" + r.Workflow.Path + ")"
	}
	if r.Number != nil {
		said += fmt.Sprintf(", run %d", *r.Number)
	}
	if r.Attempt != nil && *r.Attempt > 1 {
		said += fmt.Sprintf(", attempt %d", *r.Attempt)
	}
	return said
}

// A workflow run's legs, those that failed first, each kept in its order.
func ciJobsFailedFirst(jobs []api.CIJob) []api.CIJob {
	out := make([]api.CIJob, 0, len(jobs))
	for _, failed := range []bool{true, false} {
		for _, j := range jobs {
			if (j.State == "failed") == failed {
				out = append(out, j)
			}
		}
	}
	return out
}

func (a *app) ciTests(ctx context.Context, args []string) error {
	fs := a.flags("ci tests", "wm ci tests <run> [--failed] [--state <state>] [--name <part>] [--limit <n>]",
		"A run's tests, those that failed first: each one's suite, state and time, and of one that failed, where and what it said.")
	failed := fs.Bool("failed", false, "those that failed alone")
	state := fs.String("state", "", "those of one state alone: passed, failed, skipped or flaky")
	name := fs.String("name", "", "those with this in their names alone")
	limit := fs.Int("limit", 100, "at most this many")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	switch {
	case *failed && *state != "" && *state != "failed":
		return usagef("--failed and --state %s ask for different tests", *state)
	case *failed:
		*state = "failed"
	}
	if *limit < 1 {
		return usagef("--limit is at least 1")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	// (page after page, up to the limit)
	var tests []api.CITest
	page := &api.CITestPage{}
	for after := ""; len(tests) < *limit; after = *page.Next {
		if page, err = c.CIRunTests(ctx, words[0], *state, *name, min(*limit-len(tests), 200), after); err != nil {
			return err
		}
		tests = append(tests, page.Data...)
		if page.Next == nil || len(page.Data) == 0 {
			break
		}
	}
	switch {
	case a.json:
		return a.printJSON(map[string]any{"counts": page.Counts, "left_out": page.LeftOut, "tests": tests})
	case a.quiet:
		for _, x := range tests {
			fmt.Fprintln(a.stdout, x.Name)
		}
		return nil
	}
	said := ciTestCountsSaid(page.Counts)
	if page.LeftOut > 0 {
		said += fmt.Sprintf("; %d not listed, past what a run keeps", page.LeftOut)
	}
	if page.Counts == (api.CITestCounts{}) {
		said = "no test's result was kept: its steps ran no Go test and wrote no JUnit report"
	}
	fmt.Fprintln(a.stdout, said)
	if len(tests) == 0 {
		return nil
	}
	fmt.Fprintln(a.stdout)
	t := a.table("TEST", "SUITE", "STATE", "TOOK", "WHERE")
	for _, x := range tests {
		where := "-"
		if x.File != nil {
			where = *x.File
			if x.Line != nil {
				where += fmt.Sprintf(":%d", *x.Line)
			}
		}
		t.row(x.Name, x.Suite, x.State, ciTestTook(x.MS), where)
	}
	if err := t.flush(); err != nil {
		return err
	}
	// (below, what each that failed said: a line at a time, nothing in it that moves or hides what follows)
	for _, x := range tests {
		if x.Words == nil || x.State != "failed" && x.State != "flaky" {
			continue
		}
		fmt.Fprintf(a.stdout, "\n%s %s\n", map[string]string{"failed": "FAIL", "flaky": "FLAKY"}[x.State], cell(x.Name))
		for _, l := range strings.Split(strings.TrimSpace(*x.Words), "\n") {
			if strings.TrimSpace(l) != "" {
				fmt.Fprintf(a.stdout, "     %s\n", cell(l))
			}
		}
	}
	if page.Next != nil {
		fmt.Fprintf(a.stdout, "\nthere are more than these %d: --limit lists more\n", len(tests))
	}
	return nil
}

func (a *app) ciFiles(ctx context.Context, args []string) error {
	fs := a.flags("ci files", "wm ci files <run> [--get <name> [--to <file>]] [--limit <n>]",
		"The files a run saved as it ended - those its repository's settings name in [files] save - each its name and size; or one "+
			"of them by its name, written whole beside you under its own name.")
	get := fs.String("get", "", "this file alone, by its name as the list says it")
	to := fs.String("to", "", "where --get writes it: a file, a folder, or - for the output")
	limit := fs.Int("limit", 1000, "list at most this many")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	if *to != "" && *get == "" {
		return usagef("--to says where a file goes: say which with --get")
	}
	if *limit < 1 {
		return usagef("--limit is at least 1")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	if *get != "" {
		return a.ciFileGet(ctx, c, words[0], *get, *to)
	}
	// (page after page, up to the limit)
	var files []api.CIFile
	page := &api.CIFilePage{}
	for after := ""; len(files) < *limit; after = *page.Next {
		if page, err = c.CIRunFiles(ctx, words[0], min(*limit-len(files), 200), after); err != nil {
			return err
		}
		files = append(files, page.Data...)
		if page.Next == nil || len(page.Data) == 0 {
			break
		}
	}
	switch {
	case a.json:
		return a.printJSON(map[string]any{"files": files, "left_out": page.LeftOut, "words": page.Words})
	case a.quiet:
		for _, f := range files {
			fmt.Fprintln(a.stdout, f.Name)
		}
		return nil
	}
	if len(files) > 0 {
		t := a.table("NAME", "SIZE")
		for _, f := range files {
			t.row(f.Name, humanBytes(float64(f.Size)))
		}
		if err := t.flush(); err != nil {
			return err
		}
	}
	if page.Words != nil {
		if len(files) > 0 {
			fmt.Fprintln(a.stdout)
		}
		fmt.Fprintln(a.stdout, cell(*page.Words))
	}
	if page.Next != nil {
		fmt.Fprintf(a.stdout, "\nthere are more than these %d: --limit lists more\n", len(files))
	}
	return nil
}

// A file a run saved, written whole where `to` says: beside you under its own name where it says nothing, into a folder it names,
// or to the output with -.
func (a *app) ciFileGet(ctx context.Context, c *api.Client, run, name, to string) error {
	toStdout := to == "-"
	target := to
	switch {
	case to == "":
		target = path.Base(name)
	case !toStdout:
		if st, err := os.Stat(to); err == nil && st.IsDir() || strings.HasSuffix(to, "/") || strings.HasSuffix(to, string(os.PathSeparator)) {
			target = filepath.Join(to, path.Base(name))
		}
	}
	file, err := c.CIRunFile(ctx, run, name)
	if err != nil {
		return err
	}
	defer file.Close()
	var body io.Reader = file
	var m *meter
	if a.showMeter(toStdout) {
		m = newMeter(a.stderr, "copying "+name, file.Size, time.Now)
		body = &metered{r: file, m: m}
	}
	if toStdout {
		_, err = io.Copy(a.stdout, body)
	} else {
		err = writeWhole(target, body)
	}
	if m != nil {
		m.finish()
	}
	return err
}

// wm ci log: the end of a step's log, passed or failed, as its run keeps it - for as long as its repository keeps its runs' logs.
func (a *app) ciLog(ctx context.Context, args []string) error {
	fs := a.flags("ci log", "wm ci log <run> [--job <name>] [--step <n|name>]",
		"The end of the log of a step of a run, passed or failed, its last 64 KB, as text. With no --step, the run's first failure's "+
			"- or, with --job, in a run of a GitHub workflow, that job's first failed step's. --step names the step as wm ci show "+
			"lists it - in a run of a GitHub workflow, its job's name and its own, such as \"test (18) / Run make\" - or with --job by "+
			"its number or its name in that job. A step that did not run - its earlier pass reused, or skipped - has no log.")
	job := fs.String("job", "", "in a run of a GitHub workflow, one of its legs: its `name`, such as \"test (18)\", its id, or its job's key where it has one leg")
	step := fs.String("step", "", "the step: its name as wm ci show lists it, or with --job its `number` or its name")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	s, j := strings.TrimSpace(*step), strings.TrimSpace(*job)
	if s == "" {
		r, err := c.CIRun(ctx, words[0])
		if err != nil {
			return err
		}
		if s, err = ciFirstFailed(*r, j); err != nil {
			return err
		}
	}
	body, err := c.CIRunLog(ctx, words[0], s, j)
	if err != nil {
		return err
	}
	defer body.Close()
	if a.json {
		text, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		out := map[string]any{"run": words[0], "job": nil, "step": s, "log": string(text)}
		if j != "" {
			out["job"] = j
		}
		return a.printJSON(out)
	}
	_, err = io.Copy(a.stdout, body)
	return err
}

// The step whose log wm ci log reads where none is named: the run's first failure - or, with a job, in a run of a GitHub workflow,
// that leg's first failed step, by its number. (A run of the checks Wheelflow finds has no job: the API says so.)
func ciFirstFailed(r api.CIRun, job string) (string, error) {
	if job == "" || r.Workflow == nil {
		if len(r.Failures) == 0 {
			return "", fmt.Errorf("no step of %s failed: say which step's log to read with --step", r.ID)
		}
		return r.Failures[0].Step, nil
	}
	var legs []api.CIJob
	for _, l := range r.Jobs {
		if l.ID == job || l.Name == job {
			legs = []api.CIJob{l}
			break
		}
		if l.Key == job {
			legs = append(legs, l)
		}
	}
	switch {
	case len(legs) == 0:
		return "", fmt.Errorf("no job %s in %s: wm ci show %s lists its jobs", job, r.ID, r.ID)
	case len(legs) > 1:
		return "", usagef("its job %s has %d legs: say which with --job, by its name, such as %q", job, len(legs), legs[0].Name)
	}
	for _, s := range legs[0].Steps {
		if s.State == "failed" {
			return strconv.Itoa(s.Number), nil
		}
	}
	// (its steps left out of what it kept, where they were too many: its failures are kept before them)
	if len(legs[0].Failures) > 0 {
		return legs[0].Failures[0].Step, nil
	}
	return "", fmt.Errorf("no step of %s failed: say which step's log to read with --step, by its number or its name", legs[0].Name)
}

// How many of a run's tests passed and failed, and were skipped and flaky where any were.
func ciTestCountsSaid(n api.CITestCounts) string {
	s := fmt.Sprintf("%d passed, %d failed", n.Passed, n.Failed)
	if n.Skipped > 0 {
		s += fmt.Sprintf(", %d skipped", n.Skipped)
	}
	if n.Flaky > 0 {
		s += fmt.Sprintf(", %d flaky (failed, then passed run again)", n.Flaky)
	}
	return s
}

// How long a test took: "12ms", "1.3s".
func ciTestTook(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000)
}

func (a *app) ciRuns(ctx context.Context, args []string) error {
	fs := a.flags("ci runs", "wm ci runs [<repo>] [--limit <n>]", "Runs, the newest first: of one repository, or of every one.")
	limit := fs.Int("limit", 20, "at most this many")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, ""); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id := ""
	if len(words) == 1 {
		if id, err = ciRepoID(ctx, c, words[0]); err != nil {
			return err
		}
	}
	runs, err := c.CIRuns(ctx, id, *limit)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(runs)
	case a.quiet:
		for _, r := range runs {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	return a.ciRunTable(runs)
}

func (a *app) ciKeep(ctx context.Context, args []string) error {
	fs := a.flags("ci keep", "wm ci keep <run> --minutes <n>", "Keep a failed run's copy this many minutes from now, at most a day.")
	minutes := fs.Int("minutes", 60, "how long from now")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.KeepCIRun(ctx, words[0], *minutes)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(r)
	}
	if r.KeptUntil != nil && r.Machine != nil {
		fmt.Fprintf(a.stdout, "%s is kept until %s\n", *r.Machine, r.KeptUntil.Local().Format("2006-01-02 15:04"))
	}
	return nil
}

func (a *app) ciCancel(ctx context.Context, args []string) error {
	fs := a.flags("ci cancel", "wm ci cancel <run>", "Stop a run: its copy is deleted.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.CancelCIRun(ctx, words[0])
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(r)
	}
	fmt.Fprintf(a.stdout, "%s %s\n", r.ID, r.State)
	return nil
}

func (a *app) ciRerun(ctx context.Context, args []string) error {
	fs := a.flags("ci rerun", "wm ci rerun <run> [--job <name> | --failed] [--watch [--until failure]]",
		"Run a run that ended again, as a new run at its commit: all of its checks, each run again and none reused from a pass "+
			"before (wm ci run of the same commit reuses what passed), or with --job one job alone - a step's name, as "+
			"wm ci show lists it - run again whatever it passed with, every other job kept as it ended. The new run's result is all "+
			"of theirs. A run of a GitHub workflow file runs again as its next attempt, at the same commit and as the same event: "+
			"all of it, as GitHub's Re-run all jobs does; or with --job one leg - by its id, its name, such as test (18), or its "+
			"job's key, each of whose legs runs - or with --failed each leg that failed or was canceled, as GitHub's Re-run failed "+
			"jobs does. Each runs with the legs that need it; every other leg is kept as it ended, and gives those that run its "+
			"outputs and artifacts.")
	job := fs.String("job", "", "one job alone: a step's `name`, as wm ci show lists it - or one leg of a GitHub workflow's run")
	failed := fs.Bool("failed", false, "in a GitHub workflow's run, each leg that failed or was canceled")
	watch := fs.Bool("watch", false, "follow it to its end, as wm ci watch does")
	until := fs.String("until", "end", "with --watch, follow it to its end, or to its first failed step: end or failure")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	if *failed && strings.TrimSpace(*job) != "" {
		return usagef("give --job or --failed, not both")
	}
	untilFailure, err := ciUntil(*until, *watch)
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.RerunCIRun(ctx, words[0], strings.TrimSpace(*job), *failed)
	if err != nil {
		return err
	}
	if *watch {
		return a.ciFollow(ctx, c, r, untilFailure)
	}
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	fmt.Fprintf(a.stdout, "%s begun: wm ci watch %s\n", r.ID, r.ID)
	return nil
}

func (a *app) ciStart(ctx context.Context, args []string) error {
	fs := a.flags("ci start", "wm ci start <run> [--watch [--until failure]]",
		"Start a run that waits for a person: a first-time contributor's pull request from a fork, or a Re-run on GitHub of a "+
			"fork's pull request by someone who may not write to the repository. It runs sealed - with no "+
			"secret and none of what the repository's other runs reach - and its result goes to GitHub as any run's does. Its code "+
			"is a stranger's: read its change first.")
	watch := fs.Bool("watch", false, "follow it to its end, as wm ci watch does")
	until := fs.String("until", "end", "with --watch, follow it to its end, or to its first failed step: end or failure")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which run"); err != nil {
		return err
	}
	untilFailure, err := ciUntil(*until, *watch)
	if err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.StartCIRun(ctx, words[0])
	if err != nil {
		return err
	}
	if *watch {
		return a.ciFollow(ctx, c, r, untilFailure)
	}
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	fmt.Fprintf(a.stdout, "%s begun, sealed: wm ci watch %s\n", r.ID, r.ID)
	return nil
}

// Secrets' names as the API takes them: capitals, digits and _.
func ciSecretNames(names []string) error {
	for _, n := range names {
		if !api.ValidSecretName(n) {
			return usagef("%q is not a secret's name: capitals, digits and _, such as DEPLOY_TOKEN", n)
		}
	}
	return nil
}

func (a *app) ciSecrets(ctx context.Context, args []string) error {
	fs := a.flags("ci secrets", "wm ci secrets <repo> <NAME>... | --none",
		"Give a repository's runs secrets of the account's, by their names - all of them as they are to be - as environment "+
			"variables of their steps. A run of a push, a pull request or a commit gets them; a run of a checkout's changes not yet "+
			"pushed gets none, nor does its worker, and no run writes their values in its logs. Needs the secrets scope; in an "+
			"organisation its owners and admins give them.")
	none := fs.Bool("none", false, "take every one away")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1+64, "which repository, and the secrets' names"); err != nil {
		return err
	}
	names := words[1:]
	switch {
	case *none && len(names) > 0:
		return usagef("--none, or names: not both")
	case !*none && len(names) == 0:
		return usagef("name the secrets its runs are given, or --none for none")
	}
	if err := ciSecretNames(names); err != nil {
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
	r, err := c.SetCIRepoSecrets(ctx, id, names)
	if err != nil {
		return err
	}
	return a.ciRepoOut(r)
}

func (a *app) ciSchedule(ctx context.Context, args []string) error {
	fs := a.flags("ci schedule", `wm ci schedule <repo> "<minute> <hour> <day> <month> <weekday>" | --none`,
		"Run a repository's checks by themselves on a schedule, in UTC - such as \"0 3 * * *\" for 03:00 every day, at most "+
			"every five minutes: the branch its worker follows, at its newest commit, given its secrets as a push's run is.")
	none := fs.Bool("none", false, "never: take its schedule away")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which repository, and when it runs"); err != nil {
		return err
	}
	switch {
	case *none && len(words) == 2:
		return usagef("--none, or a schedule: not both")
	case !*none && len(words) == 1:
		return usagef(`say when it runs, such as "0 3 * * *", or --none for never`)
	}
	when := ""
	if len(words) == 2 {
		when = words[1]
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	r, err := c.SetCIRepoSchedule(ctx, id, when)
	if err != nil {
		return err
	}
	return a.ciRepoOut(r)
}

func (a *app) ciSet(ctx context.Context, args []string) error {
	fs := a.flags("ci set", "wm ci set <repo> [--timeout 15m|30m|1h|6h] [--keep 7d|30d|90d] [--new-badge] [--pause | --resume] [--skip-marked on|off] [--cancel-older on|off] [--agents-rerun on|off] [--forks sealed|off] [--first-timers ask|run] [--secrets-to all|workflows] [--oidc on|off] [--queue on|off] [--queue-branches <branches>|none] [--queue-depth <n>] [--queue-method merge|squash|rebase] [--queue-retry on|off] [--fix-clashes queue|off] [--fix-scope clashes|wide] [--fix-failures pulls|off] [--revert-breaks pulls|off] [--fix-model <model>] [--fix-cap <usd>] [--fix-month <usd>] [--cpus 2] [--webhook <url>|on|off|none] [--alert-failed|--alert-fixed|--alert-slow|--alert-cant-start|--alert-email|--alert-folded on|off] [--slack <url>|on|off|none]",
		"Change a repository's CI settings: in an organisation, its owners and admins do. Only those named change. Its badge - a "+
			"picture of its newest result, read with no key - is at the address it shows, in the README line beside it.")
	timeout := fs.String("timeout", "", "how long a run may go before it is stopped, failed: 15m, 30m, 1h or 6h")
	keep := fs.String("keep", "", "how long a run's logs are kept after it ends: 7d, 30d or 90d")
	newBadge := fs.Bool("new-badge", false, "give its badge a new address: the one before answers no more")
	pause := fs.Bool("pause", false, "pause it: a push, a pull request or a schedule begins no run, and wm ci run is refused")
	resume := fs.Bool("resume", false, "resume it: its runs begin again")
	webhook := fs.String("webhook", "", "an https:// `address` each run's end is sent to as JSON, signed under a secret shown this once; on or off for its switch, none to take it away")
	cpus := fs.Int("cpus", 0, "how many CPUs its worker and each run's copy have, Wheelflow's own CI machines, with 4 GB each: 2 (4 and 8 open later) - its worker is made at it when it is next made warm")
	skipMarked := fs.String("skip-marked", "", "on, as it is at first: a push whose newest commit's message holds [skip ci], [ci skip], [no ci], [skip actions] or [actions skip] begins no run; off runs those too")
	agentsRerun := fs.String("agents-rerun", "", "on, as it is at first: agents may run its runs again, or one job of a run, and open a failed run where it failed; off refuses them, never a person")
	forks := fs.String("forks", "", "sealed, as it is at first: a pull request from a fork runs with no secret and none of what the repository's other runs reach, its pull request's commit alone fetched - but a workflow's pull_request_target run for it runs the default branch's code with the repository's secrets, as on GitHub; off runs neither")
	firstTimers := fs.String("first-timers", "", "ask, as it is at first: a first-time contributor's pull request from a fork, and a Re-run on GitHub of a fork's pull request by someone who may not write, wait for a person to start them - wm ci start, or Run it on GitHub; run starts them at once, sealed")
	secretsTo := fs.String("secrets-to", "", "which runs get its secrets (wm ci secrets): all, as it is at first, or workflows - the jobs of its workflow files alone, where a step gets only the secrets it names, as on GitHub, and a run of the checks Wheelflow finds gets none. Said by those who may give secrets")
	oidc := fs.String("oidc", "", "on, as it is at first: each run's steps may sign in to AWS, Google Cloud or Azure with a token of their own and no stored key - wm ci show says the issuer and subject a cloud's trust rule names; off gives them none")
	queue := fs.String("queue", "", "on: its merge queue, for a repository on GitHub - each pull request added with wm ci queue add is tested as the branch will be once it merges, and merged once its test passed; off, as it is at first, takes every pull request out")
	queueBranches := fs.String("queue-branches", "", "the `branches` its merge queue is on for, by commas - names, or patterns such as release/*; none for the branch its worker follows, as at first")
	queueDepth := fs.Int("queue-depth", 0, "how many of a line its merge queue tests at once, 1 to 20: 5 at first")
	queueMethod := fs.String("queue-method", "", "how its merge queue merges a pull request on GitHub: merge, as at first, squash or rebase")
	queueRetry := fs.String("queue-retry", "", "on, as it is at first: a pull request whose test failed is tested once more before it leaves its line; off takes it out at once")
	fixClashes := fs.String("fix-clashes", "", "queue, as it is at first where the account keeps an Anthropic key as the secret ANTHROPIC_API_KEY: a pull request in its merge queue that clashes with its branch is fixed - wm ci fix says how - and tested again; off takes it out, clashing")
	fixFailures := fs.String("fix-failures", "", "pulls: a pull request of its own whose checks failed is fixed with nobody asking, on the account's own Anthropic key - its code, never a test - and pushed once the steps that failed ran again and passed; off, as it is at first, leaves that to its people")
	revertBreaks := fs.String("revert-breaks", "", "pulls: a push to the branch its worker follows whose checks failed, where the push before it passed, is reverted with nobody asking - in a pull request of its own, opened once the steps that failed ran again on the revert and passed; nothing is pushed to the branch itself. off, as it is at first, leaves that to its people")
	fixScope := fs.String("fix-scope", "", "what a fix may change: clashes, as at first - the clashing lines alone, and the lock files beside them - or wide, a little more where it needs it, 20 files and 400 lines at most")
	fixModel := fs.String("fix-model", "", "the model that fixes its clashes: Sonnet 5.5 at first")
	fixCap := fs.Float64("fix-cap", 0, "the most a fix may cost on the account's Anthropic key, in dollars, 0.25 to 20: 2 at first")
	fixMonth := fs.Float64("fix-month", 0, "the most a month of its fixes may cost, in dollars, 1 to 1000: 50 at first")
	cancelOlder := fs.String("cancel-older", "", "on, as it is at first: a push's or a pull request's run on a branch cancels the runs a push or a pull request began there before it that are still going - never on the branch its worker follows, nor a run asked for with wm ci run; off lets them run to their end")
	// its alerts, each on at first, to the person who pushed
	alerts := []struct {
		name, flag string
		on         *string
	}{
		{"failed", "alert-failed", fs.String("alert-failed", "", "on, as it is at first: the person who pushed is told when a run fails; off tells nobody")},
		{"fixed", "alert-fixed", fs.String("alert-fixed", "", "on, as it is at first: they are told when a run passes on a branch whose run before it failed")},
		{"slow", "alert-slow", fs.String("alert-slow", "", "on, as it is at first: they are told when a run took more than 1.5 times its usual, and 30 seconds more at least - the median of the last 20 passed runs of its kind")},
		{"cant_start", "alert-cant-start", fs.String("alert-cant-start", "", "on, as it is at first: they and their agents are told when runs can't start")},
		{"email", "alert-email", fs.String("alert-email", "", "on, as it is at first: its alerts go by e-mail")},
		{"folded", "alert-folded", fs.String("alert-folded", "", "on, as it is at first: a failing step is told once on its branch until a run passes there, and a slow run once a day of the same kind and step; off tells every run")},
	}
	slack := fs.String("slack", "", "a Slack incoming webhook's `address` its alerts go to as well, https://hooks.slack.com/services/... - never shown again but for its last 4 characters; on or off for its switch, none to take it away")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which repository"); err != nil {
		return err
	}
	ask := map[string]any{}
	if *timeout != "" {
		ask["timeout"] = *timeout
	}
	if *keep != "" {
		ask["keep"] = *keep
	}
	if *newBadge {
		ask["new_badge"] = true
	}
	if *pause && *resume {
		return usagef("give --pause or --resume, not both")
	}
	if *pause || *resume {
		ask["paused"] = *pause
	}
	switch strings.ToLower(strings.TrimSpace(*skipMarked)) {
	case "":
	case "on":
		ask["skip_marked"] = true
	case "off":
		ask["skip_marked"] = false
	default:
		return usagef("--skip-marked is on or off")
	}
	switch strings.ToLower(strings.TrimSpace(*cancelOlder)) {
	case "":
	case "on":
		ask["cancel_older"] = true
	case "off":
		ask["cancel_older"] = false
	default:
		return usagef("--cancel-older is on or off")
	}
	switch strings.ToLower(strings.TrimSpace(*agentsRerun)) {
	case "":
	case "on":
		ask["agents_rerun"] = true
	case "off":
		ask["agents_rerun"] = false
	default:
		return usagef("--agents-rerun is on or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*forks)); v {
	case "":
	case "sealed", "off":
		ask["forks"] = v
	default:
		return usagef("--forks is sealed or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*firstTimers)); v {
	case "":
	case "ask", "run":
		ask["first_timers"] = v
	default:
		return usagef("--first-timers is ask or run")
	}
	switch v := strings.ToLower(strings.TrimSpace(*secretsTo)); v {
	case "":
	case "all", "workflows":
		ask["secrets_to"] = v
	default:
		return usagef("--secrets-to is all or workflows")
	}
	switch strings.ToLower(strings.TrimSpace(*oidc)) {
	case "":
	case "on":
		ask["oidc"] = true
	case "off":
		ask["oidc"] = false
	default:
		return usagef("--oidc is on or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*queue)); v {
	case "":
	case "on", "off":
		ask["queue"] = v
	default:
		return usagef("--queue is on or off")
	}
	switch v := strings.TrimSpace(*queueBranches); strings.ToLower(v) {
	case "":
	case "none":
		ask["queue_branches"] = []string{}
	default:
		branches := []string{}
		for _, b := range strings.Split(v, ",") {
			if b = strings.TrimSpace(b); b != "" {
				branches = append(branches, b)
			}
		}
		ask["queue_branches"] = branches
	}
	switch {
	case *queueDepth < 0 || *queueDepth > 20:
		return usagef("--queue-depth is 1 to 20")
	case *queueDepth > 0:
		ask["queue_depth"] = *queueDepth
	}
	switch v := strings.ToLower(strings.TrimSpace(*queueMethod)); v {
	case "":
	case "merge", "squash", "rebase":
		ask["queue_method"] = v
	default:
		return usagef("--queue-method is merge, squash or rebase")
	}
	switch strings.ToLower(strings.TrimSpace(*queueRetry)) {
	case "":
	case "on":
		ask["queue_retry_off"] = false
	case "off":
		ask["queue_retry_off"] = true
	default:
		return usagef("--queue-retry is on or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*fixClashes)); v {
	case "":
	case "queue", "off":
		ask["fix_clashes"] = v
	default:
		return usagef("--fix-clashes is queue or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*fixFailures)); v {
	case "":
	case "pulls", "off":
		ask["fix_failures"] = v
	default:
		return usagef("--fix-failures is pulls or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*revertBreaks)); v {
	case "":
	case "pulls", "off":
		ask["revert_breaks"] = v
	default:
		return usagef("--revert-breaks is pulls or off")
	}
	switch v := strings.ToLower(strings.TrimSpace(*fixScope)); v {
	case "":
	case "clashes", "wide":
		ask["fix_scope"] = v
	default:
		return usagef("--fix-scope is clashes or wide")
	}
	if v := strings.TrimSpace(*fixModel); v != "" {
		ask["fix_model"] = v
	}
	switch {
	case *fixCap == 0:
	case *fixCap < 0.25 || *fixCap > 20:
		return usagef("--fix-cap is 0.25 to 20 dollars")
	default:
		ask["fix_cap_usd"] = *fixCap
	}
	switch {
	case *fixMonth == 0:
	case *fixMonth < 1 || *fixMonth > 1000:
		return usagef("--fix-month is 1 to 1000 dollars")
	default:
		ask["fix_month_usd"] = *fixMonth
	}
	if *cpus != 0 {
		ask["cpus"] = *cpus
	}
	switch hook := strings.TrimSpace(*webhook); strings.ToLower(hook) {
	case "":
	case "on", "off":
		ask["webhook_on"] = strings.EqualFold(hook, "on")
	case "none":
		ask["webhook"] = ""
	default:
		ask["webhook"] = hook
	}
	said := map[string]any{}
	for _, al := range alerts {
		switch strings.ToLower(strings.TrimSpace(*al.on)) {
		case "":
		case "on":
			said[al.name] = true
		case "off":
			said[al.name] = false
		default:
			return usagef("--%s is on or off", al.flag)
		}
	}
	switch hook := strings.TrimSpace(*slack); strings.ToLower(hook) {
	case "":
	case "on", "off":
		said["slack_on"] = strings.EqualFold(hook, "on")
	case "none":
		said["slack"] = ""
	default:
		said["slack"] = hook
	}
	if len(said) > 0 {
		ask["alerts"] = said
	}
	if len(ask) == 0 {
		return usagef("say a setting to change, such as --timeout 30m or --keep 30d")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	id, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	r, err := c.SetCIRepoSettings(ctx, id, ask)
	if err != nil {
		return err
	}
	return a.ciRepoOut(r)
}

func (a *app) ciRefresh(ctx context.Context, args []string) error {
	fs := a.flags("ci refresh", "wm ci refresh <repo>", "Bring a repository's worker up to date with its branch now, as a push to it does.")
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
	r, err := c.RefreshCIRepo(ctx, id)
	if err != nil {
		return err
	}
	return a.ciRepoOut(r)
}

func (a *app) ciGitLabHook(ctx context.Context, args []string) error {
	fs := a.flags("ci gitlab-hook", "wm ci gitlab-hook <repo> [--new]", "The webhook to add on the GitLab project, for push events and "+
		"merge request events: its address and its secret token. --new makes the token anew; the one before stops working.")
	renew := fs.Bool("new", false, "make its token anew")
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
	h, err := c.CIGitLabHook(ctx, id, *renew)
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(h)
	}
	d := a.detail()
	d.line("url", h.URL)
	d.line("secret token", h.Token)
	return d.flush()
}

func (a *app) ciWorkflows(ctx context.Context, args []string) error {
	fs := a.flags("ci workflows", "wm ci workflows <repo> [--commit <sha>]", "A repository's GitHub workflow files, as Wheelflow reads "+
		"them at its worker's commit: each file's events and its problems at their lines - GitHub runs no file with one - the secrets "+
		"it reads that its runs are not given, the inputs a run of it by hand takes (wm ci run --input), and each check its jobs "+
		"make, one a leg of a job's matrix, named as GitHub names it, with whether it runs here, or why not. --commit reads them "+
		"at that commit.")
	commit := fs.String("commit", "", "the commit to read them at: its full hash")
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
	list, err := c.CIWorkflows(ctx, id, strings.ToLower(strings.TrimSpace(*commit)))
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(list)
	case a.quiet:
		for _, w := range list.Workflows {
			fmt.Fprintln(a.stdout, w.Path)
		}
		return nil
	}
	if list.Words != "" {
		fmt.Fprintln(a.stdout, cell(list.Words))
	}
	for i, w := range list.Workflows {
		if i > 0 || list.Words != "" {
			fmt.Fprintln(a.stdout)
		}
		d := a.detail()
		d.line("file", w.Path)
		if w.Name != w.Path {
			d.line("name", w.Name)
		}
		d.line("on", ciTriggersSaid(w.Triggers))
		for _, p := range w.Problems {
			d.line(fmt.Sprintf("line %d", p.Line), p.Words)
		}
		if !w.Valid {
			d.line("runs", "none of it: GitHub runs no workflow file with a problem")
		}
		if len(w.SecretsMissing) > 0 {
			d.line("secrets not given", strings.Join(w.SecretsMissing, ", "))
		}
		for _, in := range w.Inputs {
			d.line("input", ciInputSaid(in))
		}
		if err := d.flush(); err != nil {
			return err
		}
		if !w.Valid || len(w.Jobs) == 0 {
			continue
		}
		t := a.table("CHECK", "RUNS HERE", "NOTE")
		for _, j := range w.Jobs {
			if j.Checks == nil {
				t.row(j.Name, yesNo(j.RunsHere), j.Words)
				continue
			}
			for _, x := range j.Checks {
				t.row(x.Name, yesNo(x.RunsHere), x.Words)
			}
		}
		if err := t.flush(); err != nil {
			return err
		}
	}
	return nil
}

// ciInputSaid is an input a workflow run by hand takes (wm ci run --input), on one line: its name and type - a choice's options -
// whether it is required, and its default.
func ciInputSaid(in api.CIWorkflowInput) string {
	said := in.Name + ": " + in.Type
	if in.Type == "choice" && len(in.Options) > 0 {
		said += " of " + strings.Join(in.Options, ", ")
	}
	if in.Required {
		said += ", required"
	}
	if in.Default != "" {
		said += ", default " + in.Default
	}
	return said
}

// ciTriggersSaid is the events that start a workflow, on one line: each with its filters, and one Wheelflow does not hear so
// marked.
func ciTriggersSaid(triggers []api.CIWorkflowTrigger) string {
	var out []string
	for _, t := range triggers {
		var said []string
		for _, f := range []struct {
			name     string
			patterns []string
		}{{"branches", t.Branches}, {"not branches", t.BranchesIgnore}, {"tags", t.Tags}, {"not tags", t.TagsIgnore},
			{"paths", t.Paths}, {"not paths", t.PathsIgnore}} {
			if f.patterns != nil {
				said = append(said, f.name+" "+strings.Join(f.patterns, " "))
			}
		}
		if !t.Heard {
			said = append(said, "not heard here yet")
		}
		if len(said) == 0 {
			out = append(out, t.Event)
			continue
		}
		out = append(out, t.Event+" ("+strings.Join(said, "; ")+")")
	}
	return strings.Join(out, ", ")
}

func (a *app) ciRemove(ctx context.Context, args []string) error {
	fs := a.flags("ci rm", "wm ci rm <repo>", "Stop CI for a repository: its worker is deleted, and so is every kept copy of its runs.")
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
	return c.DeleteCIRepo(ctx, id)
}
