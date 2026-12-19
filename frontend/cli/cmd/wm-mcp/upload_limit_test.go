package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// change_deployment takes upload_limit_mb, the most a request to a deployment's address may carry: changed at once - the tool goes
// ahead by itself, as a change that deletes nothing and spends nothing - and kept for Deploy with stage; 0 is sent, as it is what
// turns it off; one outside 0 to 512, or not a whole number, is told before anything is called. Its schema says the same 0 to 512.
func TestChangeDeploymentSetsTheUploadLimit(t *testing.T) {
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

	if d := call("change_deployment", map[string]any{"deployment": "shop", "upload_limit_mb": 10}); d["object"] != "deployment" || d["upload_limit_mb"] != 10.0 {
		t.Fatalf("change_deployment %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"upload_limit_mb":10}` {
		t.Fatalf("%s", got)
	}
	if d := call("change_deployment", map[string]any{"deployment": "shop", "upload_limit_mb": 0}); d["upload_limit_mb"] != 0.0 {
		t.Fatalf("turned off: %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"upload_limit_mb":0}` {
		t.Fatalf("%s", got)
	}
	if kept := call("change_deployment", map[string]any{"deployment": "shop", "upload_limit_mb": 5, "stage": true}); kept["object"] != "list" {
		t.Fatalf("change_deployment, kept: %v", kept)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"upload_limit_mb":5}` {
		t.Fatalf("%s", got)
	}
	before := len(f.Requests())
	for _, mb := range []any{513, -1, 1.5, "5"} {
		n++
		isErr, got := s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "upload_limit_mb": mb})
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || !strings.Contains(e["detail"].(string), "upload_limit_mb") {
			t.Errorf("%v: %v", mb, e)
		}
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d calls made for a limit asked wrongly", after-before)
	}

	// its schema: a whole number from 0 to 512, and the tool one that changes, never one that takes anything away
	for _, tl := range tools() {
		if tl.Name != "change_deployment" {
			continue
		}
		var schema struct {
			Properties map[string]struct {
				Type    string `json:"type"`
				Minimum *int   `json:"minimum"`
				Maximum *int   `json:"maximum"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(tl.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		p, ok := schema.Properties["upload_limit_mb"]
		if !ok || p.Type != "integer" || p.Minimum == nil || *p.Minimum != 0 || p.Maximum == nil || *p.Maximum != 512 {
			t.Fatalf("upload_limit_mb: %+v", p)
		}
		if tl.Annotations.DestructiveHint {
			t.Fatal("change_deployment is said to take something away")
		}
		return
	}
	t.Fatal("no change_deployment among the tools")
}
