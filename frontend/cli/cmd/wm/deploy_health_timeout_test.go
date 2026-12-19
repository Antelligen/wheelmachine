package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// --health-timeout, an app's health check timeout: sent as it is made, and with a service added to a project; changed at once -
// 0 and off turning it off, sent as null - or kept to wait for wm deployments apply; shown by get; refused out of its bounds, and
// for a worker, before anything is asked; and said in the help of both.
func TestDeploymentsSetHealthTimeout(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--health-timeout", "300").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 1 || asked[0].HealthTimeoutS != 300 {
		t.Fatalf("%+v", asked)
	}
	if !detailSays(r.stdout, "Health check timeout", "5 min") || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	patched := func() string {
		t.Helper()
		seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+id)
		if !ok {
			t.Fatal("nothing changed")
		}
		return strings.TrimSpace(string(seen.Body))
	}
	shown := func() *int {
		t.Helper()
		var d api.Deployment
		if r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil {
			t.Fatalf("%s", r.stdout)
		}
		return d.HealthTimeoutS
	}
	// changed at once, alone, and shown
	r = h.wm("", "deployments", "set", "shop", "--health-timeout", "90").must(t, 0)
	if patched() != `{"health_timeout_s":90}` || !detailSays(r.stdout, "Health check timeout", "1 min 30 s") {
		t.Fatalf("%s %s", patched(), r.stdout)
	}
	// turned off with 0 or off: sent as null, and no longer shown
	for _, off := range []string{"0", "off", "OFF"} {
		r := h.wm("", "deployments", "set", "shop", "--health-timeout", off).must(t, 0)
		if patched() != `{"health_timeout_s":null}` || shown() != nil || strings.Contains(r.stdout, "Health check timeout") {
			t.Fatalf("%s: %s %s", off, patched(), r.stdout)
		}
		h.wm("", "deployments", "set", "shop", "--health-timeout", "45").must(t, 0)
		if n := shown(); n == nil || *n != 45 {
			t.Fatalf("%s, then 45: %v", off, n)
		}
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !detailSays(r.stdout, "Health check timeout", "45 s") {
		t.Fatalf("%s", r.stdout)
	}
	// refused before anything is asked
	for _, bad := range []string{"9", "901", "1.5", "x", "-1", "5m", ""} {
		if r := h.wm("", "deployments", "set", "shop", "--health-timeout", bad).must(t, 2); !strings.Contains(r.stderr,
			"--health-timeout is a number of seconds from 10 to 900, such as 300; 0 or off for none") {
			t.Fatalf("%q: %s", bad, r.stderr)
		}
		h.wm("", "deploy", "https://github.com/acme/other", "--name", "other", "--health-timeout", bad).must(t, 2)
	}
	if patched() != `{"health_timeout_s":45}` || len(h.api.DeployAsked()) != 1 {
		t.Fatalf("asked: %s %+v", patched(), h.api.DeployAsked())
	}
	if r := h.wm("", "deploy", "https://github.com/acme/queue", "--name", "queue", "--runs-as", "worker", "--start", "python3 worker.py",
		"--health-timeout", "60").must(t, 2); !strings.Contains(r.stderr, "--health-timeout is for an app: a worker or a job has no address to check") {
		t.Fatalf("%s", r.stderr)
	}
	if len(h.api.DeployAsked()) != 1 {
		t.Fatalf("%+v", h.api.DeployAsked())
	}
	// kept to wait, in words, and applied
	h.wm("", "deployments", "set", "shop", "--stage", "--health-timeout", "off").must(t, 0)
	var list []api.DeployChange
	if r := h.wm("", "deployments", "changes", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 1 ||
		text(list[0].Field) != "health_timeout_s" || list[0].After != nil || list[0].Words != "Health check timeout: 45 s → Off" {
		t.Fatalf("%s", r.stdout)
	}
	if n := shown(); n == nil || *n != 45 {
		t.Fatalf("changed before apply: %v", n)
	}
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	if n := shown(); n != nil {
		t.Fatalf("applied: %v", *n)
	}
	// a service added to a project, with one
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./api", "--port", "8080", "--health-timeout", "120").must(t, 0)
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].HealthTimeoutS != 120 {
		t.Fatalf("%+v", added)
	}
	// said in the help of both, in its own words (up to the next flag's)
	for _, cmd := range [][]string{{"deploy", "-h"}, {"deployments", "set", "-h"}} {
		help := strings.Join(strings.Fields(h.wm("", cmd...).must(t, 0).stdout), " ")
		at := strings.Index(help, "--health-timeout seconds ")
		if at < 0 {
			t.Fatalf("%v: no --health-timeout: %s", cmd, help)
		}
		own := help[at:]
		if next := strings.Index(own[2:], " --"); next >= 0 {
			own = own[:next+2]
		}
		if !strings.Contains(own, "a 2xx or 3xx before it goes live") || machineWord.MatchString(own) {
			t.Fatalf("%v: %s", cmd, own)
		}
	}
	if help := strings.Join(strings.Fields(h.wm("", "deployments", "set", "-h").must(t, 0).stdout), " "); !strings.Contains(help, "0 or off for none") ||
		!strings.Contains(help, "port and health check timeout apply from its next run") {
		t.Fatalf("%s", help)
	}
}
