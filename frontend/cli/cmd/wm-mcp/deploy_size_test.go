package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// change_deployment takes size, a deployment's size by its ID: sent as the API takes it, its plan's size - at once, answered at it
// with what it comes to, and kept for Deploy with stage, said in words - an empty one told before anything is called, and one that
// opens later refused in the API's words. Its schema lists the sizes deploy_app takes.
func TestChangeDeploymentChangesTheSize(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	n := 1
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		n++
		isErr, got := s.tool(n, name, args)
		if isErr {
			t.Fatalf("%s %v: %v", name, args, got)
		}
		return got
	}
	sent := func(method, path string) string {
		t.Helper()
		r, ok := f.Last(method, path)
		if !ok {
			t.Fatalf("nothing was sent to %s %s", method, path)
		}
		return strings.TrimSpace(string(r.Body))
	}
	made := call("deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	id, project := made["id"].(string), made["deploy_project"].(string)

	d := call("change_deployment", map[string]any{"deployment": "shop", "size": "standard-4x-1gb"})
	plan, _ := d["plan"].(map[string]any)
	estimate, _ := d["estimate"].(map[string]any)
	if d["object"] != "deployment" || plan["size"] != "standard-4x-1gb" || estimate["month"] != 8.4 {
		t.Fatalf("change_deployment %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"plan":{"size":"standard-4x-1gb"}}` {
		t.Fatalf("%s", got)
	}
	kept := call("change_deployment", map[string]any{"deployment": "shop", "size": "ultra-2x-4gb", "stage": true})
	data, _ := kept["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("kept: %v", kept)
	}
	if c := data[0].(map[string]any); c["field"] != "size" || c["before"] != "standard-4x-1gb" || c["after"] != "ultra-2x-4gb" ||
		c["words"] != "Size: Standard · CPU 4X · 1 GB → Ultra · CPU 2X · 4 GB" {
		t.Fatalf("kept: %v", c)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"plan":{"size":"ultra-2x-4gb"}}` {
		t.Fatalf("%s", got)
	}
	before := len(f.Requests())
	n++
	isErr, got := s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "size": " "})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || !strings.Contains(e["detail"].(string), "size is a size by its ID") {
		t.Errorf("an empty size: %v", e)
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d calls made for an empty size", after-before)
	}
	n++
	isErr, got = s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "size": "standard-1x-256mb"})
	if e := toolFailed(t, isErr, got); !strings.Contains(e["detail"].(string), "Opens later") {
		t.Errorf("one that opens later: %v", e)
	}
	for _, tl := range tools() {
		if tl.Name == "change_deployment" && !strings.Contains(string(tl.InputSchema), `"size":{"type":"string","enum":["standard-1x-256mb"`) {
			t.Fatalf("its schema: %s", tl.InputSchema)
		}
	}
}
