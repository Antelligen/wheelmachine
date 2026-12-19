package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent sets a deployment's command before it starts with change_deployment, by itself - at once, or kept for Deploy in
// words that never say the command - and takes it off with "", sent as it is; what the API refuses is said in its words. And a
// diagnosis of a run failed at it names its step in words, as the hosted server's does.
func TestAnAgentSetsACommandBeforeItStarts(t *testing.T) {
	if diagnosisStages["before"] != "Running its command before it starts" {
		t.Fatalf("%q", diagnosisStages["before"])
	}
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
	if v, ok := made["before_start"]; !ok || v != nil {
		t.Fatalf("none at first: %v", made)
	}
	if d := call("change_deployment", map[string]any{"deployment": "shop", "before_start": "npm run migrate"}); d["before_start"] != "npm run migrate" {
		t.Fatalf("set: %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"before_start":"npm run migrate"}` {
		t.Fatalf("%s", got)
	}
	if d := call("change_deployment", map[string]any{"deployment": "shop", "before_start": ""}); d["object"] != "deployment" || d["before_start"] != nil {
		t.Fatalf("taken off: %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"before_start":""}` {
		t.Fatalf("%s", got)
	}
	kept := call("change_deployment", map[string]any{"deployment": "shop", "before_start": "./manage.py migrate", "stage": true})
	if data, _ := kept["data"].([]any); len(data) != 1 || data[0].(map[string]any)["field"] != "before_start" ||
		data[0].(map[string]any)["words"] != "Command before it starts: none → set" {
		t.Fatalf("kept for Deploy: %v", kept)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"before_start":"./manage.py migrate"}` {
		t.Fatalf("%s", got)
	}
	n++
	isErr, got := s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "before_start": strings.Repeat("y", 4097)})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "before_start is a command of at most 4096 bytes" {
		t.Fatalf("%v", e)
	}
}
