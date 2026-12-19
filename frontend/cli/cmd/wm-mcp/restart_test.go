package main

import (
	"net/http"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// restart_service starts a deployment's live version again: a run of its own, the version it starts the live one's (rollback_to),
// answered once it has ended, or after wait_s. A run under way is refused in the API's words; a call its person's rules make wait
// for approval is answered with its request, nothing begun; what is asked wrongly is told before anything is called.
func TestRestartServiceStartsTheLiveVersionAgain(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr || made["state"] != api.DeployLive {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	live := made["run"].(map[string]any)["id"]
	isErr, got := s.tool(3, "restart_service", map[string]any{"deployment": "shop"})
	run, _ := got["run"].(map[string]any)
	if isErr || got["id"] != id || run["why"] != "restart" || run["id"] == live || run["rollback_to"] != live || run["state"] != "live" {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments/"+id+"/restart"); !ok || len(seen.Body) != 0 {
		t.Fatalf("the call: %v %q", ok, seen.Body)
	}
	// not waited for: answered as begun; and another while it is under way, refused as the API refuses it
	isErr, got = s.tool(4, "restart_service", map[string]any{"deployment": id, "wait_s": 0})
	if run, _ := got["run"].(map[string]any); isErr || run["why"] != "restart" || run["ended_at"] != nil {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(5, "restart_service", map[string]any{"deployment": id})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" {
		t.Fatalf("%v", e)
	}
	if isErr, got := s.tool(6, "get_deployment", map[string]any{"deployment": id, "wait_s": 5}); isErr || got["run"].(map[string]any)["ended_at"] == nil {
		t.Fatalf("%v", got)
	}
	// held: nothing begun, the request told with what it waits for
	f.HoldDeployCalls(true)
	isErr, got = s.tool(7, "restart_service", map[string]any{"deployment": "shop"})
	if isErr || got["object"] != "request" || got["kind"] != api.RequestDeploy || got["state"] != "waiting" || got["rule"] != api.DeployRuleProd ||
		got["what"] != "Restart shop" || got["note"] != heldNoteOf(f, got["id"].(string)) {
		t.Fatalf("%v", got)
	}
	f.HoldDeployCalls(false)
	for i, args := range []map[string]any{
		{},
		{"deployment": " "},
		{"deployment": "shop", "wait_s": 601},
		{"deployment": "shop", "run": "dpr_1"},
	} {
		isErr, got := s.tool(10+i, "restart_service", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
	isErr, got = s.tool(20, "restart_service", map[string]any{"deployment": "nothing"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
}

// One with no version live yet is refused in the API's words, never as a machine.
func TestRestartServiceOfOneWithNoVersionLiveSaysSo(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.Fails = "The build failed (exit 1)."
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr || made["state"] != api.DeployFailed {
		t.Fatalf("%v", made)
	}
	isErr, got := s.tool(3, "restart_service", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "it has no version live to restart: deploy it first" {
		t.Fatalf("%v", e)
	}
}
