package main

import (
	"context"
	"fmt"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's variables: what its app gets in its environment as it starts - a plain value, a secret by name from Secrets,
// or the address of a deployment of the same environment. Each change of one waits for wm deployments apply, as every
// staged change does.

const varsHelp = `Usage: wm deployments vars <command> [arguments] [flags]

  ls <deployment>                 its project's variables where it is, and the changes that wait
  set <deployment> NAME=value...  give it variables; --from-secrets NAME... the secrets of those names, --set-by
                                  <deployment> NAME... that deployment's address
  unset <deployment> NAME...      take variables from it

A plain value may name another service of the project where it is, by the service's name: 'API_URL=${{api.ADDRESS}}' its
address, ${{api.PORT}} its port, ${{api.PRIVATE_ADDRESS}} its name inside the project (api.internal),
${{api.LOG_LEVEL}} one of its variables; each is filled in at each deploy.
A change waits until wm deployments apply deploys it. A secret's value never goes here: set it with wm secrets set, then
give it by name with --from-secrets.
Run wm deployments vars <command> -h for a command's flags.
`

var varCommands = map[string]subcommand{
	"ls":    (*app).varsList,
	"set":   (*app).varsSet,
	"unset": (*app).varsUnset,
}

func (a *app) deploymentsVars(ctx context.Context, args []string) error {
	return a.group(ctx, "deployments vars", varsHelp, varCommands, args)
}

// The deployment a command names, with its project.
func (a *app) varsDeployment(ctx context.Context, name string) (*api.Client, *api.Deployment, string, error) {
	c, id, err := a.deployment(ctx, name)
	if err != nil {
		return nil, nil, "", err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return nil, nil, "", err
	}
	project, err := deployProjectOf(d)
	if err != nil {
		return nil, nil, "", err
	}
	return c, d, project, nil
}

// What a variable is, in a table: its value, "from Secrets", or whose address. A value that names another service
// (${{api.ADDRESS}}) has what it comes to now after it, as it would be deployed - or that it can't be filled in now, where
// what it names is a secret now, or gone.
func varShown(v api.DeployVar, names map[string]string) string {
	switch {
	case v.FromSecrets || v.Secret:
		return "from Secrets"
	case v.SetBy != nil:
		return "the address of " + or(names[*v.SetBy], *v.SetBy)
	case v.FromDatabase != nil:
		db := v.FromDatabase.Database
		if v.FromDatabase.Name != nil {
			db = *v.FromDatabase.Name
		}
		if v.FromDatabase.Value == "public_key" {
			return "the public key of database " + db
		}
		return "the address of database " + db
	case v.Value != nil && len(v.References) > 0 && v.Resolved == nil:
		return clean(*v.Value) + " → can't be filled in now"
	case v.Value != nil && len(v.References) > 0:
		return clean(*v.Value) + " → " + clean(*v.Resolved)
	case v.Value != nil:
		return clean(*v.Value)
	}
	return ""
}

func (a *app) varsList(ctx context.Context, args []string) error {
	fs := a.flags("deployments vars ls", "wm deployments vars ls <deployment>", "List the variables of a deployment's project "+
		"where it is - in its environment - one row a name and what it is, with the deployments that get it so, and a change of it "+
		"that waits for wm deployments apply. A value that names another service shows what it comes to now after it. A secret "+
		"shows only by its name.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 1, 1, "which deployment"); err != nil {
		return err
	}
	c, d, project, err := a.varsDeployment(ctx, words[0])
	if err != nil {
		return err
	}
	list, err := c.ListDeployVars(ctx, project, *d.Environment)
	if err != nil {
		return err
	}
	switch {
	case a.json:
		if list == nil {
			list = []api.DeployVar{}
		}
		return a.printJSON(list)
	case a.quiet:
		for _, v := range list {
			fmt.Fprintln(a.stdout, v.Name)
		}
		return nil
	}
	names := map[string]string{d.ID: d.Name}
	if p, err := c.GetDeployProject(ctx, project); err == nil {
		for _, s := range p.Services {
			names[s.ID] = s.Name
		}
	}
	t := a.table("NAME", "VALUE", "USED BY", "WAITS")
	for _, v := range list {
		var used []string
		for _, id := range v.UsedBy {
			used = append(used, or(names[id], id))
		}
		waits := ""
		if v.Change != nil {
			waits = map[string]string{"add": "to be added", "change": "to change", "remove": "to be removed"}[v.Change.Kind]
		}
		t.row(v.Name, varShown(v, names), strings.Join(used, ", "), waits)
	}
	return t.flush()
}

func (a *app) varsSet(ctx context.Context, args []string) error {
	fs := a.flags("deployments vars set", "wm deployments vars set <deployment> NAME=value... | --from-secrets NAME... | --set-by <deployment> NAME...",
		"Give a deployment variables, each a change that waits for wm deployments apply: a plain value (NAME=value), the secret of "+
			"the same name from Secrets (--from-secrets, by who may give secrets), or the address of a deployment of the same "+
			"environment (--set-by), the one that reaches it. A plain value may name another service of the environment by its "+
			"name, in single quotes: 'API_URL=${{api.ADDRESS}}', ${{api.PORT}}, its name inside the project once private "+
			"networks open, ${{api.PRIVATE_ADDRESS}} (api.internal), or one of its variables, ${{api.LOG_LEVEL}}. "+
			"One it has already changes. A secret's value never goes here: set it with wm secrets set.")
	fromSecrets := fs.Bool("from-secrets", false, "give the secrets of these names, from Secrets")
	setBy := fs.String("set-by", "", "give the address of this deployment of the same environment")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, -1, "which deployment, and which variables"); err != nil {
		return err
	}
	if *fromSecrets && *setBy != "" {
		return usagef("--from-secrets and --set-by do not go together")
	}
	c, d, project, err := a.varsDeployment(ctx, words[0])
	if err != nil {
		return err
	}
	by := ""
	if *setBy != "" {
		if _, by, err = a.deployment(ctx, *setBy); err != nil {
			return err
		}
	}
	var all []api.DeployChange
	for _, word := range words[1:] {
		v := api.DeployVarSet{Environment: *d.Environment, UsedBy: []string{d.ID}}
		name, value, given := strings.Cut(word, "=")
		switch {
		case (*fromSecrets || by != "") && given:
			return usagef("%s: with --from-secrets or --set-by, name the variables alone, without =", word)
		case !*fromSecrets && by == "" && !given:
			return usagef("%s: give it a value, as NAME=value", word)
		case *fromSecrets:
			v.FromSecrets = true
		case by != "":
			v.SetBy = by
		default:
			v.Value = &value
		}
		v.Name = name
		list, err := c.AddDeployVar(ctx, project, v)
		if err != nil {
			return err
		}
		all = append(all, list...)
	}
	return a.printChanges(all, map[string]string{d.ID: d.Name})
}

func (a *app) varsUnset(ctx context.Context, args []string) error {
	fs := a.flags("deployments vars unset", "wm deployments vars unset <deployment> NAME...", "Take variables from a deployment, "+
		"each a change that waits for wm deployments apply: its app keeps them until then. One only waiting to be added is let go "+
		"at once.")
	words, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := count(words, 2, -1, "which deployment, and which variables"); err != nil {
		return err
	}
	c, d, project, err := a.varsDeployment(ctx, words[0])
	if err != nil {
		return err
	}
	var all []api.DeployChange
	for _, name := range words[1:] {
		list, err := c.RemoveDeployVar(ctx, project, name, *d.Environment, d.ID)
		if err != nil {
			return err
		}
		all = append(all, list...)
	}
	return a.printChanges(all, map[string]string{d.ID: d.Name})
}
