package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A project's environments, a tool for each thing done with them: list_environments lists them, copy_environment copies its
// Production into one - its services followed as any is - get_environment reads one as it stands, by its name or id, and
// delete_environment deletes it, the project named as a person names it; what the API refuses is said in its words, what each
// tool takes before anything is asked, and the one tool that did three of them is gone.
func TestAProjectsEnvironmentsAreListedCopiedReadAndDeletedByTheirTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr || made["state"] != api.DeployLive {
		t.Fatalf("%v", made)
	}
	project := made["deploy_project"].(string)
	isErr, e := s.tool(3, "copy_environment", map[string]any{"deploy_project": "shop", "name": "staging"})
	services, _ := e["services"].([]any)
	if isErr || e["kind"] != "copy" || e["name"] != "staging" || e["address"] != "https://staging-shop.run.wheelmachine.ai" || len(services) != 1 {
		t.Fatalf("%v", e)
	}
	staging := e["id"].(string)
	if seen, ok := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/environments"); !ok || strings.TrimSpace(string(seen.Body)) != `{"name":"staging"}` {
		t.Fatalf("asked: %v %s", ok, seen.Body)
	}
	if isErr, got := s.tool(4, "get_deployment", map[string]any{"deployment": services[0], "wait_s": 5}); isErr || got["kind"] != "copy" || got["state"] != api.DeployLive {
		t.Fatalf("%v", got)
	}
	isErr, list := s.tool(5, "list_environments", map[string]any{"deploy_project": made["id"]})
	if data, _ := list["data"].([]any); isErr || len(data) != 2 || data[0].(map[string]any)["kind"] != "production" || data[1].(map[string]any)["id"] != staging {
		t.Fatalf("%v", list)
	}
	// one read as it stands, by its name or its id
	for i, which := range []string{"staging", "Staging", staging} {
		isErr, got := s.tool(6+i, "get_environment", map[string]any{"deploy_project": "shop", "environment": which})
		if isErr || got["id"] != staging || got["name"] != "staging" || got["kind"] != "copy" {
			t.Fatalf("%s: %v", which, got)
		}
	}
	if _, ok := f.Last(http.MethodGet, "/v1/deploy/projects/"+project+"/environments/"+staging); !ok {
		t.Fatal("not asked for it")
	}
	isErr, got := s.tool(9, "get_environment", map[string]any{"deploy_project": "shop", "environment": "qa"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	// a copy of the copy, by its name
	if isErr, got := s.tool(10, "copy_environment", map[string]any{"deploy_project": project, "name": "qa", "from": "staging"}); isErr ||
		got["from"] != staging {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(11, "copy_environment", map[string]any{"deploy_project": "shop", "name": "staging"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "This project has an environment called staging already." {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(12, "delete_environment", map[string]any{"deploy_project": "shop", "environment": "production"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "Production can't be deleted: delete the project instead." {
		t.Fatalf("%v", e)
	}
	if isErr, got := s.tool(13, "delete_environment", map[string]any{"deploy_project": "shop", "environment": "staging"}); isErr ||
		got["environment"] != staging || got["deleted"] != true {
		t.Fatalf("%v", got)
	}
	if _, ok := f.Last(http.MethodDelete, "/v1/deploy/projects/"+project+"/environments/"+staging); !ok {
		t.Fatal("not asked to delete it")
	}
	isErr, got = s.tool(14, "list_environments", map[string]any{"deploy_project": "no-such"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	asked := len(f.Requests())
	for i, c := range []struct {
		tool string
		args map[string]any
	}{
		{"copy_environment", map[string]any{"deploy_project": "shop"}},
		{"copy_environment", map[string]any{"name": "staging"}},
		{"delete_environment", map[string]any{"deploy_project": "shop"}},
		{"delete_environment", map[string]any{"deploy_project": "shop", "environment": "staging", "from": "production"}},
		{"get_environment", map[string]any{"deploy_project": "shop", "environment": " "}},
		{"list_environments", map[string]any{"deploy_project": "shop", "name": "staging"}},
		{"list_environments", map[string]any{}},
		{"copy_environment", map[string]any{"deploy_project": "shop", "action": "create", "name": "staging"}},
	} {
		isErr, got := s.tool(20+i, c.tool, c.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%s %v: %v", c.tool, c.args, e)
		}
	}
	if len(f.Requests()) != asked {
		t.Fatalf("asked the API: %v", f.Requests()[asked:])
	}
	if got := s.request(30, "tools/call", map[string]any{"name": "deploy_environments", "arguments": map[string]any{"deploy_project": "shop"}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deploy_environments" {
		t.Fatalf("the tool that did three of them is gone: %v", got)
	}
}
