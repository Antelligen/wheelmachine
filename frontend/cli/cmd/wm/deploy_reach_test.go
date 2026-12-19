package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy --reach and wm deployments set --reach: what a deployment can reach of the internet - everything, as when left out;
// nothing; or the names given, one a flag - sent as the API takes it, said by get where it is less than everything, waiting for
// wm deployments apply with --stage as any setting does, and checked before anything is asked.
func TestWhatADeploymentCanReach(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000",
		"--reach", "api.example.com", "--reach", "*.stripe.com").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments"); !ok ||
		!strings.Contains(string(seen.Body), `"reach":{"to":"names","names":["api.example.com","*.stripe.com"]}`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "only api.example.com and *.stripe.com") {
		t.Fatalf("%s", r.stdout)
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "shop", "--reach", "nothing", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.Reach == nil || d.Reach.To != "nothing" {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"reach":{"to":"nothing"}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "nothing outside") {
		t.Fatalf("%s", r.stdout)
	}
	// everything, as every deployment always could: not said
	h.wm("", "deployments", "set", "shop", "--reach", "everything").must(t, 0)
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); strings.Contains(r.stdout, "Can reach") {
		t.Fatalf("%s", r.stdout)
	}
	// with --stage, it waits as any setting does
	h.wm("", "deployments", "set", "shop", "--stage", "--reach", "example.com").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+text(d.DeployProject)+"/services/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"reach":{"to":"names","names":["example.com"]}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	// what wm takes, before anything is asked
	for _, args := range [][]string{
		{"deployments", "set", "shop", "--reach", "nothing", "--reach", "example.com"},
		{"deployments", "set", "shop", "--reach", "everything", "--reach", "nothing"},
		{"deploy", "https://github.com/acme/other", "--start", "npm start", "--port", "3000", "--reach", " "},
	} {
		if r := h.wm("", args...).must(t, 2); !strings.Contains(r.stderr, "--reach") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
}

// wm deploy --into --reach: each service added to a project says what it can reach, as wm deploy does for a deployment - a worker
// deployed at once, a job waiting for Deploy beside it, each with its own, sent as the API takes it and said by get.
func TestWhatEachServiceAddedCanReach(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	r := h.wm("", "deploy", "https://github.com/acme/queue", "--into", "stack", "--kind", "worker", "--start", "python3 worker.py",
		"--reach", "api.example.com").must(t, 0)
	queue := addedID(t, r)
	r = h.wm("", "deploy", "https://github.com/acme/report", "--into", "stack", "--kind", "job", "--start", "python3 report.py",
		"--reach", "nothing").must(t, 0)
	report := addedID(t, r)
	if !detailSays(r.stdout, "State", "waiting_for_deploy") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "get", queue, "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.DeployProject == nil {
		t.Fatalf("%s", r.stdout)
	}
	seen, ok := h.api.Last(http.MethodPost, "/v1/deploy/projects/"+*d.DeployProject+"/services")
	if !ok || !strings.Contains(string(seen.Body), `"reach":{"to":"nothing"}`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	for id, says := range map[string]string{queue: "only api.example.com", report: "nothing outside"} {
		if r := h.wm("", "deployments", "get", id).must(t, 0); !detailSays(r.stdout, "Can reach", says) {
			t.Fatalf("%s", r.stdout)
		}
	}
	if r := h.wm("", "deploy", "https://github.com/acme/other", "--into", "stack", "--kind", "worker", "--start", "x", "--reach", "nothing",
		"--reach", "example.com").must(t, 2); !strings.Contains(r.stderr, "--reach") || len(h.api.DeployAdded()) != 2 {
		t.Fatalf("%s", r.stderr)
	}
}

// --reach says the most a deployment lists as the API takes it - 245 names and ranges, so that its builds reach every one of them -
// on wm deploy and on wm deployments set alike.
func TestReachSaysTheMostADeploymentLists(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"deploy", "-h"}, {"deployments", "set", "-h"}} {
		if r := h.wm("", args...).must(t, 0); !strings.Contains(r.stdout, "up to 245") || strings.Contains(r.stdout, "up to 256") {
			t.Fatalf("wm %s:\n%s", strings.Join(args, " "), r.stdout)
		}
	}
}
