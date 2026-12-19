package main

import (
	"context"
	"strconv"

	"wheelmachine/frontend/cli/api"
)

// A service's instances: one added or taken away at once, each by a tool of its own. The hosted server's are its own copies
// of these, in the same words (tools.json).

// adds an instance, which is paid for by the second, or takes one away
var changesInstances = annotations{DestructiveHint: true}

// What each says of an instance.
const instancesWords = "It is done at once, and answers the deployment with instances, how many answer now. A service runs at least " +
	"one instance and at most 10; it needs a live version and credit, and a deployment that runs as a worker or a job runs one. " +
	"Your person's rules may make an agent ask first: the call then waits for their OK, and deploy_request says how it stands. " +
	"Only the person who deployed it can."

func instanceTools() []tool {
	return []tool{
		define("add_instance", "Add an instance to a service",
			"Run one more instance of a deployment: another copy of its live version at its address, paid for by the second, that "+
				"answers a little later. "+instancesWords,
			object([]string{"deployment"}, pDeployment),
			makes, addInstance),
		define("remove_instance", "Remove an instance from a service",
			"Run one instance less of a deployment: the one taken away no longer takes requests. "+instancesWords,
			object([]string{"deployment"}, pDeployment),
			changesInstances, removeInstance),
	}
}

type instanceArgs struct {
	Deployment string `json:"deployment"`
}

func (a *instanceArgs) check() error { return needDeployment(a.Deployment) }

func addInstance(ctx context.Context, c *api.Client, a *instanceArgs) (any, error) {
	return addOrRemoveInstance(ctx, c, a.Deployment, true)
}

func removeInstance(ctx context.Context, c *api.Client, a *instanceArgs) (any, error) {
	return addOrRemoveInstance(ctx, c, a.Deployment, false)
}

func addOrRemoveInstance(ctx context.Context, c *api.Client, deployment string, add bool) (any, error) {
	id, err := c.FindDeployment(ctx, deployment)
	if err != nil {
		return nil, err
	}
	d, err := c.GetDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.DeployProject == nil {
		return nil, inputf("%s is in no deploy project, so it runs one instance", d.Name)
	}
	if add {
		d, err = c.AddDeployInstance(ctx, *d.DeployProject, id)
	} else {
		d, err = c.RemoveDeployInstance(ctx, *d.DeployProject, id)
	}
	if held, ok := heldAnswer(ctx, c, err); ok {
		return held, nil
	}
	if err != nil {
		return nil, err
	}
	return struct {
		*api.Deployment
		Note string `json:"note"`
	}{d, instancesNote(add, d.Instances)}, nil
}

// What came of it, in words: an instance added is made at once but answers a little later, so instances, which counts those that
// answer, does not yet have it; one taken away no longer takes requests. The hosted server says the same.
func instancesNote(added bool, n int) string {
	if added {
		return "Another instance is starting: it takes requests once it answers, and instances counts those that answer now."
	}
	if n == 1 {
		return "It runs 1 instance now."
	}
	return "It runs " + strconv.Itoa(n) + " instances now."
}
