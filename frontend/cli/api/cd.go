package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// CD: a pull request's preview and an environment's releases, each a live copy of a repository's warm CI worker with its app
// started (GET /v1/cd/environments, /v1/cd/releases, /v1/cd/previews). Open as CI is (CIOpen).

type CDRelease struct {
	Object          string  `json:"object"`
	ID              string  `json:"id"`
	Environment     string  `json:"environment"`
	EnvironmentName string  `json:"environment_name"`
	CIRepo          string  `json:"ci_repo"`
	Repo            string  `json:"repo"`
	Commit          *string `json:"commit"`
	From            string  `json:"from"`
	State           string  `json:"state"`
	Words           *string `json:"words"`
	Machine         *string `json:"machine"`
	Port            *int    `json:"port"`
	Start           *string `json:"start"`
	By              struct {
		Person string  `json:"person"`
		Agent  *string `json:"agent"`
	} `json:"by"`
	Why        *string    `json:"why"`
	WaitsUntil *time.Time `json:"waits_until"`
	AnsweredBy *string    `json:"answered_by"`
	AnsweredAt *time.Time `json:"answered_at"`
	CopyS      *float64   `json:"copy_s"`
	ReadyS     *float64   `json:"ready_s"`
	MadeAt     time.Time  `json:"made_at"`
	LiveAt     *time.Time `json:"live_at"`
	EndedAt    *time.Time `json:"ended_at"`
}

// Going says whether the release is still being made.
func (r CDRelease) Going() bool { return r.State == "making" }

// IsCDEnvironmentID reports whether s has the shape of an environment's id: cde_ and 26 lower-case letters and digits.
func IsCDEnvironmentID(s string) bool { return hasIDShape(s, "cde_") }

// IsCDReleaseID reports whether s has the shape of a release's id: cdr_ and 26 lower-case letters and digits.
func IsCDReleaseID(s string) bool { return hasIDShape(s, "cdr_") }

type CDEnvironment struct {
	Object    string      `json:"object"`
	ID        string      `json:"id"`
	CIRepo    string      `json:"ci_repo"`
	Repo      string      `json:"repo"`
	Name      string      `json:"name"`
	URL       string      `json:"url"`
	Approval  bool        `json:"approval"`
	WaitS     int         `json:"wait_s"`
	Public    bool        `json:"public"`
	AlwaysOn  bool        `json:"always_on"`
	Live      *CDRelease  `json:"live"`
	Kept      []CDRelease `json:"kept"`
	Waiting   []CDRelease `json:"waiting"`
	CreatedAt time.Time   `json:"created_at"`
}

type CDEnvironmentCreate struct {
	CIRepo   string `json:"ci_repo"`
	Name     string `json:"name"`
	Approval bool   `json:"approval,omitempty"`
	WaitS    int    `json:"wait_s,omitempty"`
	Public   bool   `json:"public,omitempty"`
	AlwaysOn bool   `json:"always_on,omitempty"`
}

// CDEnvironmentChange leaves out what stays as it is.
type CDEnvironmentChange struct {
	Approval *bool `json:"approval,omitempty"`
	WaitS    *int  `json:"wait_s,omitempty"`
	Public   *bool `json:"public,omitempty"`
	AlwaysOn *bool `json:"always_on,omitempty"`
}

type CDPromote struct {
	Commit  string `json:"commit,omitempty"`
	Branch  string `json:"branch,omitempty"`
	Preview string `json:"preview,omitempty"`
	From    string `json:"from,omitempty"`
	Why     string `json:"why,omitempty"`
	Ask     bool   `json:"ask,omitempty"`
}

type CDPreview struct {
	Object      string     `json:"object"`
	ID          string     `json:"id"`
	CIRepo      string     `json:"ci_repo"`
	Repo        string     `json:"repo"`
	PullRequest int        `json:"pull_request"`
	Branch      *string    `json:"branch"`
	Commit      *string    `json:"commit"`
	State       string     `json:"state"`
	Words       *string    `json:"words"`
	Machine     *string    `json:"machine"`
	Port        *int       `json:"port"`
	URL         *string    `json:"url"`
	Start       *string    `json:"start"`
	CopyS       *float64   `json:"copy_s"`
	ReadyS      *float64   `json:"ready_s"`
	CreatedAt   time.Time  `json:"created_at"`
	LiveAt      *time.Time `json:"live_at"`
	EndedAt     *time.Time `json:"ended_at"`
}

