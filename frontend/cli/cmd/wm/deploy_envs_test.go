package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy env new staging copies a project's Production into an environment of its own - each service of it deployed at once
// from what is live there and followed until it is live - at an address of its own; wm deployments envs lists it, shows it and
// deletes it whole, asking first. What the API refuses is said in its words, and Production goes only with its project.
func TestAnEnvironmentIsCopiedFromProductionListedShownAndDeletedWhole(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	// with no project, or nothing live to copy, said before or as the API says it
	if r := h.wm("", "deploy", "env", "new", "staging").must(t, 1); !strings.Contains(r.stderr, "you have no deploy project yet") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "projects", "new", "blog").must(t, 0)
	if r := h.wm("", "deploy", "env", "new", "staging").must(t, 1); !strings.Contains(r.stderr, "Production has no services yet: add one, then copy it.") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "projects", "rm", "--yes", "blog").must(t, 0)

	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	var shop api.Deployment
	if err := json.Unmarshal([]byte(h.wm("", "deployments", "get", "shop", "--json").must(t, 0).stdout), &shop); err != nil || shop.DeployProject == nil {
		t.Fatalf("%+v %v", shop, err)
	}
	project := *shop.DeployProject
	r := h.wm("", "deploy", "env", "new", "staging").must(t, 0)
	if !strings.Contains(r.stderr, "Made staging: den_") || !strings.Contains(r.stderr, "shop: Starting...") ||
		!strings.Contains(r.stdout, "https://staging-shop.run.wheelmachine.ai") || !strings.Contains(r.stdout, "copy") ||
		machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("stdout:\n%s\nstderr:\n%s", r.stdout, r.stderr)
	}
	seen, ok := h.api.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/environments")
	if !ok || strings.TrimSpace(string(seen.Body)) != `{"name":"staging"}` || seen.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("asked: %v %s", ok, seen.Body)
	}
	// its service is a copy, live at the copy's address; Production's is as it was
	var envs []api.DeployEnvironment
	if err := json.Unmarshal([]byte(h.wm("", "deployments", "envs", "ls", "shop", "--json").must(t, 0).stdout), &envs); err != nil || len(envs) != 2 ||
		envs[0].Kind != "production" || envs[1].Name != "staging" || envs[1].Kind != "copy" || envs[1].From == nil || *envs[1].From != envs[0].ID ||
		len(envs[1].Services) != 1 || len(envs[0].Services) != 1 || envs[0].Services[0] != shop.ID {
		t.Fatalf("%+v %v", envs, err)
	}
	var copied api.Deployment
	if err := json.Unmarshal([]byte(h.wm("", "deployments", "get", envs[1].Services[0], "--json").must(t, 0).stdout), &copied); err != nil ||
		copied.Kind != "copy" || copied.State != api.DeployLive || copied.URL == nil || *copied.URL != "https://staging-shop.run.wheelmachine.ai" {
		t.Fatalf("%+v %v", copied, err)
	}
	if out := lines(h.wm("", "deployments", "envs", "ls").must(t, 0).stdout); len(out) != 3 || !strings.Contains(out[1], "production") ||
		!strings.Contains(out[2], "staging") || !strings.Contains(out[2], "https://staging-shop.run.wheelmachine.ai") {
		t.Fatalf("%q", out)
	}
	if r := h.wm("", "deployments", "envs", "get", "staging").must(t, 0); !strings.Contains(r.stdout, envs[1].ID) || !strings.Contains(r.stdout, envs[0].ID) ||
		!strings.Contains(r.stdout, copied.ID) {
		t.Fatalf("%s", r.stdout)
	}
	// a copy of the copy, by its name, with no waiting
	if r := h.wm("", "deploy", "env", "new", "qa", "--from", "staging", "--no-wait", "-q").must(t, 0); !strings.HasPrefix(strings.TrimSpace(r.stdout), "den_") {
		t.Fatalf("%q", r.stdout)
	}
	seen, _ = h.api.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/environments")
	if strings.TrimSpace(string(seen.Body)) != `{"name":"qa","from":"`+envs[1].ID+`"}` {
		t.Fatalf("asked: %s", seen.Body)
	}
	// what the API refuses, in its words
	for asked, words := range map[string]string{"staging": "This project has an environment called staging already.",
		"pr-7": "Names such as pr-7 are for pull requests' previews: give it another.", "Staging!": "Name it: small letters"} {
		if r := h.wm("", "deploy", "env", "new", asked).must(t, 1); !strings.Contains(r.stderr, words) {
			t.Fatalf("%s: %s", asked, r.stderr)
		}
	}
	if r := h.wm("", "deployments", "envs", "rm", "--yes", "production").must(t, 1); !strings.Contains(r.stderr, "Production can't be deleted: delete the project instead.") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "envs", "get", "nope").must(t, 1); !strings.Contains(r.stderr, `no environment has the id or name "nope"`) {
		t.Fatalf("%s", r.stderr)
	}
	// deleted, with its service, only once it is said to be
	h.wm("no\n", "deployments", "envs", "rm", "staging").must(t, 2)
	if r := h.wm("", "deploy", "env", "rm", "-y", "staging").must(t, 0); strings.TrimSpace(r.stdout) != envs[1].ID {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodDelete, "/v1/deploy/projects/"+project+"/environments/"+envs[1].ID); !ok {
		t.Fatal("not asked to delete it")
	}
	if r := h.wm("", "deployments", "get", copied.ID).must(t, 1); !strings.Contains(r.stderr, "no such deployment") {
		t.Fatalf("its service stays: %s", r.stderr)
	}
	if got := lines(h.wm("", "deployments", "envs", "ls", "-q").must(t, 0).stdout); len(got) != 2 || got[0] != envs[0].ID {
		t.Fatalf("%q", got)
	}
	// with more than one project, it asks which
	h.wm("", "deploy", "https://github.com/acme/api", "--name", "api").must(t, 0)
	if r := h.wm("", "deployments", "envs", "ls").must(t, 2); !strings.Contains(r.stderr, "you have several deploy projects") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "envs", "ls", "api").must(t, 0)
}
