package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// deploy_autoscaling reads a project's switch - off, each service, what they cost - and set_deploy_autoscaling turns it off at once;
// asked for it on, it never has the code we e-mail its person, nor has one sent: it says the person turns it on in the dashboard,
// in a refusal of the code's own kind, and nothing is changed.
func TestAnAgentReadsAProjectsAutoscalingAndLeavesTurningItOnToItsPerson(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.ConfirmCode = "482913"
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	// (at Ultra CPU 2X, $0.05 an hour: 100 instances at most come to $5 an hour)
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000,
		"cpus": 2, "keep_awake": true, "wait_s": 0})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	project := "dpj_" + strings.TrimPrefix(id, "dep_")
	path := "/v1/deploy/projects/" + project + "/autoscaling"
	isErr, got := s.tool(3, "deploy_autoscaling", map[string]any{"deploy_project": "shop"})
	services, _ := got["services"].([]any)
	if isErr || got["object"] != "deploy_autoscaling" || got["deploy_project"] != project || got["on"] != false || got["most"] != float64(100) ||
		len(services) != 1 || services[0].(map[string]any)["scales"] != true || got["hour_most"] != float64(5) {
		t.Fatalf("%v", got)
	}
	// on: refused as its person's to do, no code sent for it, nothing turned
	isErr, got = s.tool(4, "set_deploy_autoscaling", map[string]any{"deploy_project": project, "on": true})
	if e := toolFailed(t, isErr, got); e["code"] != "confirm_required" || !strings.Contains(e["detail"].(string), "ask your person to turn it on at the top right") {
		t.Fatalf("%v", e)
	}
	if f.ConfirmsSent != 0 {
		t.Fatalf("an agent's ask had %d codes sent", f.ConfirmsSent)
	}
	if req, _ := f.Last(http.MethodPut, path); string(req.Body) != `{"on":true}` || req.Header.Get("X-Confirm-Code") != "" {
		t.Fatalf("asked: %v %s", req.Header, req.Body)
	}
	if _, got = s.tool(5, "deploy_autoscaling", map[string]any{"deploy_project": project}); got["on"] != false {
		t.Fatalf("turned on: %v", got)
	}
	// off: at once
	if isErr, got = s.tool(6, "set_deploy_autoscaling", map[string]any{"deploy_project": "shop", "on": false}); isErr || got["on"] != false {
		t.Fatalf("%v", got)
	}
	if req, _ := f.Last(http.MethodPut, path); string(req.Body) != `{"on":false}` {
		t.Fatalf("asked: %s", req.Body)
	}
	// what it cannot ask, refused before anything is asked
	for i, args := range []map[string]any{{"deploy_project": "shop"}, {"on": false}, {"deploy_project": " ", "on": true}} {
		isErr, got := s.tool(10+i, "set_deploy_autoscaling", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
}
