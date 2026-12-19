package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A deployment's own domains, a tool for each thing done with them: added with the two records to make, checked, listed and
// taken off, the deployment named by its name; what is asked wrongly is told before anything is called, and the one tool that
// did all four is gone.
func TestADeploymentsDomainsAreAddedCheckedListedAndTakenOffByTheirTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	isErr, added := s.tool(3, "add_domain", map[string]any{"deployment": "shop", "domain": "Shop.Example.com"})
	if isErr || added["name"] != "shop.example.com" || added["state"] != api.DomainWaiting || added["deployment"] != id {
		t.Fatalf("%v", added)
	}
	records := added["records"].([]any)
	if len(records) != 2 || records[0].(map[string]any)["value"] != "domains.run.wheelmachine.ai" ||
		!strings.HasPrefix(records[1].(map[string]any)["value"].(string), "wheelmachine-verify=") {
		t.Fatalf("%v", records)
	}
	f.DomainsFound(true)
	if isErr, got := s.tool(4, "check_domain", map[string]any{"deployment": "shop", "domain": "shop.example.com"}); isErr ||
		got["state"] != api.DomainActive {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(5, "list_domains", map[string]any{"deployment": id}); isErr || got["object"] != "list" || len(got["data"].([]any)) != 1 {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(6, "delete_domain", map[string]any{"deployment": "shop", "domain": "shop.example.com."}); isErr ||
		got["removed"] != true || got["domain"] != "shop.example.com" || got["deployment"] != id {
		t.Fatalf("%v", got)
	}
	if isErr, got := s.tool(7, "list_domains", map[string]any{"deployment": "shop"}); isErr || len(got["data"].([]any)) != 0 {
		t.Fatalf("%v", got)
	}
	for i, call := range []struct {
		tool string
		args map[string]any
	}{
		{"add_domain", map[string]any{"deployment": "shop"}},
		{"check_domain", map[string]any{"deployment": "shop", "domain": " "}},
		{"delete_domain", map[string]any{"domain": "shop.example.com"}},
		{"list_domains", map[string]any{"deployment": "shop", "domain": "shop.example.com"}},
		{"list_domains", map[string]any{}},
		{"add_domain", map[string]any{"deployment": "shop", "action": "add", "domain": "shop.example.com"}},
	} {
		isErr, got := s.tool(10+i, call.tool, call.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%s %v: %v", call.tool, call.args, e)
		}
	}
	isErr, got := s.tool(20, "delete_domain", map[string]any{"deployment": "shop", "domain": "shop.example.com"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if got := s.request(21, "tools/call", map[string]any{"name": "deployment_domains", "arguments": map[string]any{"deployment": "shop"}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deployment_domains" {
		t.Fatalf("the tool that did all four is gone: %v", got)
	}
}
