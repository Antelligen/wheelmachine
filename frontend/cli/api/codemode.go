package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Code Mode (GET /v1/code/search, POST /v1/code/runs and the rest): one short program run beside the API, in a sandbox of the
// key's own, and the typed calls it is written with found by their words.

// CodeRunRequest is a program to run: `Code` is the body of an async function given `wm`.
type CodeRunRequest struct {
	Code     string   `json:"code"`
	TimeoutS *float64 `json:"timeout_s,omitempty"`
	WaitS    *float64 `json:"wait_s,omitempty"`
}

// CodeRun is a run as the API answers it: what the program returned, its console's last 64 KB, its error and the calls it made.
type CodeRun struct {
	Object     string          `json:"object"`
	ID         string          `json:"id"`
	State      string          `json:"state"`
	Queued     bool            `json:"queued,omitempty"`
	Result     json.RawMessage `json:"result"`
	Logs       string          `json:"logs"`
	Error      json.RawMessage `json:"error"`
	Calls      json.RawMessage `json:"calls"`
	DurationMS int64           `json:"duration_ms"`
	CreatedAt  time.Time       `json:"created_at"`
}

// Done says whether the run has ended.
func (r *CodeRun) Done() bool { return r.State != "running" }

// CodeRunList is a key's runs, the newest first.
type CodeRunList struct {
	Object string    `json:"object"`
	Data   []CodeRun `json:"data"`
}

// CodeSearch is the typed calls that match some words.
type CodeSearch struct {
	Object string          `json:"object"`
	Q      string          `json:"q"`
	Text   string          `json:"text"`
	Hits   []CodeSearchHit `json:"hits"`
}

type CodeSearchHit struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Declaration string `json:"declaration"`
	Doc         string `json:"doc,omitempty"`
}

// SearchCode finds the typed calls a program is written with, by their words; with none, the namespaces.
func (c *Client) SearchCode(ctx context.Context, q string) (*CodeSearch, error) {
	query := url.Values{}
	if q != "" {
		query.Set("q", q)
	}
	var out CodeSearch
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/code/search", query: query, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RunCode runs a program and waits for it up to its WaitS (120 seconds when not said): a run still going comes back with the state
// running. The call is never sent twice once it may have reached the API: each makes a run.
func (c *Client) RunCode(ctx context.Context, r CodeRunRequest) (*CodeRun, error) {
	wait := 120 * time.Second
	if r.WaitS != nil {
		wait = time.Duration(*r.WaitS * float64(time.Second))
	}
	var out CodeRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/code/runs", in: r, once: true, timeout: wait + 30*time.Second}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CodeRun reads a run, waiting up to waitS seconds for it to end first.
func (c *Client) CodeRun(ctx context.Context, id string, waitS float64) (*CodeRun, error) {
	id, err := segment("run", id)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if waitS > 0 {
		q.Set("wait_s", strconv.FormatFloat(waitS, 'f', -1, 64))
	}
	var out CodeRun
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/code/runs/" + id, query: q, timeout: time.Duration(waitS*float64(time.Second)) + 30*time.Second}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CodeRuns lists the key's runs, the newest first.
func (c *Client) CodeRuns(ctx context.Context) (*CodeRunList, error) {
	var out CodeRunList
	if err := c.decode(ctx, call{method: http.MethodGet, path: "/v1/code/runs", timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = []CodeRun{}
	}
	return &out, nil
}

// StopCodeRun stops a run; one that has ended is answered as it is.
func (c *Client) StopCodeRun(ctx context.Context, id string) (*CodeRun, error) {
	id, err := segment("run", id)
	if err != nil {
		return nil, err
	}
	var out CodeRun
	if err := c.decode(ctx, call{method: http.MethodPost, path: "/v1/code/runs/" + id + "/stop", replay: true, timeout: time.Minute}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
