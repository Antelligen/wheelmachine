package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A deployment's disk, a tool for each thing done with it: asked for as it is deployed, read with how much is on it once it was
// measured, added only where it has none, changed only where it has one, and removed only with its name in confirm, as its
// deployment is deleted only with it; what is asked wrongly is told before anything is called, what the API refuses is said as it
// said it, an agent whose person's rules make it ask first for a change to Production is answered with its request, nothing
// done, and the one tool that did all three is gone.
func TestADeploymentsDiskIsAskedForReadChangedAndRemovedByItsTools(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000,
		"disk": map[string]any{"size_gb": 2}})
	if isErr {
		t.Fatalf("%v", made)
	}
	isErr, got := s.tool(3, "get_deployment", map[string]any{"deployment": "shop"})
	if k, _ := got["disk"].(map[string]any); isErr || k == nil || k["path"] != "/data" || k["size_gb"] != 2.0 {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(4, "get_disk", map[string]any{"deployment": "shop"})
	if isErr || got["object"] != "deploy_disk" || got["path"] != "/data" || got["size_gb"] != 2.0 || got["used_bytes"] != nil || got["full"] != false {
		t.Fatalf("%v", got)
	}
	f.DiskHolds(1_500_000)
	if isErr, got := s.tool(5, "get_disk", map[string]any{"deployment": made["id"]}); isErr || got["used_bytes"] != 1_500_000.0 ||
		got["measured_at"] == nil {
		t.Fatalf("%v", got)
	}
	// one disk a deployment: add_disk is refused where it has one, and says what changes it
	isErr, got = s.tool(6, "add_disk", map[string]any{"deployment": "shop", "size_gb": 3})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeInvalidRequest || !strings.Contains(e["detail"].(string), "change_disk") {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(7, "change_disk", map[string]any{"deployment": "shop", "path": "/var/lib/mysql", "size_gb": 3})
	if isErr || got["path"] != "/var/lib/mysql" || got["size_gb"] != 3.0 || got["used_bytes"] != 1_500_000.0 {
		t.Fatalf("%v", got)
	}

	// what the API refuses, in its words
	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"change_disk", map[string]any{"deployment": "shop", "path": "/etc"}, "a folder of its own"},
		{"change_disk", map[string]any{"deployment": "shop", "size_gb": 11}, "from 1 to 10"},
		{"delete_disk", map[string]any{"deployment": "shop", "confirm": "lab"}, "say the service's name in confirm"},
	} {
		isErr, got := s.tool(10+i, c.tool, c.args)
		if e := toolFailed(t, isErr, got); e["code"] != api.CodeInvalidRequest || !strings.Contains(e["detail"].(string), c.want) {
			t.Fatalf("%s %v: %v", c.tool, c.args, e)
		}
	}
	// what is asked wrongly: told before anything is called
	asked := len(f.Requests())
	for i, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_disk", map[string]any{}},
		{"get_disk", map[string]any{"deployment": "shop", "path": "/data"}},
		{"get_disk", map[string]any{"deployment": "shop", "confirm": "shop"}},
		{"change_disk", map[string]any{"deployment": "shop"}},
		{"change_disk", map[string]any{"deployment": "shop", "confirm": "shop", "size_gb": 2}},
		{"add_disk", map[string]any{"deployment": "shop", "confirm": "shop"}},
		{"delete_disk", map[string]any{"deployment": "shop"}},
		{"delete_disk", map[string]any{"deployment": "shop", "confirm": " "}},
		{"delete_disk", map[string]any{"deployment": "shop", "confirm": "shop", "size_gb": 2}},
		{"change_disk", map[string]any{"deployment": "shop", "action": "set", "size_gb": 2}},
	} {
		isErr, got := s.tool(20+i, c.tool, c.args)
		if e := toolFailed(t, isErr, got); e["code"] != api.CodeInvalidRequest {
			t.Fatalf("%s %v: %v", c.tool, c.args, e)
		}
	}
	if n := len(f.Requests()); n != asked {
		t.Fatalf("%d asked", n-asked)
	}

	// held while the person's rules make an agent ask first: nothing done
	f.HoldDeployCalls(true)
	for i, c := range []struct {
		tool string
		args map[string]any
		what string
	}{
		{"change_disk", map[string]any{"deployment": "shop", "size_gb": 4}, "Add or change the disk of shop"},
		{"delete_disk", map[string]any{"deployment": "shop", "confirm": "shop"}, "Remove the disk of shop, deleting every file on it"},
	} {
		isErr, got := s.tool(40+i, c.tool, c.args)
		if isErr || got["object"] != "request" || got["state"] != "waiting" || got["what"] != c.what || got["note"] != heldNoteOf(f, got["id"].(string)) {
			t.Fatalf("%s %v: %v", c.tool, c.args, got)
		}
	}
	f.HoldDeployCalls(false)
	if isErr, got := s.tool(50, "get_disk", map[string]any{"deployment": "shop"}); isErr || got["size_gb"] != 3.0 {
		t.Fatalf("nothing done while it waited: %v", got)
	}

	// removed with its name, every file on it with it
	isErr, got = s.tool(51, "delete_disk", map[string]any{"deployment": "shop", "confirm": "shop"})
	if isErr || got["deployment"] != made["id"] || got["removed"] != true {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(52, "get_disk", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || e["detail"] != "It has no disk." {
		t.Fatalf("%v", e)
	}
	// with none, change_disk says so as the API does, and add_disk adds one
	isErr, got = s.tool(53, "change_disk", map[string]any{"deployment": "shop", "size_gb": 4})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || e["detail"] != "It has no disk." {
		t.Fatalf("%v", e)
	}
	if isErr, got := s.tool(54, "add_disk", map[string]any{"deployment": "shop"}); isErr || got["path"] != "/data" || got["size_gb"] != 5.0 {
		t.Fatalf("%v", got)
	}

	// a deployment with one again: deleted only with its name
	isErr, got = s.tool(55, "delete_deployment", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != api.CodeInvalidRequest || !strings.Contains(e["detail"].(string), "say its name in confirm") {
		t.Fatalf("%v", e)
	}
	if isErr, got := s.tool(56, "delete_deployment", map[string]any{"deployment": "shop", "confirm": "shop"}); isErr {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(57, "get_deployment", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if got := s.request(58, "tools/call", map[string]any{"name": "deployment_disk", "arguments": map[string]any{"deployment": "shop"}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: deployment_disk" {
		t.Fatalf("the tool that did all three is gone: %v", got)
	}
}
