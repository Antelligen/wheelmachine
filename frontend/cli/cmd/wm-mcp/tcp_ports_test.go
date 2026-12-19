package main

import (
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A deployment's TCP ports, a tool for each thing done with them: until they open, listed with the words they open later in and
// an add refused in the API's; then added - at a public port picked, or the one asked for - listed and taken off, the deployment
// named by its name; what is asked wrongly is told before anything is called, and the one tool that did all three is gone.
func TestADeploymentsTCPPortsAreAddedListedAndTakenOffByTheirTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	if isErr, got := s.tool(3, "list_tcp_ports", map[string]any{"deployment": "shop"}); isErr || got["object"] != "list" ||
		got["open"] != false || got["opens_later"] != "Opens later" || len(got["data"].([]any)) != 0 {
		t.Fatalf("%v", got)
	}
	isErr, got := s.tool(4, "add_tcp_port", map[string]any{"deployment": "shop", "port": 5432})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "TCP ports open later." {
		t.Fatalf("%v", e)
	}
	f.TCPOpen(true)
	isErr, added := s.tool(5, "add_tcp_port", map[string]any{"deployment": "shop", "port": 5432})
	if isErr || added["port"] != 5432.0 || added["public_port"] != 20000.0 || added["address"] != "shop.run.wheelmachine.ai:20000" ||
		added["deployment"] != id {
		t.Fatalf("%v", added)
	}
	isErr, asked := s.tool(6, "add_tcp_port", map[string]any{"deployment": id, "port": 1883, "public_port": 24242})
	if isErr || asked["public_port"] != 24242.0 || asked["address"] != "shop.run.wheelmachine.ai:24242" {
		t.Fatalf("%v", asked)
	}
	if isErr, got := s.tool(7, "list_tcp_ports", map[string]any{"deployment": "shop"}); isErr || got["open"] != true ||
		got["opens_later"] != nil || len(got["data"].([]any)) != 2 || got["data"].([]any)[0].(map[string]any)["port"] != 1883.0 {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(8, "delete_tcp_port", map[string]any{"deployment": "shop", "port": 1883}); isErr ||
		got["removed"] != true || got["port"] != 1883.0 || got["deployment"] != id {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(9, "list_tcp_ports", map[string]any{"deployment": "shop"}); isErr || len(got["data"].([]any)) != 1 {
		t.Fatalf("%v", got)
	}
	for i, call := range []struct {
		tool string
		args map[string]any
	}{
		{"add_tcp_port", map[string]any{"deployment": "shop"}},
		{"delete_tcp_port", map[string]any{"deployment": "shop", "port": 70000}},
		{"delete_tcp_port", map[string]any{"deployment": "shop", "port": 5432, "public_port": 24242}},
		{"list_tcp_ports", map[string]any{"deployment": "shop", "port": 5432}},
		{"list_tcp_ports", map[string]any{}},
		{"add_tcp_port", map[string]any{"deployment": "shop", "action": "add", "port": 5432}},
	} {
		isErr, got := s.tool(10+i, call.tool, call.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%s %v: %v", call.tool, call.args, e)
		}
	}
	isErr, got = s.tool(20, "delete_tcp_port", map[string]any{"deployment": "shop", "port": 1883})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if got := s.request(21, "tools/call", map[string]any{"name": "deployment_tcp_ports", "arguments": map[string]any{"deployment": "shop"}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deployment_tcp_ports" {
		t.Fatalf("the tool that did all three is gone: %v", got)
	}
}
