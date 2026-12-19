package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wheelmachine/frontend/cli/api"
)

// Deploy's environments: a project's Production, a copy of it - such as staging - made whole in one command, and each pull
// request's preview. Under wm deployments, as a project's other things are, and under wm deploy env as well, as wm deploy shell
// is: a folder called env is deployed as ./env.

const deployEnvsHelp = `Usage: wm deployments envs <command> [arguments] [flags]

  ls [<project>]              a project's environments: Production first, then each copy and each pull request's preview
  new <name> [<project>]      copy Production - or another environment, with --from - into a new environment such as staging:
                              every service of it, deployed at once from what is live there, at an address of its own
  get <name> [<project>]      one environment: its services and its address
  rm <name> [<project>]       delete an environment with every service of it; Production goes only with its project

A project is named by its id (dpj_...), its name or a deployment of it - or left out where you have one. An environment is
named by its id (den_...) or its name. wm deploy env <command> is the same.
Run wm deployments envs <command> -h for a command's flags.
`

var deployEnvCommands = map[string]subcommand{
	"ls":  (*app).deployEnvsList,
	"new": (*app).deployEnvsNew,
	"get": (*app).deployEnvsGet,
	"rm":  (*app).deployEnvsRemove,
}

func (a *app) deploymentsEnvs(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments envs", deployEnvsHelp, deployEnvCommands, args)
}

// envProject is the deploy project a command of environments is of: the one named - by its id, its name or a deployment of it -
// or, named none, the account's one project.
func (a *app) envProject(ctx context.Context, words []string) (*api.Client, string, error) {
	if len(words) > 0 {
		return a.deployProject(ctx, words[0])
	}
	c, err := a.client()
	if err != nil {
		return nil, "", err
	}
	list, err := c.ListDeployProjects(ctx)
	if err != nil {
		return nil, "", err
	}
	switch len(list) {
	case 0:
		return nil, "", errors.New("you have no deploy project yet: deploy one with wm deploy")
	case 1:
		return c, list[0].ID, nil
	}
	return nil, "", usagef("you have several deploy projects: say which, by its name or id (wm deployments projects ls)")
}

func (a *app) deployEnvsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments envs ls", "wm deployments envs ls [<project>]", "List a deploy project's environments: Production "+
		"first, then each copy and each pull request's preview, with how many of its services you see and its address.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 0, 1, ""); err != nil {
		return err
	}
	c, id, err := a.envProject(ctx, words)
	if err != nil {
		return err
	}
	list, err := c.ListDeployEnvironments(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployEnvironment{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, e := range list {
			fmt.Fprintln(a.stdout, e.ID)
		}
		return nil
	}
	now := a.now()
	t := a.table("ID", "NAME", "KIND", "SERVICES", "ADDRESS", "AGE")
	for _, e := range list {
		t.row(e.ID, e.Name, e.Kind, strconv.Itoa(len(e.Services)), text(e.Address), age(e.CreatedAt, now))
	}
	return t.flush()
}

func (a *app) deployEnvsNew(ctx context.Context, args []string) error {
	fs := a.flags("deployments envs new", "wm deployments envs new <name> [<project>] [--from <environment>] [flags]", "Copy a "+
		"deploy project's Production - or another of its environments - into a new environment, such as staging: every service of it, "+
		"with its settings and plain variables, its secrets by name, deployed at once from the version live there, nothing built. Its "+
		"first app answers at an address of its own, https://<name>-<project>.run.wheelmachine.ai; it has no domain, and what it copies "+
		"is left as it is. wm waits until each service is live, or says why it is not. Each service of it is charged as every service "+
		"is. A name is small letters, digits and single dashes, at most 20.")
	from := fs.String("from", "", "the `environment` it copies, by its name or id; Production when left out")
	timeout, noWait := deployFlags(fs)
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "its name"); err != nil {
		return err
	}
	c, id, err := a.envProject(ctx, words[1:])
	if err != nil {
		return err
	}
	in := api.DeployEnvironmentCreate{Name: words[0]}
	if *from != "" {
		if in.From, err = c.FindDeployEnvironment(ctx, id, *from); err != nil {
			return err
		}
	}
	e, err := c.CreateDeployEnvironment(ctx, id, in)
	if err != nil {
		return err
	}
	if !*noWait && len(e.Services) > 0 {
		// (told at once and whatever was asked: from here on there is an environment, and the next try must not make another)
		a.tell("Made %s: %s", e.Name, e.ID)
		return a.followEnv(ctx, c, id, e, *timeout)
	}
	return a.printEnv(e)
}

