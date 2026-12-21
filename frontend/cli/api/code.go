package api

import (
	"context"
	"net/http"
	"net/url"
)

// Code access: the GitHub, GitLab and Bitbucket an account connects, and the repositories its teams' machines may read
// and write, with no token ever in a machine.

// CodeConnection is a code host connected to the account: a GitHub App installation, a GitLab group, or a person on
// Bitbucket.
type CodeConnection struct {
	Object    string `json:"object"`
	ID        string `json:"id"`
	Provider  string `json:"provider"` // github, gitlab or bitbucket
	Host      string `json:"host"`
	Name      string `json:"name"`
	Suspended bool   `json:"suspended"`
	AddedAt   string `json:"added_at"`
}

// EveryRepo is the repository of a grant of every repository a connection reaches, now and later.
const EveryRepo = "*"

// CodeGrant is a repository a team is given, or every repository of a connection (Repo is EveryRepo): to read, or to write
// (push) too.
type CodeGrant struct {
	Object     string `json:"object"`
	ID         string `json:"id"`
	Project    string `json:"project"`
	Connection string `json:"connection"`
	Host       string `json:"host"`
	Repo       string `json:"repo"`
	Access     string `json:"access"` // read or write
	GrantedAt  string `json:"granted_at"`
}

// CodeRepo is a repository a connection reaches.
type CodeRepo struct {
	Object     string `json:"object"`
	Repo       string `json:"repo"`
	Host       string `json:"host"`
	Connection string `json:"connection"`
}

// Code is the account's connections, and the repositories given to the teams the caller is in.
type Code struct {
	Object      string           `json:"object"`
	GitHub      bool             `json:"github"`
	Bitbucket   bool             `json:"bitbucket"` // whether Bitbucket can be connected yet: until then, it opens later
	Connections []CodeConnection `json:"connections"`
	Grants      []CodeGrant      `json:"grants"`
}

// Code returns the account's code hosts and its teams' repositories.
func (c *Client) Code(ctx context.Context) (*Code, error) {
	var out Code
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/code", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GitHubInstallURL returns where to install Wheelmachine's GitHub App for the account (good for half an hour).
func (c *Client) GitHubInstallURL(ctx context.Context) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/code/github", timeout: callTimeout}, &out); err != nil {
		return "", err
	}
	return out.URL, nil
}