type CDPreviewCreate struct {
	CIRepo      string `json:"ci_repo"`
	PullRequest int    `json:"pull_request"`
	Commit      string `json:"commit,omitempty"`
	Branch      string `json:"branch,omitempty"`
}

func (c *Client) CDEnvironments(ctx context.Context, repo string) ([]CDEnvironment, error) {
	q := url.Values{}
	if repo != "" {
		q.Set("ci_repo", repo)
	}
	var out struct {
		Data []CDEnvironment `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/cd/environments", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) CreateCDEnvironment(ctx context.Context, x CDEnvironmentCreate) (*CDEnvironment, error) {
	var out CDEnvironment
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/environments", in: x, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ChangeCDEnvironment(ctx context.Context, id string, x CDEnvironmentChange) (*CDEnvironment, error) {
	id, err := segment("environment", id)
	if err != nil {
		return nil, err
	}
	var out CDEnvironment
	if err := c.decode(ctx, call{method: http.MethodPatch, path: "/v1/cd/environments/" + id, in: x, replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteCDEnvironment(ctx context.Context, id string) error {
	id, err := segment("environment", id)
	if err != nil {
		return err
	}
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/cd/environments/" + id, timeout: callTimeout}, nil)
}

// PromoteCD asks for a release. Where it waits for a person's answer the API says 202, and the release's state is "waiting".
func (c *Client) PromoteCD(ctx context.Context, env string, x CDPromote) (*CDRelease, error) {
	env, err := segment("environment", env)
	if err != nil {
		return nil, err
	}
	var out CDRelease
	// (a branch's newest commit is read from its host before the answer)
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/environments/" + env + "/promote", in: x, create: true, timeout: 2 * time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RollbackCD points an environment at a kept release (the newest when release is empty) and answers once it is live.
func (c *Client) RollbackCD(ctx context.Context, env, release string) (*CDRelease, error) {
	env, err := segment("environment", env)
	if err != nil {
		return nil, err
	}
	in := map[string]string{}
	if release != "" {
		in["release"] = release
	}
	var out CDRelease
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/environments/" + env + "/rollback", in: in, once: true, timeout: 2 * time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) LinkCDEnvironment(ctx context.Context, env string, x PortLinkCreate) (*PortLink, error) {
	env, err := segment("environment", env)
	if err != nil {
		return nil, err
	}
	var out PortLink
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/environments/" + env + "/link", in: x, once: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CDReleases lists releases, the newest first; each of repo, env and state may be empty.
func (c *Client) CDReleases(ctx context.Context, repo, env, state string, limit int) ([]CDRelease, error) {
	q := url.Values{}
	if repo != "" {
		q.Set("ci_repo", repo)
	}
	if env != "" {
		q.Set("environment", env)
	}
	if state != "" {
		q.Set("state", state)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out struct {
		Data []CDRelease `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/cd/releases", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) CDRelease(ctx context.Context, id string) (*CDRelease, error) {
	id, err := segment("release", id)
	if err != nil {
		return nil, err
	}
	var out CDRelease
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/cd/releases/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AnswerCDRelease approves (approve true) or denies a release that waits. Only a person signed in may; a key is refused.
func (c *Client) AnswerCDRelease(ctx context.Context, id string, approve bool) (*CDRelease, error) {
	id, err := segment("release", id)
	if err != nil {
		return nil, err
	}
	verb := "deny"
	if approve {
		verb = "approve"
	}
	var out CDRelease
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/releases/" + id + "/" + verb, once: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CDPreviews(ctx context.Context, repo string, pull int) ([]CDPreview, error) {
	q := url.Values{}
	if repo != "" {
		q.Set("ci_repo", repo)
	}
	if pull > 0 {
		q.Set("pull_request", strconv.Itoa(pull))
	}
	var out struct {
		Data []CDPreview `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/cd/previews", query: q, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) CDPreview(ctx context.Context, id string) (*CDPreview, error) {
	id, err := segment("preview", id)
	if err != nil {
		return nil, err
	}
	var out CDPreview
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/cd/previews/" + id, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateCDPreview(ctx context.Context, x CDPreviewCreate) (*CDPreview, error) {
	var out CDPreview
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/cd/previews", in: x, create: true, timeout: 2 * time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteCDPreview(ctx context.Context, id string) error {
	id, err := segment("preview", id)
	if err != nil {
		return err
	}
	return c.decode(ctx, call{method: http.MethodDelete, path: "/v1/cd/previews/" + id, timeout: callTimeout}, nil)
}
