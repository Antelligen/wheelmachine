package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent's deploy_app, deploy_service and change_deployment send how long a deployment that sleeps when idle waits with no
// visit before it sleeps, as the API takes it, and get_deployment reads it back. One kept for Deploy is refused before anything is
// asked, as it never waits for Deploy, and so is one out of its range.
func TestAnAgentSetsHowLongADeploymentWaitsIdleBeforeItSleeps(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	project := emptyProject(t, f, "stack")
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
	fails := func(name string, args map[string]any) map[string]any {
		t.Helper()
		n++
		isErr, got := s.tool(n, name, args)
		return toolFailed(t, isErr, got)
	}
	sent := func(method, path string) string {
		t.Helper()
		r, ok := f.Last(method, path)
		if !ok {
			t.Fatalf("nothing was sent to %s %s", method, path)
		}
		return strings.TrimSpace(string(r.Body))
	}

	made := call("deploy_app", map[string]any{"url": "https://github.com/acme/blog", "name": "blog", "start": "x", "port": 3000,
		"keep_awake": false, "idle_after_s": 600})
	if made["idle_after_s"] != 600.0 || made["keep_awake"] != false {
		t.Fatalf("deploy_app %v", made)
	}
	if got := sent(http.MethodPost, "/v1/deployments"); !strings.Contains(got, `"keep_awake":false,"idle_after_s":600`) {
		t.Fatalf("%s", got)
	}
	id := made["id"].(string)
	if d := call("get_deployment", map[string]any{"deployment": "blog"}); d["idle_after_s"] != 600.0 {
		t.Fatalf("get_deployment %v", d)
	}
	if d := call("change_deployment", map[string]any{"deployment": "blog", "idle_after_s": 1800}); d["idle_after_s"] != 1800.0 {
		t.Fatalf("change_deployment %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"idle_after_s":1800}` {
		t.Fatalf("%s", got)
	}
	svc := call("deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "start": "x", "port": 3000,
		"keep_awake": false, "idle_after_s": 900})
	if svc["idle_after_s"] != 900.0 {
		t.Fatalf("deploy_service %v", svc)
	}
	if got := sent(http.MethodPost, "/v1/deploy/projects/"+project+"/services"); !strings.Contains(got, `"keep_awake":false,"idle_after_s":900`) {
		t.Fatalf("%s", got)
	}
	// left out: nothing is sent, and it sleeps after half an hour as the API makes it
	docs := call("deploy_app", map[string]any{"url": "https://github.com/acme/docs", "name": "docs", "start": "x", "port": 3000, "keep_awake": false})
	if docs["idle_after_s"] != 1800.0 {
		t.Fatalf("deploy_app, its time left out: %v", docs)
	}
	if got := sent(http.MethodPost, "/v1/deployments"); strings.Contains(got, "idle_after_s") {
		t.Fatalf("%s", got)
	}

	// refused before anything is asked
	before := len(f.Requests())
	for _, x := range []struct {
		args  map[string]any
		words string
	}{
		{map[string]any{"deployment": "blog", "idle_after_s": 900, "stage": true}, "idle_after_s changes at once and never waits for Deploy"},
		{map[string]any{"deployment": "blog", "idle_after_s": 299}, "idle_after_s is from 300 (5 minutes) to 86400 (a day)"},
		{map[string]any{"deployment": "blog", "idle_after_s": 86401}, "idle_after_s is from 300 (5 minutes) to 86400 (a day)"},
	} {
		if e := fails("change_deployment", x.args); e["code"] != "invalid_request" || !strings.Contains(e["detail"].(string), x.words) {
			t.Errorf("%v: %v", x.args, e)
		}
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d requests sent for what was refused", after-before)
	}
}
