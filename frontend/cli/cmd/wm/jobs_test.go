package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm job: a job begun prints its id; its log is followed until it ends, and wm ends with its exit code; it is listed,
// read and stopped.
func TestJobCommands(t *testing.T) {
	h := newHarness(t)
	h.api.JobReads, h.api.JobExit = 3, 2
	jobFollowEvery = time.Millisecond
	web := h.api.AddMachine("web", api.StateRunning)
	r := h.wm("", "job", "start", "web", "--cwd", "/tmp", "--env", "A=1", "--", "python3", "train.py").must(t, 0)
	id := strings.TrimSpace(r.stdout)
	if !strings.HasPrefix(id, "job_") {
		t.Fatalf("printed %q", r.stdout)
	}
	req, _ := h.api.Last(http.MethodPost, "/v1/machines/"+web.ID+"/jobs")
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil || body["cwd"] != "/tmp" || body["env"].(map[string]any)["A"] != "1" ||
		len(body["command"].([]any)) != 2 || req.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("asked %s %v", req.Body, req.Header)
	}
	followed := h.wm("", "job", "logs", "web", id, "-f").must(t, 2)
	if followed.stdout != "line 1\nline 2\nline 3\n" {
		t.Fatalf("followed %q", followed.stdout)
	}
	if got := h.wm("", "job", "get", "web", id).must(t, 0); !strings.Contains(got.stdout, "exited") || !strings.Contains(got.stdout, "python3 train.py") {
		t.Fatalf("get %q", got.stdout)
	}
	h.wm("", "job", "start", "web", "--shell", "sleep 600").must(t, 0)
	listed := h.wm("", "job", "ls", "web").must(t, 0)
	if lines := strings.Split(strings.TrimSpace(listed.stdout), "\n"); len(lines) != 3 || !strings.Contains(lines[1], "sleep 600") || !strings.Contains(lines[2], id) {
		t.Fatalf("listed %q", listed.stdout)
	}
	if got := h.wm("", "job", "stop", "web", id).must(t, 0); !strings.Contains(got.stdout, id+" exited (exit 2)") {
		t.Fatalf("stop %q", got.stdout)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"job", "start", "web"}, "say what to run"},
		{[]string{"job", "start", "web", "--shell", "x", "--", "y"}, "not both"},
		{[]string{"job", "logs", "web"}, "which machine, and which job"},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: %q", c.args, r.stderr)
		}
	}
}

// wm job wait asks the API to hold the read until the job ends, and ends with the job's exit code.
func TestJobWait(t *testing.T) {
	h := newHarness(t)
	h.api.JobReads, h.api.JobExit = 50, 3
	web := h.api.AddMachine("web", api.StateRunning)
	id := strings.TrimSpace(h.wm("", "job", "start", "web", "--", "make").must(t, 0).stdout)
	got := h.wm("", "job", "wait", "web", id).must(t, 3)
	if !strings.Contains(got.stdout, "exited") || !strings.Contains(got.stdout, "line 1") {
		t.Fatalf("wait %q", got.stdout)
	}
	req, _ := h.api.Last(http.MethodGet, "/v1/machines/"+web.ID+"/jobs/"+id)
	if req.Query.Get("wait_s") != "600" {
		t.Fatalf("asked %q", req.Query)
	}
}