// ConnectGitLab connects a GitLab group by its access token; address is the GitLab's https address ("" for gitlab.com).
func (c *Client) ConnectGitLab(ctx context.Context, address, token string) (*CodeConnection, error) {
	in := map[string]any{"token": token}
	if address != "" {
		in["address"] = address
	}
	var out CodeConnection
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/code/gitlab", in: in, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DisconnectCode takes a connection away, with every repository a team was given of it.
func (c *Client) DisconnectCode(ctx context.Context, id string) error {
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/code/connections/" + url.PathEscape(id), timeout: callTimeout}, nil)
}

// CodeRepos lists the repositories a connection reaches.
func (c *Client) CodeRepos(ctx context.Context, connection string) ([]CodeRepo, error) {
	id, err := segment("connection", connection)
	if err != nil {
		return nil, err
	}
	var out Page[CodeRepo]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/code/connections/" + id + "/repos", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// RepoCreate is a repository to make on a connection's host and give to a team at once. Private unless Public; the team
// given it to push too unless Read; Project names the team, by its id or its name - left out, the caller's one team.
type RepoCreate struct {
	Name           string
	Public         bool
	Description    string
	Project        string
	Read           bool
	IdempotencyKey string
}

// RepoMade is a repository made: where it is, its address, and the team's grant of it - nil where it could not be given yet,
// with Note saying why and what to do.
type RepoMade struct {
	Object     string     `json:"object"`
	Connection string     `json:"connection"`
	Host       string     `json:"host"`
	Repo       string     `json:"repo"`
	URL        string     `json:"url"`
	Private    bool       `json:"private"`
	Grant      *CodeGrant `json:"grant"`
	Note       *string    `json:"note"`
}

// MakeRepository makes a repository on a connection's host - a GitHub organisation or person's own account, or a GitLab
// group - and gives it to a team at once. Sent with an idempotency key, kept for its retries, so it is never made twice.
func (c *Client) MakeRepository(ctx context.Context, connection string, r RepoCreate) (*RepoMade, error) {
	id, err := segment("connection", connection)
	if err != nil {
		return nil, err
	}
	in := map[string]any{"name": r.Name, "private": !r.Public, "access": "write"}
	if r.Read {
		in["access"] = "read"
	}
	if r.Description != "" {
		in["description"] = r.Description
	}
	if r.Project != "" {
		in["project"] = r.Project
	}
	var out RepoMade
	cl := call{method: http.MethodPost, path: "/v1/code/connections/" + id + "/repos", in: in, create: true, idemKey: r.IdempotencyKey, timeout: callTimeout}
	if err := c.decode(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TeamCode lists the repositories a team is given.
func (c *Client) TeamCode(ctx context.Context, project string) ([]CodeGrant, error) {
	id, err := segment("project", project)
	if err != nil {
		return nil, err
	}
	var out Page[CodeGrant]
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/projects/" + id + "/code", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// GrantCode gives a team a repository of a connection, to "read" or to "write" - every repository it reaches, now and later,
// for EveryRepo.
func (c *Client) GrantCode(ctx context.Context, project, connection, repo, access string) (*CodeGrant, error) {
	var out CodeGrant
	in := map[string]any{"connection": connection, "repo": repo, "access": access}
	if err := c.decode(ctx, call{method: http.MethodPut, path: "/v1/projects/" + url.PathEscape(project) + "/code", in: in, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RevokeCode takes a repository from a team.
func (c *Client) RevokeCode(ctx context.Context, project, grant string) error {
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/projects/" + url.PathEscape(project) + "/code/" + url.PathEscape(grant), timeout: callTimeout}, nil)
}

// MachineRepository is a repository a machine reaches: to read, or to write too; whether its holder's own account is
// linked there; and whether a push will go.
type MachineRepository struct {
	Object     string    `json:"object"`
	Provider   string    `json:"provider"` // github or gitlab
	Host       string    `json:"host"`
	Repository string    `json:"repository"`
	Access     string    `json:"access"` // read or write
	Linked     bool      `json:"linked"`
	CanPush    bool      `json:"can_push"`
	Push       *CodePush `json:"push"`
}

// CodePush is a team's own rule for pushes to a repository.
type CodePush struct {
	Branches []string `json:"branches"`
	Tags     bool     `json:"tags"`
}

// MachineRepositories is what a machine reaches, and the branches its pushes stay off.
type MachineRepositories struct {
	Object    string              `json:"object"`
	Data      []MachineRepository `json:"data"`
	Protected []string            `json:"protected_branches"`
}

// MachineRepositories lists the repositories a machine reaches now.
func (c *Client) MachineRepositories(ctx context.Context, machine string) (*MachineRepositories, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	var out MachineRepositories
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/machines/" + id + "/repositories", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PullRequestCreate is a pull request to open from a branch of a repository a machine may write. Host says which, only
// where the same path is on two hosts.
type PullRequestCreate struct {
	Repository     string `json:"repository"`
	Host           string `json:"host,omitempty"`
	Head           string `json:"head"`
	Base           string `json:"base"`
	Title          string `json:"title"`
	Body           string `json:"body,omitempty"`
	Draft          bool   `json:"draft,omitempty"`
	IdempotencyKey string `json:"-"`
}

// PullRequest is a pull request opened (Opened, on GitHub: its Number and URL) or, on GitLab, the line of git that opens
// a merge request as it pushes (Run), to run in the clone in the machine, and a Note saying so.
type PullRequest struct {
	Object     string  `json:"object"`
	Opened     bool    `json:"opened"`
	Provider   string  `json:"provider"` // github or gitlab
	Host       string  `json:"host"`
	Repository string  `json:"repository"`
	Head       string  `json:"head"`
	Base       string  `json:"base"`
	Draft      bool    `json:"draft"`
	Number     *int64  `json:"number"`
	URL        *string `json:"url"`
	Run        *string `json:"run"`
	Note       *string `json:"note"`
}

// OpenPullRequest opens a pull request from a machine, or on GitLab says the line of git that opens one. Only the person who
// holds the machine may ask. This does not merge, approve or close anything: people do.
func (c *Client) OpenPullRequest(ctx context.Context, machine string, p PullRequestCreate) (*PullRequest, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return nil, err
	}
	var out PullRequest
	cl := call{method: http.MethodPost, path: "/v1/machines/" + id + "/pull-requests", in: p, create: true, idemKey: p.IdempotencyKey, timeout: callTimeout}
	if err := c.decode(ctx, cl, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
