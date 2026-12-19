package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent's deploy_app for one run from an image: an image, or code built from its Dockerfile, reaches everything for now -
// narrowed, refused before anything is asked, in the API's words; at everything, deployed as before. Code read to reach less is
// read as code: detect is asked with what it is to reach, and what it reads is deployed.
func TestAnAgentsImageReachesEverythingForNow(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	const words = "A service run from an image reaches everything for now: what it can reach can be narrowed for code."
	id := 1
	for _, args := range []map[string]any{
		{"image": "ghcr.io/acme/web:1.4", "reach": map[string]any{"to": "nothing"}},
		{"image": "ghcr.io/acme/web:1.4", "reach": map[string]any{"to": "names", "names": []string{"api.example.com"}}},
		{"url": "https://github.com/acme/tool", "dockerfile": "Dockerfile", "reach": map[string]any{"to": "nothing"}},
		{"url": "https://github.com/acme/tool", "dockerfile": "", "reach": map[string]any{"to": "names", "names": []string{"api.example.com"}}},
	} {
		id++
		isErr, got := s.tool(id, "deploy_app", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != words {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if asked := f.DeployAsked(); len(asked) != 0 {
		t.Fatalf("refused, yet asked: %+v", asked)
	}
	if isErr, got := s.tool(10, "deploy_app", map[string]any{"image": "ghcr.io/acme/web:1.4", "reach": map[string]any{"to": "everything"}, "wait_s": 0}); isErr {
		t.Fatalf("%v", got)
	}
	// code whose only build file is a Dockerfile, to reach less: read as code - detect asked with what it is to reach
	f.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Start: "node server.js", Port: 5000,
		Note: api.Ptr("A Dockerfile is run only for a service that reaches everything: say how the app builds and starts without it.")}
	isErr, got := s.tool(11, "deploy_app", map[string]any{"url": "https://github.com/acme/tool", "reach": map[string]any{"to": "nothing"}, "wait_s": 0})
	if isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments/detect"); !ok || !strings.Contains(string(seen.Body), `"reach":{"to":"nothing"}`) {
		t.Fatalf("detect: %v %s", ok, seen.Body)
	}
	if a := f.DeployAsked(); len(a) != 2 || a[1].Dockerfile != "" || a[1].Start != "node server.js" || a[1].Port != 5000 || a[1].Reach == nil ||
		a[1].Reach.To != api.DeployReachNothing {
		t.Fatalf("%+v", a)
	}
	// and deploy_service, as deploy_app
	project := emptyProject(t, f, "stack")
	isErr, got = s.tool(12, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/queue",
		"reach": map[string]any{"to": "names", "names": []string{"api.example.com"}}, "wait_s": 0})
	if isErr {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deployments/detect"); !ok || !strings.Contains(string(seen.Body), `"reach":{"to":"names","names":["api.example.com"]}`) {
		t.Fatalf("detect: %v %s", ok, seen.Body)
	}
	if seen, ok := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/services"); !ok || !strings.Contains(string(seen.Body), `"start":"node server.js"`) ||
		strings.Contains(string(seen.Body), `"dockerfile"`) {
		t.Fatalf("%v %s", ok, seen.Body)
	}
}
