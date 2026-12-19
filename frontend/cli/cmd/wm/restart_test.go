package main

import (
	"net/http"
	"strings"
	"testing"
)

// wm deployments restart starts a deployment's live version again - nothing fetched or built - and follows its run to its end, or
// with --no-wait answers once it is begun; one with a run under way is refused in the API's words. The help lists it.
func TestADeploymentsLiveVersionIsStartedAgain(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	r := h.wm("", "deployments", "restart", "shop").must(t, 0)
	if !strings.Contains(r.stdout, "live") || !strings.Contains(r.stderr, "Starting the live version again") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/restart"); !ok || len(seen.Body) != 0 {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	h.wm("", "deployments", "restart", "shop", "--no-wait").must(t, 0)
	if r := h.wm("", "deployments", "restart", "shop").must(t, 1); !strings.Contains(r.stderr, "under way") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "restart").must(t, 2); !strings.Contains(r.stderr, "which deployment") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "-h").must(t, 0); !strings.Contains(r.stdout, "restart <deployment>") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "restart", "-h").must(t, 0); !strings.Contains(r.stdout+r.stderr, "Nothing is fetched or built") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
}
