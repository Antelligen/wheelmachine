package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Job is a command left to run in a machine: no time limit, and it goes on when the call that started it ends.
type Job struct {
	Object  string   `json:"object"`
	ID      string   `json:"id"`
	Machine string   `json:"machine"`
	Command []string `json:"command"`
	// State is running; exited, by itself; stopped, as asked; or lost, when the machine stopped under it.
	State     string  `json:"state"`
	ExitCode  *int    `json:"exit_code"`
	StartedAt string  `json:"started_at"`
	EndedAt   *string `json:"ended_at"`
	LogBytes  int64   `json:"log_bytes"`
	// Disk is the machine's disk as the machine itself sees it, and Warning says so in words when it is nearly full.
	Disk    *Disk  `json:"disk,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// Ended says whether the job has ended, in whatever way.
func (j Job) Ended() bool { return j.State != "running" }

// JobLog is a job with a part of its log: the log as text, from Offset; the next part begins at NextOffset.
type JobLog struct {
	Job
	Log        string `json:"log"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"next_offset"`
}

// JobStart is what a job runs: Command (a program and its words, with no shell) or Shell (a line for sh -lc).
type JobStart struct {
	Command []string          `json:"command,omitempty"`
	Shell   *string           `json:"shell,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Cwd     string            `json:"cwd,omitempty"`
}

func jobsPath(machine string) (string, error) {
	id, err := segment("machine", machine)
	if err != nil {
		return "", err
	}
	return "/v1/machines/" + id + "/jobs", nil
}

// StartJob starts a job in a machine and answers at once, the job running. A retry carries the same Idempotency-Key, so
// a job is never started twice for one call.
func (c *Client) StartJob(ctx context.Context, machine string, s JobStart) (*Job, error) {
	p, err := jobsPath(machine)
	if err != nil {
		return nil, err
	}
	var out Job
	if err := c.decode(ctx, call{method: http.MethodPost, path: p, in: s, create: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListJobs is a machine's jobs, the newest first.
func (c *Client) ListJobs(ctx context.Context, machine string) ([]Job, error) {
	p, err := jobsPath(machine)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []Job `json:"data"`
	}
	if err := c.decode(ctx, call{method: http.MethodGet, path: p, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// GetJob is how a job stands, with its log from offset (a negative one counts from its end): at most most bytes, or as
// many as the API gives when most is 0.
func (c *Client) GetJob(ctx context.Context, machine, job string, offset int64, most int) (*JobLog, error) {
	return c.GetJobWait(ctx, machine, job, offset, most, 0)
}

// GetJobWait is GetJob that waits up to wait (at most 10 minutes) for the job to end - exited, stopped or lost - and answers
// at once when it has; a job still running when the wait is out is answered as it stands. With a wait and no offset, the log
// is its last part.
func (c *Client) GetJobWait(ctx context.Context, machine, job string, offset int64, most int, wait time.Duration) (*JobLog, error) {
	p, err := jobsPath(machine)
	if err != nil {
		return nil, err
	}
	j, err := segment("job", job)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if offset != 0 {
		q.Set("offset", strconv.FormatInt(offset, 10))
	}
	if most > 0 {
		q.Set("max_bytes", strconv.Itoa(most))
	}
	if wait > 0 {
		q.Set("wait_s", strconv.FormatFloat(wait.Seconds(), 'f', -1, 64))
	}
	var out JobLog
	if err := c.decode(ctx, call{method: http.MethodGet, path: p + "/" + j, query: q, timeout: callTimeout + wait}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// StopJob stops a job and everything it started: asked to end, and made to after 5 seconds.
func (c *Client) StopJob(ctx context.Context, machine, job string) (*Job, error) {
	p, err := jobsPath(machine)
	if err != nil {
		return nil, err
	}
	j, err := segment("job", job)
	if err != nil {
		return nil, err
	}
	var out Job
	if err := c.decode(ctx, call{method: http.MethodPost, path: p + "/" + j + "/stop", replay: true, timeout: callTimeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
