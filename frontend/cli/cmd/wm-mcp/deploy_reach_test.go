package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent's deploy_app says what the deployment can reach of the internet, sent as the API takes it; what cannot be asked is
// refused before anything is asked.
func TestAnAgentsDeploymentReachesWhatItSays(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "npm start", "port": 3000,
		"reach": map[string]any{"to": "names", "names": []string{"api.stripe.com"}}, "wait_s": 0})
	if r, _ := got["reach"].(map[string]any); isErr || r == nil || r["to"] != "names" {
		t.Fatalf("%v", got)
	}
	if a := f.DeployAsked(); len(a) != 1 || a[0].Reach == nil || a[0].Reach.To != "names" || !slices.Equal(a[0].Reach.Names, []string{"api.stripe.com"}) {
		t.Fatalf("%+v", a)
	}
	// (in the API's own words)
	for i, x := range []struct {
		reach map[string]any
		words string
	}{
		{map[string]any{"to": "some"}, "reach.to is everything, names or nothing"},
		{map[string]any{"to": "nothing", "names": []string{"example.com"}}, "reach.names is only for names: leave it out for everything and nothing"},
		{map[string]any{"to": "names"}, "Only these names needs at least one name."},
	} {
		isErr, got := s.tool(3+i, "deploy_app", map[string]any{"url": "https://github.com/acme/other", "start": "npm start", "port": 3000, "reach": x.reach})
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != x.words {
			t.Fatalf("%v: %v", x.reach, e)
		}
	}
	if len(f.DeployAsked()) != 1 {
		t.Fatalf("%+v", f.DeployAsked())
	}
}

// An agent's deploy_service says what the service can reach, as deploy_app does: sent as the API takes it, for a worker deployed
// at once into an empty project and for a job that waits for Deploy beside it, each kept with its own; what cannot be asked is
// refused before anything is asked.
func TestAnAgentsServiceReachesWhatItSays(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	project := emptyProject(t, f, "stack")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	path := "/v1/deploy/projects/" + project + "/services"
	for i, x := range []struct {
		args map[string]any
		sent string
		to   string
	}{
		{map[string]any{"url": "https://github.com/acme/queue", "kind": "worker", "start": "python3 worker.py",
			"reach": map[string]any{"to": "names", "names": []string{"api.stripe.com"}}}, `"reach":{"to":"names","names":["api.stripe.com"]}`, "names"},
		{map[string]any{"url": "https://github.com/acme/report", "kind": "job", "start": "python3 report.py", "reach": map[string]any{"to": "nothing"}},
			`"reach":{"to":"nothing"}`, "nothing"},
	} {
		x.args["deploy_project"] = "stack"
		isErr, got := s.tool(2+i, "deploy_service", x.args)
		if r, _ := got["reach"].(map[string]any); isErr || r == nil || r["to"] != x.to {
			t.Fatalf("%v", got)
		}
		if seen, ok := f.Last(http.MethodPost, path); !ok || !strings.Contains(string(seen.Body), x.sent) {
			t.Fatalf("%v %s", ok, seen.Body)
		}
	}
	// (in the API's own words)
	for i, x := range []struct {
		reach map[string]any
		words string
	}{
		{map[string]any{"to": "some"}, "reach.to is everything, names or nothing"},
		{map[string]any{"to": "nothing", "names": []string{"example.com"}}, "reach.names is only for names: leave it out for everything and nothing"},
		{map[string]any{"to": "names"}, "Only these names needs at least one name."},
	} {
		isErr, got := s.tool(5+i, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/other", "kind": "worker",
			"start": "x", "reach": x.reach})
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != x.words {
			t.Fatalf("%v: %v", x.reach, e)
		}
	}
	if len(f.DeployAdded()) != 2 {
		t.Fatalf("%+v", f.DeployAdded())
	}
}
