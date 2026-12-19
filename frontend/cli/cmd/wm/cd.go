package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm cd: a pull request's preview, and what is live where: promote a commit to an environment, roll it back, and answer what
// waits for a person's approval.

const cdHelp = `Usage: wm cd <command> [arguments] [flags]

  ls [<repo>]                         environments: what is live in each, what is kept to roll back to, what waits
  promote <repo> <env>                put a commit live there: --commit, --branch, --preview <n> or --from <env>
  rollback <repo> <env>               point it back at the release kept behind the live one (--release for another)
  releases [<repo>]                   releases, newest first (--env, --state waiting lists what waits for a person)
  approve <release>                   let what waits be made - a person's answer, signed in to the dashboard: a key is refused
  deny <release>                      end what waits
  previews [<repo>]                   pull requests' previews (--pull for one pull request's)
  preview <repo> <n>                  one pull request's preview; --make makes it now, --rm deletes it
  link <repo> <env>                   a link that lets one browser into the environment's private address
  env-add <repo> <name>               another environment beside staging and production
  env-set <repo> <env>                change whether a promotion waits for approval, and how long, and who may reach it
  env-rm <repo> <env>                 delete an environment and its releases' copies

A repository is named by its id (ci_...) or its path (owner/name); an environment by its name or id (cde_...); a release by
its id (cdr_...). A preview is made for each pull request on its own, and deleted at its merge or close.
`

var cdCommands = map[string]subcommand{
	"ls":       (*app).cdList,
	"promote":  (*app).cdPromote,
	"rollback": (*app).cdRollback,
	"releases": (*app).cdReleases,
	"approve":  (*app).cdApprove,
	"deny":     (*app).cdDeny,
	"previews": (*app).cdPreviews,
	"preview":  (*app).cdPreview,
	"link":     (*app).cdLink,
	"env-add":  (*app).cdEnvAdd,
	"env-set":  (*app).cdEnvSet,
	"env-rm":   (*app).cdEnvRemove,
}

func (a *app) cdCmd(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return a.cdList(ctx, args)
	}
	return a.group(ctx, "cd", cdHelp, cdCommands, args)
}

// cdEnvID is the id of the environment named by its id, or by its name in the repository.
func cdEnvID(ctx context.Context, c *api.Client, repo, env string) (string, error) {
	if strings.HasPrefix(env, "cde_") {
		return env, nil
	}
	envs, err := c.CDEnvironments(ctx, repo)
	if err != nil {
		return "", err
	}
	for _, e := range envs {
		if strings.EqualFold(e.Name, env) {
			return e.ID, nil
		}
	}
	return "", usagef("no environment %s in that repository: wm cd ls lists them", env)
}

func short(commit *string) string {
	if commit == nil || *commit == "" {
		return "-"
	}
	if len(*commit) > 8 {
		return (*commit)[:8]
	}
	return *commit
}

