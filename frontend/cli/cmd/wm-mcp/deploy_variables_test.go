package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// deploy_app and deploy_service give what they make its own variables, each a plain value by name, as the API takes them; a name
// that is not a variable's is refused before anything is asked, in words that never say a value.
func TestDeployToolsGiveVariablesAsTheyMake(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, got := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "npm start", "port": 3000,
		"build": "npm ci", "wait_s": 0, "variables": map[string]any{"LOG_LEVEL": "debug", "EMPTY": ""}}); isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments"); !ok || !strings.Contains(string(seen.Body), `"variables":{"EMPTY":"","LOG_LEVEL":"debug"}`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	project := emptyProject(t, f, "stack")
	if isErr, got := s.tool(3, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "start": "./app",
		"port": 8080, "build": "", "wait_s": 0, "variables": map[string]any{"MODE": "strict"}}); isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/services"); !ok || !strings.Contains(string(seen.Body), `"variables":{"MODE":"strict"}`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	for i, bad := range []map[string]any{{"log level": "quiet9"}, {"": "quiet9"}, {"PORT=1": "quiet9"}} {
		isErr, got := s.tool(4+i, "deploy_app", map[string]any{"url": "https://github.com/acme/blog", "name": "blog", "start": "npm start", "port": 3000,
			"build": "", "wait_s": 0, "variables": bad})
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || strings.Contains(e["detail"].(string), "quiet") {
			t.Fatalf("%v: %v", bad, e)
		}
	}
	if len(f.DeployAsked()) != 1 {
		t.Fatalf("%+v", f.DeployAsked())
	}
}

// deploy_app and deploy_service link what they make to a database of the account, by its name or its id, as the API takes it;
// the API's "no such database" comes back as it is said.
func TestDeployToolsLinkADatabase(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, got := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/board", "name": "board", "start": "bun run start",
		"port": 3000, "build": "", "wait_s": 0, "database": "teamboard"}); isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments"); !ok || !strings.Contains(string(seen.Body), `"database":"teamboard"`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	project := emptyProject(t, f, "stack")
	if isErr, got := s.tool(3, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "start": "./app",
		"port": 8080, "build": "", "wait_s": 0, "database": "db_01jb2xk3n4p5q6r7s8t9v0w1x2"}); isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/services"); !ok || !strings.Contains(string(seen.Body), `"database":"db_01jb2xk3n4p5q6r7s8t9v0w1x2"`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	f.Refuse = func(q *http.Request) *fakeapi.Refusal {
		if q.Method == http.MethodPost && q.URL.Path == "/v1/deployments" {
			return &fakeapi.Refusal{Status: 404, Code: "not_found", Detail: "no such database"}
		}
		return nil
	}
	isErr, got := s.tool(4, "deploy_app", map[string]any{"url": "https://github.com/acme/blog", "name": "blog", "start": "npm start", "port": 3000,
		"build": "", "wait_s": 0, "database": "no-such-board"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || e["detail"] != "no such database" {
		t.Fatalf("%v", e)
	}
}
