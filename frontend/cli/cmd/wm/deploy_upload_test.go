package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments set --upload-limit: the most a request to a deployment's address may carry, in MB - sent as the API takes it and
// changed at once, said by get while it is on and not once 0 turns it off, waiting for wm deployments apply with --stage as any
// setting does; and one outside 0 to 512, or not a whole number, refused before anything is asked.
func TestADeploymentsUploadLimit(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	var d api.Deployment
	if r := h.wm("", "deployments", "set", "shop", "--upload-limit", "10", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.UploadLimitMB != 10 {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"upload_limit_mb":10}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !detailSays(r.stdout, "Upload limit", "10 MB") {
		t.Fatalf("%s", r.stdout)
	}
	// off: 0 is sent, as it is what turns it off, and nothing is said of it then
	h.wm("", "deployments", "set", "shop", "--upload-limit", "0").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"upload_limit_mb":0}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); strings.Contains(r.stdout, "Upload limit") {
		t.Fatalf("%s", r.stdout)
	}
	// with --stage, it waits as any setting does
	h.wm("", "deployments", "set", "shop", "--stage", "--upload-limit", "5").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+text(d.DeployProject)+"/services/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"upload_limit_mb":5}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	// what wm takes, before anything is asked
	asked := len(h.api.Requests())
	for _, mb := range []string{"513", "-1", "1.5", "ten"} {
		if r := h.wm("", "deployments", "set", "shop", "--upload-limit", mb).must(t, 2); !strings.Contains(r.stderr, "upload-limit") {
			t.Fatalf("%s: %s", mb, r.stderr)
		}
	}
	if len(h.api.Requests()) != asked {
		t.Fatal("a limit wm refuses was sent")
	}
	if r := h.wm("", "deployments", "set", "-h").must(t, 0); !strings.Contains(r.stdout, "--upload-limit") || !strings.Contains(r.stdout, "512") {
		t.Fatalf("%s", r.stdout)
	}
}
