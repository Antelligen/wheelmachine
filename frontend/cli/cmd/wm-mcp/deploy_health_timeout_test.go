package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent sets a deployment's health check timeout with change_deployment, at once or kept for Deploy, and turns it off with
// 0 - sent as null, which the API reads as none; out of its bounds, it is told before anything is called.
func TestAnAgentSetsAHealthTimeout(t *testing.T) {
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
	if d := call("change_deployment", map[string]any{"deployment": "shop", "health_timeout_s": 300}); d["health_timeout_s"] != 300.0 {
		t.Fatalf("set: %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"health_timeout_s":300}` {
		t.Fatalf("%s", got)
	}
	if d := call("change_deployment", map[string]any{"deployment": "shop", "health_timeout_s": 0}); d["object"] != "deployment" || d["health_timeout_s"] != nil {
		t.Fatalf("turned off: %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"health_timeout_s":null}` {
		t.Fatalf("%s", got)
	}
	kept := call("change_deployment", map[string]any{"deployment": "shop", "health_timeout_s": 90, "stage": true})
	if data, _ := kept["data"].([]any); len(data) != 1 || data[0].(map[string]any)["field"] != "health_timeout_s" ||
		data[0].(map[string]any)["words"] != "Health check timeout: Off → 1 min 30 s" {
		t.Fatalf("kept for Deploy: %v", kept)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"health_timeout_s":90}` {
		t.Fatalf("%s", got)
	}
	before := len(f.Requests())
	for _, bad := range []int{5, -1, 901} {
		n++
		isErr, got := s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "health_timeout_s": bad})
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "health_timeout_s is 0 to turn it off, or from 10 to 900" {
			t.Fatalf("%d: %v", bad, e)
		}
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d calls made for what was asked wrongly", after-before)
	}
}
