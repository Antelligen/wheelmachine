package api

import (
	"context"
	"net/http"
	"time"
)

// A repository's runners of its person's own (contracts/openapi.yaml, listCIRunners, createCIRunner and deleteCIRunner): each a
// token that computers of the person's own - a sandbox of any provider's, a server, a laptop - start `wm ci runner` with, to do
// the work of the repository's runs (LinkCIRunner is the computer's side). A runner is made and withdrawn by a person, never an
// agent; its token is in the answer that made it alone. An agent - or its person, with a key - asks for one instead
// (AskCIRunner): a person approves the ask, and the computer that is to do the work claims the runner's token with the ask's
// code (ClaimCIRunner), once.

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

// CIRunnerAsk is a runner asked for a repository: the repository, by its CI id (ci_...) or its path; the runner's name - runner
// where it is "" - and why, in words for the person who decides it.
type CIRunnerAsk struct {
	Repo string
	Name string
	Why  string

	IdempotencyKey string
}

// AskCIRunner asks for a runner of a repository (POST /v1/requests, kind runner): a person approves the ask - its maker, signed in,
// and in an organisation an owner or an admin - and the runner is made. The request's Claim, in this answer alone, holds the code
// the computer that is to do the work claims the runner's token with, and the one command that does it there: keep it as a
// secret until it is used.
func (c *Client) AskCIRunner(ctx context.Context, a CIRunnerAsk) (*Request, error) {
	return c.AskRequest(ctx, RequestAsk{Kind: RequestRunner, Repo: a.Repo, Name: a.Name, Why: a.Why, IdempotencyKey: a.IdempotencyKey})
}

// CIRunnerClaim is what a claim of a runner asked for is answered: waiting - its ask not yet approved, to be claimed again after
// RetryAfterS - or claimed, with the runner and a token for it, in this answer alone.
type CIRunnerClaim struct {
	Object      string    `json:"object"`
	State       string    `json:"state"` // waiting or claimed
	Request     string    `json:"request"`
	RetryAfterS float64   `json:"retry_after_s,omitempty"`
	Runner      *CIRunner `json:"runner,omitempty"`
	// the runner's token, wmcr_...: in the claimed answer alone
	Token string `json:"token,omitempty"`
}

// The states of a claim.
const (
	ClaimWaiting = "waiting"
	ClaimClaimed = "claimed"
)

// CIRunnerClaimFrom is the computer a claim comes from: Pair, its own secret - 32 to 128 letters, digits, '-' and '_', the same at
// every claim of one code - and Computer, its name as the Requests page shows it (letters, digits, '.', '_' and '-', up to 64), or
// "" for none. The first claim of a code pairs its ask with the computer; a claim with another secret is refused after.
type CIRunnerClaimFrom struct {
	Pair     string `json:"pair"`
	Computer string `json:"computer,omitempty"`
}

// ClaimCIRunner claims the runner an approved ask made (POST /v1/ci/runners/claim), the Client's key being the ask's code
// (wmcc_...), from the computer `from`: while the ask waits it is answered waiting, to be claimed again after RetryAfterS; once the
// runner is made, within the hour, it is answered with the runner and a fresh token for it, once - the runner's token replaced by
// it - and the code opens nothing after. A claim from a computer other than the one the ask is paired with is an *Error of
// conflict; a code that opens nothing, one of not_found, in the same words whatever it is. It is sent once: a claim lost on the
// way may have used the code.
func (c *Client) ClaimCIRunner(ctx context.Context, from CIRunnerClaimFrom) (*CIRunnerClaim, error) {
	var out CIRunnerClaim
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/ci/runners/claim", in: from, once: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
