package main

import (
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A deployment's variables, a tool for each thing done with them: one named from Secrets or set to a deployment's address, each a
// change that waits for Deploy (apply false: agents_ask_test.go has one deployed by itself), listed, and taken away; what is asked
// wrongly is told before anything is called, and the one tool that did all three is gone.
func TestADeploymentsVariablesAreSetListedAndTakenAwayByTheirTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	isErr, set := s.tool(3, "set_variable", map[string]any{"deployment": "shop", "name": "SHOP_URL", "set_by": "shop", "apply": false})
	if data := set["data"].([]any); isErr || len(data) != 1 || data[0].(map[string]any)["kind"] != "var" || data[0].(map[string]any)["service"] != id ||
		data[0].(map[string]any)["state"] != "waiting" {
		t.Fatalf("%v", set)
	}
	if isErr, got := s.tool(4, "set_variable", map[string]any{"deployment": "shop", "name": "STRIPE_KEY", "from_secrets": true, "apply": false}); isErr {
		t.Fatalf("%v", got)
	}
	isErr, listed := s.tool(5, "list_variables", map[string]any{"deployment": id})
	data := listed["data"].([]any)
	if isErr || len(data) != 2 {
		t.Fatalf("%v", listed)
	}
	for _, v := range data {
		v := v.(map[string]any)
		if v["change"].(map[string]any)["kind"] != "add" || v["name"] == "STRIPE_KEY" && (v["value"] != nil || v["from_secrets"] != true) {
			t.Fatalf("%v", v)
		}
	}
	if isErr, got := s.tool(6, "delete_variable", map[string]any{"deployment": "shop", "name": "SHOP_URL"}); isErr {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(7, "list_variables", map[string]any{"deployment": "shop"}); isErr || len(got["data"].([]any)) != 1 {
		t.Fatalf("%v", got)
	}
	for i, call := range []struct {
		tool string
		args map[string]any
	}{
		{"set_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL"}},
		{"set_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL", "value": "debug", "from_secrets": true}},
		{"set_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL", "value": 7}},
		{"set_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL", "value": "debug", "apply": "yes"}},
		{"set_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL", "set_by": "shop", "from_secrets": true}},
		{"set_variable", map[string]any{"deployment": "shop", "name": "lower", "from_secrets": true}},
		{"delete_variable", map[string]any{"deployment": "shop", "name": "LOG_LEVEL", "from_secrets": true}},
		{"delete_variable", map[string]any{"deployment": "shop"}},
		{"list_variables", map[string]any{"deployment": "shop", "name": "LOG_LEVEL"}},
		{"list_variables", map[string]any{}},
	} {
		isErr, got := s.tool(10+i, call.tool, call.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%s %v: %v", call.tool, call.args, e)
		}
	}
	isErr, got := s.tool(20, "delete_variable", map[string]any{"deployment": "shop", "name": "NOPE"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if got := s.request(21, "tools/call", map[string]any{"name": "deployment_variables", "arguments": map[string]any{"deployment": "shop"}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deployment_variables" {
		t.Fatalf("the tool that did all three is gone: %v", got)
	}
}