func (a *app) cdList(ctx context.Context, args []string) error {
	fs := a.flags("cd ls", "wm cd ls [<repo>]", "The environments of the repositories set up for CI: what is live in each, how many releases are kept to roll back to, and what waits for a person.")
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
	repo := ""
	if len(words) == 1 {
		if repo, err = ciRepoID(ctx, c, words[0]); err != nil {
			return err
		}
	}
	envs, err := c.CDEnvironments(ctx, repo)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(envs)
	case a.quiet:
		for _, e := range envs {
			fmt.Fprintln(a.stdout, e.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "REPOSITORY", "ENVIRONMENT", "LIVE", "SINCE", "KEPT", "WAITING", "APPROVAL")
	for _, e := range envs {
		live, since := "-", "-"
		if e.Live != nil {
			live = short(e.Live.Commit)
			if e.Live.LiveAt != nil {
				since = age(*e.Live.LiveAt, now)
			}
		}
		approval := "no"
		if e.Approval {
			approval = "yes"
		}
		t.row(e.ID, e.Repo, e.Name, live, since, strconv.Itoa(len(e.Kept)), strconv.Itoa(len(e.Waiting)), approval)
	}
	return t.flush()
}

func (a *app) cdReleaseOut(r *api.CDRelease) error {
	switch {
	case a.json:
		return a.printJSON(r)
	case a.quiet:
		fmt.Fprintln(a.stdout, r.ID)
		return nil
	}
	d := a.detail()
	d.line("id", r.ID)
	d.line("environment", r.EnvironmentName)
	d.line("commit", short(r.Commit))
	d.line("from", r.From)
	d.line("state", r.State)
	if r.Words != nil {
		d.line("said", *r.Words)
	}
	if r.Machine != nil {
		d.line("machine", *r.Machine)
	}
	if r.WaitsUntil != nil && r.State == "waiting" {
		d.line("waits until", r.WaitsUntil.Local().Format("2006-01-02 15:04"))
	}
	if r.ReadyS != nil {
		d.line("ready in", fmt.Sprintf("%.1fs", *r.ReadyS))
	}
	return d.flush()
}

func (a *app) cdPromote(ctx context.Context, args []string) error {
	fs := a.flags("cd promote", "wm cd promote <repo> <env> [--commit <sha> | --branch <branch> | --preview <n> | --from <env>] [--why <words>] [--ask] [--wait]",
		"Make a live copy of the repository's warm worker at a commit, start its app there, and point the environment's address at it "+
			"once it answers. The release before is kept, paused, to roll back to: the last 3. Where the environment waits for a person's "+
			"approval, or with --ask, or when an agent's key asks, nothing is made until a person approves: the release waits, and "+
			"with no answer in time it is denied. A key never approves.")
	commit := fs.String("commit", "", "a commit's full hash")
	branch := fs.String("branch", "", "a branch: its newest commit")
	preview := fs.String("preview", "", "a pull request's number: the commit of its preview")
	from := fs.String("from", "", "another environment: the commit live there")
	why := fs.String("why", "", "words for the person who answers")
	ask := fs.Bool("ask", false, "wait for a person's approval, even where the environment does not")
	wait := fs.Bool("wait", false, "wait until it is live, or ends")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which environment"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	env, err := cdEnvID(ctx, c, repo, words[1])
	if err != nil {
		return err
	}
	r, err := c.PromoteCD(ctx, env, api.CDPromote{Commit: *commit, Branch: *branch, Preview: *preview, From: *from, Why: *why, Ask: *ask})
	if err != nil {
		return err
	}
	for *wait && r.Going() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		if r, err = c.CDRelease(ctx, r.ID); err != nil {
			return err
		}
	}
	if err := a.cdReleaseOut(r); err != nil {
		return err
	}
	if !a.json && !a.quiet && r.State == "waiting" {
		fmt.Fprintf(a.stdout, "\nIt waits for a person: wm cd approve %s (signed in to the dashboard)\n", r.ID)
	}
	if r.State == "failed" || r.State == "denied" {
		return &exitError{code: 1}
	}
	return nil
}

