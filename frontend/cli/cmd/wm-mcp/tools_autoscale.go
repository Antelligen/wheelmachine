package main

import (
	"context"
	"errors"

	"wheelmachine/frontend/cli/api"
)

// A deploy project's autoscaling switch, for agents: read it, and turn it off - or ask for it on, which takes the code we e-mail
// its person, never an agent's to have: their person turns it on at the top right of the project's board (the owner, 2026-11-29).
func autoscaleTools() []tool {
	return []tool{
		define("deploy_autoscaling", "Show a project's autoscaling",
			"A deploy project's autoscaling switch: on, each of its web services gets more instances when busy, within seconds, and "+
				"fewer when quiet, up to 100 - or up to its own most, where its scaling was set (scale_deployment), never more - each "+
				"charged by the second while it runs at its size's price, and one is added only while the account's credit covers an hour "+
				"of it; a worker, a scheduled job and a service with a disk stay at one. Answers on, most (the largest of theirs), each "+
				"service - whether it scales, its size, hour (one instance's price an hour, in currency) and most, or why it stays at "+
				"one - hour_most, what they come to an hour, each at its most, and words.",
			object([]string{"deploy_project"}, pDeployProject),
			reads, deployAutoscaling),
		define("set_deploy_autoscaling", "Turn a project's autoscaling on or off",
			"Turn a deploy project's autoscaling switch off, at once - what it added is given back - or ask for it on. On takes the code "+
				"we e-mail the person, which an agent never has: say so to your person, who turns it on at the top right of the project's "+
				"board in the dashboard, after seeing what it costs. Through the hosted MCP server it meets its person's scale and limit "+
				"rules first. Only the person who deployed the project can. Answers the switch as deploy_autoscaling does.",
			object([]string{"deploy_project", "on"}, pDeployProject,
				`"on":{"type":"boolean","description":"true to ask for it on, false to turn it off."}`),
			changesScaling, setDeployAutoscaling),
	}
}

func deployAutoscaling(ctx context.Context, c *api.Client, a *deployProjectArgs) (any, error) {
	project, err := deployProjectNamed(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	return c.DeployAutoscaling(ctx, project)
}

type setAutoscalingArgs struct {
	DeployProject string `json:"deploy_project"`
	On            *bool  `json:"on"`
}

func (a *setAutoscalingArgs) check() error {
	if err := needDeployProject(a.DeployProject); err != nil {
		return err
	}
	if a.On == nil {
		return inputf("say on: true to ask for it on, false to turn it off")
	}
	return nil
}

// Turning it on with no code is refused as needing one: said to the agent as what its person does instead - a refusal of the
// code's own kind, as the hosted server says it.
func autoscaleTheirs(requestID string) error {
	return &api.Error{Status: 403, Code: api.CodeConfirmRequired, RequestID: requestID, Detail: "Turning autoscaling on takes the code we " +
		"e-mail your person, which an agent never has: ask your person to turn it on at the top right of the project's board in the " +
		"dashboard (" + dashboard + "/deploy), where they see what it costs first. Nothing was changed."}
}

func setDeployAutoscaling(ctx context.Context, c *api.Client, a *setAutoscalingArgs) (any, error) {
	project, err := deployProjectNamed(ctx, c, a.DeployProject)
	if err != nil {
		return nil, err
	}
	v, err := c.SetDeployAutoscaling(ctx, project, *a.On, "")
	var refused *api.Error
	if *a.On && errors.As(err, &refused) && (refused.Code == api.CodeConfirmRequired || refused.Code == api.CodeConfirmWrong) {
		return nil, autoscaleTheirs(refused.RequestID)
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}
