package main

import (
	"context"

	"wheelmachine/frontend/cli/api"
)

// A deployment's live version started again, as it is: a run of its own, which fetches and builds nothing. The hosted server's
// is its own copy of this, in the same words (tools.json).

func restartTool() tool {
	return define("restart_service", "Restart a service",
		"Start a deployment's live version again, as it is, with new instances: nothing is fetched or built. It starts beside the "+
			"live version, which goes on answering at its address until the new one answers there, with the deployment's settings and "+
			"secrets as they are now. Only the person who deployed it can. Answers the deployment once its run has ended, or after "+
			"wait_s: run.state live, or run.failure says why it is not; deployment_logs says more. "+deployRunTook+" "+deployVisitsMeanwhile+" "+
			deployFailureIsData,
		object([]string{"deployment"}, pDeployment, pDeployWait),
		runsAnything, restartService)
}

type restartArgs struct {
	Deployment string   `json:"deployment"`
	WaitS      *float64 `json:"wait_s"`
}

func (a *restartArgs) check() error {
	if err := needDeployment(a.Deployment); err != nil {
		return err
	}
	return checkWait(a.WaitS)
}

func restartService(ctx context.Context, c *api.Client, a *restartArgs) (any, error) {
	id, err := c.FindDeployment(ctx, a.Deployment)
	if err != nil {
		return nil, err
	}
	d, err := c.RestartDeployment(ctx, id)
	if err != nil {
		return nil, err
	}
	out := deploymentAnswer{Deployment: d}
	settled, err := settleDeployment(ctx, c, d, deployWaitOf(a.WaitS, 60))
	if err != nil {
		// (its run is under way: told as it last stood, and how to see how it goes)
		out.Note = "Its run could not be followed just now: get_deployment says how it stands."
		return out, nil
	}
	out.Deployment = settled
	return out, nil
}
