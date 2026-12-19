package main

import (
	"context"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// Code Mode's tools: one short program run beside the API, and the typed calls it is written with found by their words. Each
// is one call of the API (the hosted server's are its own copies of these, in the same words: tools.json).

type searchAPIArgs struct {
	Q string `json:"q"`
}

func (a *searchAPIArgs) check() error {
	if len(a.Q) > 500 {
		return inputf("q is at most 500 characters: a few words are enough")
	}
	return nil
}

func searchAPI(ctx context.Context, c *api.Client, a *searchAPIArgs) (any, error) {
	return c.SearchCode(ctx, strings.TrimSpace(a.Q))
}

type runCodeArgs struct {
	Code     string   `json:"code"`
	TimeoutS *float64 `json:"timeout_s"`
	WaitS    *float64 `json:"wait_s"`
}

func (a *runCodeArgs) check() error {
	if strings.TrimSpace(a.Code) == "" {
		return inputf("give code: the body of an async function that is given wm, such as `return await wm.machines.get(\"dev\")`")
	}
	if len(a.Code) > 256<<10 {
		return inputf("the program is more than 256 KB: keep it short")
	}
	if a.TimeoutS != nil && (*a.TimeoutS < 1 || *a.TimeoutS > 3600) {
		return inputf("timeout_s is 1 to 3600 seconds")
	}
	if a.WaitS != nil && (*a.WaitS < 0 || *a.WaitS > 600) {
		return inputf("wait_s is 0 to 600 seconds")
	}
	return nil
}

func runCode(ctx context.Context, c *api.Client, a *runCodeArgs) (any, error) {
	return c.RunCode(ctx, api.CodeRunRequest{Code: a.Code, TimeoutS: a.TimeoutS, WaitS: a.WaitS})
}

type codeRunArgs struct {
	Run   string   `json:"run"`
	WaitS *float64 `json:"wait_s"`
}

func (a *codeRunArgs) check() error {
	if strings.TrimSpace(a.Run) == "" {
		return inputf("give the run: its id (run_...), as run_code answered it")
	}
	if a.WaitS != nil && (*a.WaitS < 0 || *a.WaitS > 600) {
		return inputf("wait_s is 0 to 600 seconds")
	}
	return nil
}

func getCodeRun(ctx context.Context, c *api.Client, a *codeRunArgs) (any, error) {
	wait := 0.0
	if a.WaitS != nil {
		wait = *a.WaitS
	}
	return c.CodeRun(ctx, a.Run, wait)
}

type stopCodeRunArgs struct {
	Run string `json:"run"`
}

func (a *stopCodeRunArgs) check() error {
	if strings.TrimSpace(a.Run) == "" {
		return inputf("give the run: its id (run_...), as run_code answered it")
	}
	return nil
}

func stopCodeRun(ctx context.Context, c *api.Client, a *stopCodeRunArgs) (any, error) {
	return c.StopCodeRun(ctx, a.Run)
}

func listCodeRuns(ctx context.Context, c *api.Client, _ *noArgs) (any, error) {
	return c.CodeRuns(ctx)
}
