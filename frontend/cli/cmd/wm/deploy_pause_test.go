package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy runs a deployment all the time unless --sleep-when-idle asks it to sleep: with neither flag nothing is said of
// it, and it is kept awake; --always-on still says so, for scripts from before it was the default; the two said against each
// other are refused before anything is asked. One that sleeps when idle says so, one that runs all the time says nothing.
func TestADeploymentRunsAllTheTimeUnlessItIsAskedToSleepWhenIdle(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog", "--sleep-when-idle").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/old", "--name", "old", "--always-on").must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 3 || asked[0].KeepAwake != nil || asked[1].KeepAwake == nil || *asked[1].KeepAwake ||
		asked[2].KeepAwake == nil || !*asked[2].KeepAwake {
		t.Fatalf("%+v", asked)
	}
	for name, sleeps := range map[string]bool{"shop": false, "blog": true, "old": false} {
		var d api.Deployment
		if r := h.wm("", "deployments", "get", name, "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.KeepAwake == sleeps {
			t.Fatalf("%s: %s", name, r.stdout)
		}
		if r := h.wm("", "deployments", "get", name).must(t, 0); strings.Contains(r.stdout, "Sleeps when idle") != sleeps || strings.Contains(r.stdout, "Always on") {
			t.Fatalf("%s: %s", name, r.stdout)
		}
	}
	r := h.wm("", "deploy", "https://github.com/acme/both", "--name", "both", "--sleep-when-idle", "--always-on").must(t, 2)
	if !strings.Contains(r.stderr, "--sleep-when-idle and --always-on say opposite things") || len(h.api.DeployAsked()) != 3 {
		t.Fatalf("%s", r.stderr)
	}
	// changed later: asked to sleep when idle, then to run all the time again
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "shop", "--sleep-when-idle", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.KeepAwake {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "set", "shop", "--sleep-when-idle=false", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || !d.KeepAwake {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "set", "shop", "--sleep-when-idle", "--always-on").must(t, 2); !strings.Contains(r.stderr, "say opposite things") {
		t.Fatalf("%s", r.stderr)
	}
}

// wm deployments pause stops a deployment until wm deployments resume starts it again: each asks the API once, and says
// what the deployment is then; asked of one that is not there, it says so.
func TestADeploymentIsPausedAndResumed(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	if r := h.wm("", "deployments", "pause", "shop").must(t, 0); !strings.Contains(r.stdout, "paused") {
		t.Fatalf("%s", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/pause"); !ok {
		t.Fatal("not asked to pause")
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.State != api.DeployPaused {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "resume", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.State != api.DeployLive {
		t.Fatalf("%s", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/resume"); !ok {
		t.Fatal("not asked to resume")
	}
	h.wm("", "deployments", "pause").must(t, 2)
	if r := h.wm("", "deployments", "resume", "nothing").must(t, 1); r.stderr == "" {
		t.Fatal("said nothing")
	}
}
