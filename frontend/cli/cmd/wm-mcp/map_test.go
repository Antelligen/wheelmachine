package main

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// The map an agent builds a project from: each block of a project made of blocks - a frontend and a backend from templates and an
// empty worker - with how it runs and stands, where its code goes and how a change of it is deployed, what the empty one needs,
// the blocks each reaches and the variables each gets, by name and what of another block it is made of, never a value; the same
// project named by its id, its name or one of its blocks; once it is on GitHub, its repository and a folder for each block, a
// push deploying it; and a project nobody has, answered as none.
func TestTheProjectMapAnswersTheBlocksTheirCodeAndTheirLinks(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	connect := connectTo(f)
	c, err := connect()
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.CreateDeployProject(context.Background(), api.DeployProjectCreate{Name: "shop", Blocks: []api.DeployBlock{
		{Kind: api.DeployBlockFrontend, Template: "nextjs"}, {Kind: api.DeployBlockBackend, Template: "go"}, {Kind: api.DeployBlockWorker}}})
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, connect)
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "deploy_project_map", map[string]any{"deploy_project": "shop"})
	if isErr || got["object"] != "deploy_project_map" || got["id"] != p.ID || got["name"] != "shop" || got["code"] != nil {
		t.Fatalf("%v", got)
	}
	blocks := got["blocks"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("%v", blocks)
	}
	byName := map[string]map[string]any{}
	for _, b := range blocks {
		b := b.(map[string]any)
		byName[b["name"].(string)] = b
	}
	web, back, worker := byName["web"], byName["api"], byName["worker"]
	if web == nil || back == nil || worker == nil {
		t.Fatalf("%v", blocks)
	}
	files := map[string]any{"kind": "files"}
	for _, x := range []struct {
		b                map[string]any
		runsAs, template any
		reaches          []any
		variable, from   string
		needs, hasPort   bool
		stateSays        string
	}{
		{web, "app", "nextjs", []any{"api"}, "API_URL", "api.ADDRESS", false, true, ""},
		{back, "app", "go", []any{"web"}, "WEB_ORIGIN", "web.ADDRESS", false, true, ""},
		{worker, "worker", nil, []any{"api"}, "API_URL", "api.ADDRESS", true, false, api.DeployWaitingForCode},
	} {
		b := x.b
		// (what it is told to do carries the service's id, never its name, which is its people's words: the review of #379, 10)
		id, _ := b["id"].(string)
		if b["runs_as"] != x.runsAs || b["template"] != x.template || !reflect.DeepEqual(b["code"], files) || !strings.HasPrefix(id, "dep_") ||
			b["deploy"] != "Send its files: redeploy with deployment "+id+" and the folder its code is in, which deploys them." ||
			!reflect.DeepEqual(b["reaches"], x.reaches) || (b["port"] != nil) != x.hasPort || (b["needs"] != nil) != x.needs ||
			x.stateSays != "" && b["state"] != x.stateSays {
			t.Fatalf("%s: %v", b["name"], b)
		}
		want := []any{map[string]any{"name": x.variable, "secret": false, "from": []any{x.from}}}
		if !reflect.DeepEqual(b["variables"], want) {
			t.Fatalf("%s's variables: %v", b["name"], b["variables"])
		}
	}
	if worker["needs"] != "Send its files and it deploys them." {
		t.Fatalf("%v", worker)
	}
	// (never a value: what an agent reads of a variable is its name and what it is made of)
	if containsValue(got) {
		t.Fatalf("a value is on the map: %v", got)
	}
	// named by its id, and by a block of it, it is the same map
	for i, word := range []string{p.ID, "worker"} {
		if isErr, again := s.tool(3+i, "deploy_project_map", map[string]any{"deploy_project": word}); isErr || !reflect.DeepEqual(again, got) {
			t.Fatalf("%s: %v", word, again)
		}
	}
	// on GitHub: one repository, a folder for each block, a push that changes its folder deploying it
	if _, err := c.PutDeployProjectOnGitHub(context.Background(), p.ID, api.DeployGitHubAsk{}); err != nil {
		t.Fatal(err)
	}
	isErr, got = s.tool(5, "deploy_project_map", map[string]any{"deploy_project": "shop"})
	if isErr || !reflect.DeepEqual(got["code"], map[string]any{"kind": "repo", "repo": "acme/shop", "host": "github.com", "branch": "main"}) {
		t.Fatalf("%v", got)
	}
	for _, b := range got["blocks"].([]any) {
		b := b.(map[string]any)
		name := b["name"].(string)
		if !reflect.DeepEqual(b["code"], map[string]any{"kind": "repo", "repo": "acme/shop", "host": "github.com", "branch": "main", "folder": name}) ||
			b["deploy"] != "Push to main of acme/shop: a push that changes "+name+"/ deploys it." {
			t.Fatalf("%v", b)
		}
	}
	// what is asked wrongly is told before anything is called; a project nobody has is none
	isErr, got = s.tool(6, "deploy_project_map", map[string]any{"deploy_project": " "})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(7, "deploy_project_map", map[string]any{"deploy_project": "nobodys"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
}

// Whether anything on the map is a variable's value, as the API says one: a key called value or resolved anywhere in it.
func containsValue(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, inner := range x {
			if k == "value" || k == "resolved" || containsValue(inner) {
				return true
			}
		}
	case []any:
		for _, inner := range x {
			if containsValue(inner) {
				return true
			}
		}
	}
	return false
}
