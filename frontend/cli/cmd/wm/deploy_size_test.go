package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments set --size: a deployment's size changed by its ID - sent as the API takes it, its plan's size, and answered at it -
// and kept for wm deployments apply with --stage, as any setting is; an empty one refused before anything is asked.
func TestADeploymentsSizeIsChanged(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "shop", "--size", "standard-4x-1gb", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.Plan == nil || d.Plan.Size != "standard-4x-1gb" {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"plan":{"size":"standard-4x-1gb"}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	h.wm("", "deployments", "set", "shop", "--stage", "--size", "ultra-2x-4gb").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+text(d.DeployProject)+"/services/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"plan":{"size":"ultra-2x-4gb"}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	asked := len(h.api.Requests())
	if r := h.wm("", "deployments", "set", "shop", "--size", " ").must(t, 2); !strings.Contains(r.stderr, "--size") {
		t.Fatalf("%s", r.stderr)
	}
	if len(h.api.Requests()) != asked {
		t.Fatal("an empty size was sent")
	}
	// (its help read as words, whatever the lines it is wrapped at)
	if r := h.wm("", "deployments", "set", "-h").must(t, 0); !strings.Contains(r.stdout, "--size") ||
		!strings.Contains(strings.Join(strings.Fields(r.stdout), " "), "charged at the new size") {
		t.Fatalf("%s", r.stdout)
	}
}