// followEnv follows each service of an environment just made to the end of its first run, then shows the environment as it
// stands; one that failed is said, and makes wm exit 1.
func (a *app) followEnv(ctx context.Context, c *api.Client, project string, e *api.DeployEnvironment, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var failed, going []api.Deployment
	for _, sid := range e.Services {
		d, err := c.GetDeployment(ctx, sid)
		if err != nil {
			return fmt.Errorf("%w (%s is made: wm deployments envs get %s says how it stands)", err, e.ID, e.ID)
		}
		if d.State == "waiting_for_deploy" {
			// (nothing was live in what it copies: it waits for Deploy, as a service added does)
			continue
		}
		d, ended, err := a.followRun(ctx, c, d, deadline, false, d.Name)
		if err != nil {
			return fmt.Errorf("%w (%s is made: wm deployments envs get %s says how it stands)", err, e.ID, e.ID)
		}
		switch {
		case !ended:
			going = append(going, *d)
		case d.Run != nil && d.Run.State != "live":
			failed = append(failed, *d)
		}
	}
	if now, err := c.GetDeployEnvironment(ctx, project, e.ID); err == nil {
		e = now
	}
	if err := a.printEnv(e); err != nil {
		return err
	}
	for _, d := range failed {
		a.say("See what %s wrote: wm deployments logs %s", d.Name, d.ID)
	}
	if len(going) > 0 {
		return fmt.Errorf("%s is still deploying after %s: follow it with wm deployments get %s", going[0].Name, timeout, going[0].ID)
	}
	if len(failed) > 0 {
		return &exitError{code: 1}
	}
	return nil
}

func (a *app) deployEnvsGet(ctx context.Context, args []string) error {
	fs := a.flags("deployments envs get", "wm deployments envs get <name> [<project>]", "Show an environment of a deploy project: "+
		"what it was copied from, its address, its services and how long it took to be live.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which environment"); err != nil {
		return err
	}
	c, id, err := a.envProject(ctx, words[1:])
	if err != nil {
		return err
	}
	env, err := c.FindDeployEnvironment(ctx, id, words[0])
	if err != nil {
		return err
	}
	e, err := c.GetDeployEnvironment(ctx, id, env)
	if err != nil {
		return err
	}
	return a.printEnv(e)
}

func (a *app) deployEnvsRemove(ctx context.Context, args []string) error {
	fs := a.flags("deployments envs rm", "wm deployments envs rm [--yes] <name> [<project>]", "Delete an environment of a deploy "+
		"project with every service of it and all their files: its addresses answer nothing from then on. Production goes only with "+
		"its project (wm deployments projects rm). This cannot be undone. Only who may delete each of its services may delete it.")
	yes := fs.Bool("yes", false, "delete without being asked")
	fs.BoolVar(yes, "y", false, "delete without being asked")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 2, "which environment"); err != nil {
		return err
	}
	c, id, err := a.envProject(ctx, words[1:])
	if err != nil {
		return err
	}
	env, err := c.FindDeployEnvironment(ctx, id, words[0])
	if err != nil {
		return err
	}
	if !*yes {
		ok, err := a.confirm(fmt.Sprintf("Delete the environment %s with every service of it and all their files?", words[0]))
		if err != nil {
			return err
		}
		if !ok {
			return errNothingDone
		}
	}
	if err := c.DeleteDeployEnvironment(ctx, id, env); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, env)
	return nil
}

// printEnv is an environment: its id, name and kind, what it was copied from, its address, its services and how long it took
// to be live; or its id, or its JSON.
func (a *app) printEnv(e *api.DeployEnvironment) error {
	switch {
	case a.json:
		return a.printJSON(e)
	case a.quiet:
		fmt.Fprintln(a.stdout, e.ID)
		return nil
	}
	d := a.detail()
	d.line("ID", e.ID)
	d.line("Name", e.Name)
	d.line("Kind", e.Kind)
	if e.From != nil {
		d.line("Copied from", *e.From)
	}
	if e.PullRequest != nil {
		d.line("Pull request", "#"+strconv.FormatInt(e.PullRequest.Number, 10)+" "+e.PullRequest.URL)
	}
	if e.Address != nil {
		d.line("Address", *e.Address)
	}
	d.line("Services", strings.Join(e.Services, " "))
	if e.ReadyMS != nil {
		d.line("Live in", (time.Duration(*e.ReadyMS) * time.Millisecond).Round(100*time.Millisecond).String())
	}
	return d.flush()
}
