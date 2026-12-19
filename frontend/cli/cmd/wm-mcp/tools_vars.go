package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// A deployment's variables, a tool for each thing done with them. The hosted server's are its own copies of these, in the
// same words (tools.json). A variable is set to a plain value, a secret by name or a deployment's address - never to a secret's
// value, which no tool takes: the API refuses an agent's plain value that looks like a secret, and these calls are an agent's
// (api.WithAgentMark, main.go). set_variable deploys its change by itself (apply, unless it is set false) where it is the one
// change that waits in its environment, as Deploy pressed there would (applyVariable).

// sets what an app starts with, in place of what it had: kept until Deploy is pressed
var changesVars = annotations{DestructiveHint: true, IdempotentHint: true}

var varNamed = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// What each says of a change waiting for Deploy.
const varsWait = "Each change waits until Deploy is pressed for its project - with apply_deploy_changes, on its page or with wm " +
	"deployments apply: its app gets it as that deploy goes live. Only the person who deployed it can change them."

func varTools() []tool {
	return []tool{
		define("list_variables", "List a deployment's variables",
			"A deployment's variables, what its app gets in its environment as it starts: each one's name, what sets it - a secret "+
				"from Secrets, a deployment's address, or a plain value - and any change of it waiting for Deploy. A "+
				"secret's value is never shown. Answers "+`{"object":"list","data":[variable...],"next":null}.`,
			object([]string{"deployment"}, pDeployment),
			reads, listVariables),
		define("set_variable", "Set a deployment's variable",
			"Set one of a deployment's variables, to one of: a plain value (value); the secret of the same name from Secrets "+
				"(from_secrets: true; set it there first, with a key that may give secrets); or the address of a deployment of the "+
				"same environment (set_by). A value that looks like a secret is refused: keep it in Secrets, then set it here with "+
				"from_secrets. The change is deployed at once when it is the only one waiting in its environment, and its app gets "+
				"it as that deploy goes live; with other changes waiting, or apply false, it waits for Deploy - apply_deploy_changes, "+
				"its page or wm deployments apply. Only the person who deployed it can change them.",
			object([]string{"deployment", "name"}, pDeployment,
				`"name":{"type":"string","pattern":"^[A-Z_][A-Z0-9_]{0,63}$","description":"The variable's name, such as API_URL."}`,
				`"value":{"type":"string","maxLength":32768,"description":"A plain value, such as https://api.example.com. Never a secret: those go in Secrets."}`,
				`"from_secrets":{"type":"boolean","description":"The secret of the same name, from Secrets."}`,
				`"set_by":{"type":"string","description":"A deployment of the same environment, by its id or name, whose own address it is."}`,
				`"apply":{"type":"boolean","default":true,"description":"Deploy the change at once when it is the only one waiting in its environment."}`),
			changesVars, setVariable),
		define("delete_variable", "Delete a deployment's variable",
			"Take one of a deployment's variables away, by its name: its app starts without it. "+varsWait,
			object([]string{"deployment", "name"}, pDeployment,
				`"name":{"type":"string","pattern":"^[A-Z_][A-Z0-9_]{0,63}$","description":"The variable's name, such as API_URL."}`),
			destroys, deleteVariable),
	}
}

type listVarsArgs struct {
	Deployment string `json:"deployment"`
}

func (a *listVarsArgs) check() error { return needDeployment(a.Deployment) }

type setVarArgs struct {
	Deployment  string  `json:"deployment"`
	Name        string  `json:"name"`
	Value       *string `json:"value"`
	FromSecrets bool    `json:"from_secrets"`
	SetBy       string  `json:"set_by"`
	Apply       *bool   `json:"apply"`
}

func (a *setVarArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if !varNamed.MatchString(a.Name) {
		return inputf("say which variable to set: its name is capitals, digits and _, such as API_URL")
	}
	given := 0
	for _, is := range []bool{a.Value != nil, a.FromSecrets, a.SetBy != ""} {
		if is {
			given++
		}
	}
	if given != 1 {
		return inputf("give one of value, from_secrets or set_by")
	}
	return nil
}

type deleteVarArgs struct {
	Deployment string `json:"deployment"`
	Name       string `json:"name"`
}

func (a *deleteVarArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	if !varNamed.MatchString(a.Name) {
		return inputf("say which variable to delete: its name is capitals, digits and _, such as API_URL")
	}
	return nil
}

