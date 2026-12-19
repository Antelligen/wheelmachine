package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// push_image pushes a deployment's live version to a registry as an image, signed in with the name and the secret it is given, and
// answers once it has been pushed - with what the registry keeps it as, and for code the base it was put on - or as it stands after
// wait_s; with no to, its newest push. One at a time, in the API's words; a failure is told in the API's words too; what is asked
// wrongly is told before anything is called.
func TestPushImagePushesAVersionAndSaysWhatTheRegistryKeepsItAs(t *testing.T) {
	deployOpenHere(t)
	was := pushImageEvery
	pushImageEvery = time.Millisecond
	t.Cleanup(func() { pushImageEvery = was })
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr || made["state"] != api.DeployLive {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	live := made["run"].(map[string]any)["id"]
	isErr, got := s.tool(3, "push_image", map[string]any{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "username": "acme",
		"password_secret": "GHCR_TOKEN"})
	if isErr || got["object"] != "deploy_image" || got["state"] != api.ImagePushed || got["to"] != "ghcr.io/acme/shop:1" || got["run"] != live ||
		!strings.HasPrefix(got["digest"].(string), "sha256:") || got["base"] != "node:22-trixie-slim" || got["failure"] != nil {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments/"+id+"/image"); !ok ||
		string(seen.Body) != `{"to":"ghcr.io/acme/shop:1","username":"acme","password_secret":"GHCR_TOKEN"}` {
		t.Fatalf("the call: %v %s", ok, seen.Body)
	}
	// not waited for: answered as begun; another while it goes, refused as the API refuses it; and then, with no to, as it ended
	isErr, got = s.tool(4, "push_image", map[string]any{"deployment": id, "to": "acme/shop", "wait_s": 0})
	if isErr || got["state"] != api.ImagePushing || got["to"] != "docker.io/acme/shop:latest" || got["ended_at"] != nil {
		t.Fatalf("%v", got)
	}
	pushing := got["id"]
	isErr, got = s.tool(5, "push_image", map[string]any{"deployment": id, "to": "acme/shop:2"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "a push of it is under way: wait for it to end" {
		t.Fatalf("%v", e)
	}
	if isErr, got := s.tool(6, "push_image", map[string]any{"deployment": "shop"}); isErr || got["id"] != pushing || got["state"] != api.ImagePushed {
		t.Fatalf("%v", got)
	}
	// one that fails says why, in the API's words
	f.Deploy.PushFails = "The registry refused the name and token it was given. Check them, then push again."
	isErr, got = s.tool(7, "push_image", map[string]any{"deployment": "shop", "to": "ghcr.io/acme/shop:3"})
	if isErr || got["state"] != api.ImageFailed || got["failure"] != f.Deploy.PushFails || got["digest"] != nil {
		t.Fatalf("%v", got)
	}
	if asked := f.DeployPushes(); len(asked) != 3 || asked[1].To != "acme/shop" || asked[1].Username != "" {
		t.Fatalf("pushed %+v", asked)
	}
	for i, args := range []map[string]any{
		{},
		{"deployment": " ", "to": "ghcr.io/acme/shop:1"},
		{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "username": "acme"},
		{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "password_secret": "GHCR_TOKEN"},
		{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "username": "acme", "password_secret": "ghp_not-a-name"},
		{"deployment": "shop", "run": "dpr_1"},
		{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "wait_s": 601},
		{"deployment": "shop", "to": "ghcr.io/acme/shop:1", "tag": "1"},
	} {
		isErr, got := s.tool(10+i, "push_image", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if asked := f.DeployPushes(); len(asked) != 3 {
		t.Fatalf("something wrongly asked was pushed: %+v", asked)
	}
	isErr, got = s.tool(20, "push_image", map[string]any{"deployment": "nothing", "to": "ghcr.io/acme/shop:1"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
}

// One never pushed has no newest push, and one with no version live has nothing to push: each said in the API's words, never as a
// machine.
func TestPushImageOfOneNeverPushedOrNeverLiveSaysSo(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.Fails = "The build failed (exit 1)."
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr || made["state"] != api.DeployFailed {
		t.Fatalf("%v", made)
	}
	isErr, got := s.tool(3, "push_image", map[string]any{"deployment": "shop"})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || !strings.HasPrefix(e["detail"].(string), "it has not been pushed as an image") {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(4, "push_image", map[string]any{"deployment": "shop", "to": "ghcr.io/acme/shop:1"})
	if e := toolFailed(t, isErr, got); e["code"] != "conflict" || e["detail"] != "it has no version live to push: deploy it first" ||
		strings.Contains(e["detail"].(string), "machine") {
		t.Fatalf("%v", e)
	}
}
