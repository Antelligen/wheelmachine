package api

import (
	"context"
	"net/http"
	"time"
)

// A repository's runners of its person's own (contracts/openapi.yaml, listCIRunners, createCIRunner and deleteCIRunner): each a
// token that computers of the person's own - a sandbox of any provider's, a server, a laptop - start `wm ci runner` with, to do
// the work of the repository's runs (LinkCIRunner is the computer's side). A runner is made and withdrawn by a person, never an
// agent; its token is in the answer that made it alone.

// CIRunner is a runner of a repository's: its token in the answer that made it alone, and how many of its computers are linked
// now and do a run's work now, with each of them as it said itself as it linked.
type CIRunner struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	CIRepo string `json:"ci_repo"`
	Name   string `json:"name"`
	// its token, wmcr_...: in CreateCIRunner's answer alone, "" in any other
	Token string `json:"token,omitempty"`
	// how many of its computers are linked now, and how many of those do a run's work now; and each of them, the soonest linked
	// first
	Linked    int                `json:"linked"`
	Busy      int                `json:"busy"`
	Computers []CIRunnerComputer `json:"computers"`
	CreatedAt time.Time          `json:"created_at"`
	// when one of its computers last linked, or its link last ended: nil before the first
	SeenAt *time.Time `json:"seen_at"`
}

// CIRunnerComputer is a computer linked with a runner's token, as it said itself as it linked: its own id, kept across its
// links, the version of wm it runs, its system, and how long it has been linked.
type CIRunnerComputer struct {
	ID         string `json:"id"`
	Version    string `json:"version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	CPUs       int    `json:"cpus"`
	MemoryMB   int64  `json:"memory_mb"`
	DiskFreeMB int64  `json:"disk_free_mb"`
	// the run whose work it does now: nil while it is free
	CIRun   *string `json:"ci_run"`
	LinkedS float64 `json:"linked_s"`
}

// CIRunners is a repository's runners, the oldest first: never their tokens.
func (c *Client) CIRunners(ctx context.Context, repo string) ([]CIRunner, error) {
	repo, err := segment("CI repository", repo)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []CIRunner `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/ci/repos/" + repo + "/runners", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = []CIRunner{}
	}
	return out.Data, nil
}

// CreateCIRunner makes a runner for a repository, called name - "runner" where name is "" - and answers it with its token, in
// this answer alone. It is sent once: the API keeps no answer to send again, so a call sent twice could make two runners, the
// token of one of them seen by nobody.
func (c *Client) CreateCIRunner(ctx context.Context, repo, name string) (*CIRunner, error) {
	repo, err := segment("CI repository", repo)
	if err != nil {
		return nil, err
	}
	var in any
	if name != "" {
		in = map[string]string{"name": name}
	}
	var out CIRunner
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/repos/" + repo + "/runners", in: in, once: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteCIRunner withdraws a repository's runner: its token opens nothing after, and each of its computers' links ends - a run's
// work one of them was doing is done again elsewhere.
func (c *Client) DeleteCIRunner(ctx context.Context, repo, runner string) error {
	repo, err := segment("CI repository", repo)
	if err != nil {
		return err
	}
	if runner, err = segment("CI runner", runner); err != nil {
		return err
	}
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/ci/repos/" + repo + "/runners/" + runner, timeout: callTimeout}, nil)
}