func (a *app) cdRollback(ctx context.Context, args []string) error {
	fs := a.flags("cd rollback", "wm cd rollback <repo> <env> [--release <id>]",
		"Point the environment's address back at a release kept behind the live one, the newest unless --release names another. "+
			"Its copy is woken: this takes seconds.")
	release := fs.String("release", "", "a kept release (cdr_...)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which environment"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	env, err := cdEnvID(ctx, c, repo, words[1])
	if err != nil {
		return err
	}
	r, err := c.RollbackCD(ctx, env, *release)
	if err != nil {
		return err
	}
	return a.cdReleaseOut(r)
}

func (a *app) cdReleases(ctx context.Context, args []string) error {
	fs := a.flags("cd releases", "wm cd releases [<repo>] [--env <env>] [--state <state>]", "Releases, the newest first. --state waiting lists what waits for a person's approval.")
	env := fs.String("env", "", "only this environment's (needs the repository)")
	state := fs.String("state", "", "only releases in this state: waiting, denied, making, live, kept, failed or gone")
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
	repo, envID := "", ""
	if len(words) == 1 {
		if repo, err = ciRepoID(ctx, c, words[0]); err != nil {
			return err
		}
	}
	if *env != "" {
		if repo == "" && !strings.HasPrefix(*env, "cde_") {
			return usagef("name the repository to name an environment by its name")
		}
		if envID, err = cdEnvID(ctx, c, repo, *env); err != nil {
			return err
		}
	}
	rels, err := c.CDReleases(ctx, repo, envID, *state, 0)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(rels)
	case a.quiet:
		for _, r := range rels {
			fmt.Fprintln(a.stdout, r.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("RELEASE", "REPOSITORY", "ENVIRONMENT", "COMMIT", "FROM", "STATE", "BY", "AGO")
	for _, r := range rels {
		t.row(r.ID, r.Repo, r.EnvironmentName, short(r.Commit), r.From, r.State, r.By.Person, age(r.MadeAt, now))
	}
	return t.flush()
}

func (a *app) cdAnswer(ctx context.Context, args []string, approve bool) error {
	verb, about := "deny", "End a release that waits for a person's answer: nothing is made. A person's answer, signed in to the dashboard: a key is refused."
	if approve {
		verb, about = "approve", "Let a release that waits be made, and made live once it answers. A person's answer, signed in to the dashboard: a key is refused, and an agent never approves."
	}
	fs := a.flags("cd "+verb, "wm cd "+verb+" <release>", about)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which release"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	r, err := c.AnswerCDRelease(ctx, words[0], approve)
	if err != nil {
		return err
	}
	return a.cdReleaseOut(r)
}

func (a *app) cdApprove(ctx context.Context, args []string) error { return a.cdAnswer(ctx, args, true) }
func (a *app) cdDeny(ctx context.Context, args []string) error    { return a.cdAnswer(ctx, args, false) }

func (a *app) cdPreviewOut(p *api.CDPreview) error {
	switch {
	case a.json:
		return a.printJSON(p)
	case a.quiet:
		fmt.Fprintln(a.stdout, p.ID)
		return nil
	}
	d := a.detail()
	d.line("id", p.ID)
	d.line("pull request", "#"+strconv.Itoa(p.PullRequest))
	d.line("commit", short(p.Commit))
	d.line("state", p.State)
	if p.Words != nil {
		d.line("said", *p.Words)
	}
	if p.URL != nil {
		d.line("address", *p.URL)
	}
	if p.Machine != nil {
		d.line("machine", *p.Machine)
	}
	if p.Start != nil {
		d.line("started with", *p.Start)
	}
	if p.ReadyS != nil {
		d.line("ready in", fmt.Sprintf("%.1fs", *p.ReadyS))
	}
	return d.flush()
}

func (a *app) cdPreviews(ctx context.Context, args []string) error {
	fs := a.flags("cd previews", "wm cd previews [<repo>] [--pull <n>]", "Pull requests' previews, the newest first.")
	pull := fs.Int("pull", 0, "only this pull request's (needs the repository)")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, ""); err != nil {
		return err
	}
	if *pull > 0 && len(words) == 0 {
		return usagef("name the repository of pull request %d", *pull)
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo := ""
	if len(words) == 1 {
		if repo, err = ciRepoID(ctx, c, words[0]); err != nil {
			return err
		}
	}
	ps, err := c.CDPreviews(ctx, repo, *pull)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		return a.printJSON(ps)
	case a.quiet:
		for _, p := range ps {
			fmt.Fprintln(a.stdout, p.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("PREVIEW", "REPOSITORY", "PULL", "COMMIT", "STATE", "READY IN", "AGO")
	for _, p := range ps {
		t.row(p.ID, p.Repo, "#"+strconv.Itoa(p.PullRequest), short(p.Commit), p.State, secs(p.ReadyS), age(p.CreatedAt, now))
	}
	return t.flush()
}

func (a *app) cdPreview(ctx context.Context, args []string) error {
	fs := a.flags("cd preview", "wm cd preview <repo> <pull request> [--make [--commit <sha>] | --rm]",
		"One pull request's newest preview, with its address (private to the repository's people). --make makes it now, as a push to "+
			"the pull request does; --rm deletes it, as a merge does.")
	makeNow := fs.Bool("make", false, "make its preview now")
	commit := fs.String("commit", "", "with --make: a commit's full hash; its head as its host has it where left out")
	rm := fs.Bool("rm", false, "delete its preview")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which pull request number"); err != nil {
		return err
	}
	n, err := strconv.Atoi(strings.TrimPrefix(words[1], "#"))
	if err != nil || n < 1 {
		return usagef("%q is not a pull request number", words[1])
	}
	if *makeNow && *rm {
		return usagef("give --make or --rm, not both")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	if *makeNow {
		p, err := c.CreateCDPreview(ctx, api.CDPreviewCreate{CIRepo: repo, PullRequest: n, Commit: *commit})
		if err != nil {
			return err
		}
		return a.cdPreviewOut(p)
	}
	ps, err := c.CDPreviews(ctx, repo, n)
	if err != nil {
		return err
	}
	if len(ps) == 0 {
		return usagef("no preview of pull request %d: it is made with each push; wm cd preview %s %d --make makes one now", n, words[0], n)
	}
	if *rm {
		return c.DeleteCDPreview(ctx, ps[0].ID)
	}
	return a.cdPreviewOut(&ps[0])
}

func (a *app) cdLink(ctx context.Context, args []string) error {
	fs := a.flags("cd link", "wm cd link <repo> <env> [--path <path>] [--minutes <n>]",
		"A link that lets one browser into the environment's private address once, within five minutes. It opens the release live as "+
			"it is made: after a promotion or a roll back, make another.")
	path := fs.String("path", "", "where on the address it lands, beginning with /")
	minutes := fs.Int("minutes", 0, "how long the browser that opens it may reach the address, 1 to 60: 30 when left out")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which environment"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	env, err := cdEnvID(ctx, c, repo, words[1])
	if err != nil {
		return err
	}
	l, err := c.LinkCDEnvironment(ctx, env, api.PortLinkCreate{AccessS: *minutes * 60, Path: *path})
	if err != nil {
		return err
	}
	if a.json {
		return a.printJSON(l)
	}
	fmt.Fprintln(a.stdout, l.URL)
	return nil
}

func (a *app) cdEnvOut(e *api.CDEnvironment) error {
	switch {
	case a.json:
		return a.printJSON(e)
	case a.quiet:
		fmt.Fprintln(a.stdout, e.ID)
		return nil
	}
	d := a.detail()
	d.line("id", e.ID)
	d.line("environment", e.Name)
	d.line("address", e.URL)
	d.line("approval", fmt.Sprintf("%v (waits %ds for an answer)", e.Approval, e.WaitS))
	d.line("public", fmt.Sprintf("%v", e.Public))
	d.line("always on", fmt.Sprintf("%v", e.AlwaysOn))
	return d.flush()
}

func (a *app) cdEnvAdd(ctx context.Context, args []string) error {
	fs := a.flags("cd env-add", "wm cd env-add <repo> <name> [--approval] [--wait <seconds>] [--public] [--always-on]",
		"Another environment beside staging and production, at an address of its own. A repository has at most 20.")
	approval := fs.Bool("approval", false, "a promotion waits for a person's approval")
	wait := fs.Int("wait", 0, "how long a promotion waits for an answer, 60 to 604800 seconds: a day when left out; none by then is a deny")
	public := fs.Bool("public", false, "its address answers anyone (as your team's Public ports rule lets it)")
	always := fs.Bool("always-on", false, "its live release's copy never sleeps by itself")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and what name"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	e, err := c.CreateCDEnvironment(ctx, api.CDEnvironmentCreate{CIRepo: repo, Name: words[1], Approval: *approval, WaitS: *wait, Public: *public, AlwaysOn: *always})
	if err != nil {
		return err
	}
	return a.cdEnvOut(e)
}

func (a *app) cdEnvSet(ctx context.Context, args []string) error {
	fs := a.flags("cd env-set", "wm cd env-set <repo> <env> [--approval=true|false] [--wait <seconds>] [--public=true|false] [--always-on=true|false]",
		"Change an environment's defaults. What is left out stays as it is.")
	approval := fs.String("approval", "", "true or false: a promotion waits for a person's approval")
	wait := fs.Int("wait", 0, "how long a promotion waits for an answer, 60 to 604800 seconds")
	public := fs.String("public", "", "true or false: its address answers anyone")
	always := fs.String("always-on", "", "true or false: the copy of a release made live from then on never sleeps by itself")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which environment"); err != nil {
		return err
	}
	var ch api.CDEnvironmentChange
	for name, v := range map[string]struct {
		in  string
		out **bool
	}{"approval": {*approval, &ch.Approval}, "public": {*public, &ch.Public}, "always-on": {*always, &ch.AlwaysOn}} {
		if v.in == "" {
			continue
		}
		b, err := strconv.ParseBool(v.in)
		if err != nil {
			return usagef("--%s is true or false", name)
		}
		*v.out = &b
	}
	if *wait != 0 {
		ch.WaitS = wait
	}
	if ch.Approval == nil && ch.Public == nil && ch.AlwaysOn == nil && ch.WaitS == nil {
		return usagef("nothing to change: give --approval, --wait, --public or --always-on")
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	env, err := cdEnvID(ctx, c, repo, words[1])
	if err != nil {
		return err
	}
	e, err := c.ChangeCDEnvironment(ctx, env, ch)
	if err != nil {
		return err
	}
	return a.cdEnvOut(e)
}

func (a *app) cdEnvRemove(ctx context.Context, args []string) error {
	fs := a.flags("cd env-rm", "wm cd env-rm <repo> <env> [--yes]", "Delete an environment: its address answers no more, and its releases' copies are deleted.")
	yes := fs.Bool("yes", false, "do not ask")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, 2, "which repository and which environment"); err != nil {
		return err
	}
	c, err := a.client()
	if err != nil {
		return err
	}
	repo, err := ciRepoID(ctx, c, words[0])
	if err != nil {
		return err
	}
	env, err := cdEnvID(ctx, c, repo, words[1])
	if err != nil {
		return err
	}
	if !*yes {
		ok, err := a.confirm("Delete the environment " + words[1] + " and its releases' copies?")
		if err != nil {
			return err
		}
		if !ok {
			return usagef("not deleted")
		}
	}
	return c.DeleteCDEnvironment(ctx, env)
}
