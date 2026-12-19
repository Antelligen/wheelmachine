package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A service's instances, a tool for each way: one added (add_instance) or taken away (remove_instance) at a time, how many run
// now said in words; a call its person's rules make wait for approval answered with its request, nothing done; the API's own
// refusals passed on; what is asked wrongly told before anything is called; and the one tool that did both is gone.
func TestAServicesInstancesAreAskedForByTheirTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	isErr, got := s.tool(3, "add_instance", map[string]any{"deployment": "shop"})
	if note, _ := got["note"].(string); isErr || got["id"] != id || got["instances"] != float64(2) || !strings.Contains(note, "Another instance is starting") {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(4, "remove_instance", map[string]any{"deployment": id})
	if note, _ := got["note"].(string); isErr || got["instances"] != float64(1) || !strings.Contains(note, "runs 1 instance") || strings.Contains(note, "instances") {
		t.Fatalf("%v", got)
	}
	// the API's own words, as they come
	isErr, got = s.tool(5, "remove_instance", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "It runs one instance: there is none to remove." {
		t.Fatalf("%v", e)
	}
	// held: nothing done, the request told with what it waits for
	f.HoldDeployCalls(true)
	isErr, got = s.tool(6, "add_instance", map[string]any{"deployment": "shop"})
	if isErr || got["object"] != "request" || got["kind"] != api.RequestDeploy || got["state"] != "waiting" || got["rule"] != api.DeployRuleScale ||
		got["note"] != heldNoteOf(f, got["id"].(string)) {
		t.Fatalf("%v", got)
	}
	// never: the rule's own refusal
	f.Deploy.Rules = &api.DeployRules{Object: "deploy_rules", Rules: api.DeployRuleSet{Scale: api.AgentsNever}}
	isErr, got = s.tool(7, "add_instance", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["detail"] != "Your rules don't let agents scale a service." {
		t.Fatalf("%v", e)
	}
	f.HoldDeployCalls(false)
	isErr, got = s.tool(8, "add_instance", map[string]any{"deployment": "shop"})
	if !isErr && got["instances"] != float64(2) {
		t.Fatalf("nothing was done while it was held or refused: %v", got)
	}
	for i, c := range []struct {
		tool string
		args map[string]any
	}{
		{"add_instance", map[string]any{"deployment": "shop", "add": 1}},
		{"remove_instance", map[string]any{"deployment": "shop", "remove": 1}},
		{"add_instance", map[string]any{}},
		{"remove_instance", map[string]any{"deployment": " "}},
	} {
		isErr, got := s.tool(10+i, c.tool, c.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%s %v: %v", c.tool, c.args, e)
		}
	}
	isErr, got = s.tool(21, "add_instance", map[string]any{"deployment": "nothing"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if got := s.request(22, "tools/call", map[string]any{"name": "deployment_instances", "arguments": map[string]any{"deployment": "shop", "add": 1}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deployment_instances" {
		t.Fatalf("the tool that did both is gone: %v", got)
	}
}