// The deployment, and the project and environment its variables are kept in.
func varsOf(ctx context.Context, c *api.Client, deployment string) (id, project, env string, err error) {
	if id, err = c.FindDeployment(ctx, deployment); err != nil {
		return "", "", "", err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return "", "", "", err
	}
	if d.DeployProject == nil || d.Environment == nil {
		return "", "", "", fmt.Errorf("%s is in no deploy project, so it has no variables", id)
	}
	return id, *d.DeployProject, *d.Environment, nil
}

func listVariables(ctx context.Context, c *api.Client, a *listVarsArgs) (any, error) {
	_, project, env, err := varsOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	list, err := c.ListDeployVars(ctx, project, env)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.DeployVar{}
	}
	return api.Page[api.DeployVar]{Object: "list", Data: list}, nil
}

func setVariable(ctx context.Context, c *api.Client, a *setVarArgs) (any, error) {
	id, project, env, err := varsOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	v := api.DeployVarSet{Name: a.Name, Value: a.Value, FromSecrets: a.FromSecrets, UsedBy: []string{id}, Environment: env}
	if a.SetBy != "" {
		if v.SetBy, err = c.FindDeployment(ctx, a.SetBy); err != nil {
			return nil, err
		}
	}
	changes, err := c.AddDeployVar(ctx, project, v)
	if err != nil || a.Apply != nil && !*a.Apply {
		return changesPage(changes, err)
	}
	return applyVariable(ctx, c, project, env, id, changes)
}

// What set_variable answers: the variable's changes, as AddDeployVar answered them, with what Deploy answered where it deployed
// them, or why it did not.
type varSet struct {
	api.Page[api.DeployChange]
	Deploy *api.DeployChangesDeploy `json:"deploy,omitempty"`
	Note   string                   `json:"note,omitempty"`
}

// A variable's change, just made, deployed as Deploy pressed for its environment deploys it - only where it is the one change that
// waits there, so that nobody's other change goes with it unasked: with others waiting it waits with them, and the answer says how
// many. Its change is made either way. Deploy held for the person's OK is answered as any held call is (heldAnswer).
func applyVariable(ctx context.Context, c *api.Client, project, env, service string, changes []api.DeployChange) (any, error) {
	if changes == nil {
		changes = []api.DeployChange{}
	}
	out := varSet{Page: api.Page[api.DeployChange]{Object: "list", Data: changes}}
	mine := map[string]bool{}
	for _, x := range changes {
		if x.Service == service && x.State == changeWaits {
			mine[x.ID] = true
		}
	}
	if len(mine) == 0 {
		out.Note = varSoAlready
		return out, nil
	}
	all, err := c.ListDeployChanges(ctx, project, env)
	if err != nil {
		out.Note = varNotDeployed(err)
		return out, nil
	}
	others := 0
	for _, x := range all {
		if x.State == changeWaits && !mine[x.ID] {
			others++
		}
	}
	if others > 0 {
		out.Note = varWaitsWith(others)
		return out, nil
	}
	deployed, err := c.DeployChanges(ctx, project, env)
	var held *api.WaitingForApproval
	switch {
	case errors.As(err, &held):
		return nil, err
	case err != nil:
		out.Note = varNotDeployed(err)
		return out, nil
	}
	out.Deploy = deployed
	return out, nil
}

// A change waiting for Deploy, as the API says one, and what set_variable says of one it did not deploy, in the hosted MCP
// server's words.
const (
	changeWaits  = "waiting"
	varSoAlready = "Nothing to deploy: it was set so already."
)

func varWaitsWith(others int) string {
	changes := "1 other change waits"
	if others != 1 {
		changes = fmt.Sprintf("%d other changes wait", others)
	}
	return "Set, and not deployed yet: " + changes + " in its environment. apply_deploy_changes deploys them all together."
}

func varNotDeployed(err error) string {
	return "Set, and not deployed: " + strings.TrimSuffix(failureOf(err).Detail, ".") + ". It waits for Deploy: apply_deploy_changes deploys it."
}

func deleteVariable(ctx context.Context, c *api.Client, a *deleteVarArgs) (any, error) {
	id, project, env, err := varsOf(ctx, c, a.Deployment)
	if err != nil {
		return nil, err
	}
	return changesPage(c.RemoveDeployVar(ctx, project, a.Name, env, id))
}

// The changes waiting for Deploy a variable's call answers, as a list.
func changesPage(list []api.DeployChange, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []api.DeployChange{}
	}
	return api.Page[api.DeployChange]{Object: "list", Data: list}, nil
}
