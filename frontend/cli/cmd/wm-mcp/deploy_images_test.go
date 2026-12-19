package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// deploy_app deploys an image ready in a registry by its name, reading no files: its own command on the port it says, unless
// start and port say; a private one with a name and a secret, by the secret's name. Code with a Dockerfile, as detect says, is
// built from it, or from the one dockerfile names.
func TestDeployAppDeploysAnImageOrCodeItsDockerfileBuilds(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "deploy_app", map[string]any{"image": "ghcr.io/acme/web:1.4", "wait_s": 0})
	if isErr || got["name"] != "web" {
		t.Fatalf("%v", got)
	}
	if a := f.DeployAsked()[0]; a.Source != (api.DeploySourceCreate{Image: "ghcr.io/acme/web:1.4"}) || a.Build != "" || a.Start != "" || a.Port != 0 ||
		a.Dockerfile != "" {
		t.Fatalf("%+v", a)
	}
	if _, read := f.Last(http.MethodPost, "/v1/deployments/detect"); read {
		t.Fatal("files were read for an image")
	}
	isErr, got = s.tool(3, "deploy_app", map[string]any{"image": "acme/web:2"})
	if e := toolFailed(t, isErr, got); !strings.Contains(e["detail"].(string), "web is there already") {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(4, "deploy_app", map[string]any{"image": "registry.example.com/team/api:3", "name": "api", "username": "acme",
		"password_secret": "REGISTRY_TOKEN", "port": 9000, "wait_s": 0})
	if isErr {
		t.Fatalf("%v", got)
	}
	if a := f.DeployAsked()[1]; a.Source.Username != "acme" || a.Source.PasswordSecret != "REGISTRY_TOKEN" || a.Port != 9000 {
		t.Fatalf("%+v", a)
	}
	f.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Dockerfile: api.Ptr("Dockerfile")}
	if isErr, got := s.tool(5, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "wait_s": 0}); isErr {
		t.Fatalf("%v", got)
	}
	if a := f.DeployAsked()[2]; a.Dockerfile != "Dockerfile" || a.Build != "" || a.Start != "" || a.Port != 0 {
		t.Fatalf("%+v", a)
	}
	if isErr, got := s.tool(6, "deploy_app", map[string]any{"url": "https://github.com/acme/tool", "dockerfile": "", "wait_s": 0}); isErr {
		t.Fatalf("%v", got)
	}
	if a := f.DeployAsked()[3]; a.Dockerfile != "Dockerfile" {
		t.Fatalf("%+v", a)
	}
	id := 6
	for _, args := range []map[string]any{
		{"image": "acme/web", "repo": "a/b"},
		{"image": "acme/web", "template": "nextjs"},
		{"image": "acme/web", "build": "make"},
		{"image": "acme/web", "dockerfile": "Dockerfile"},
		{"image": "acme/web", "branch": "main"},
		{"image": "acme/web", "username": "acme"},
		{"image": "acme/web", "password_secret": "REGISTRY_TOKEN"},
		{"image": "acme/web", "username": "acme", "password_secret": "not a name"},
		{"url": "https://x/y", "username": "acme", "password_secret": "REGISTRY_TOKEN"},
		{"url": "https://x/y", "dockerfile": "Dockerfile", "build": "make"},
	} {
		id++
		isErr, got := s.tool(id, "deploy_app", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if len(f.DeployAsked()) != 4 {
		t.Fatalf("%+v", f.DeployAsked())
	}
}

// Now that images are open, deploy_app says plainly what an image, its registry's sign-in and a Dockerfile do, and that code with
// a Dockerfile in its top folder is built from it unless build or start is given - with no word left of their opening later
// (RELEASING.md, the day images open).
func TestDeployAppSaysWhatImagesAndDockerfilesDo(t *testing.T) {
	var app *tool
	for _, x := range deployTools() {
		if x.Name == "deploy_app" {
			app = &x
		}
	}
	if app == nil {
		t.Fatal("no deploy_app")
	}
	if !strings.Contains(app.Description, "Code with a Dockerfile in its top folder is built from it where reach is everything, unless build or "+
		"start is given: then it is built as code. An image, or code built from its Dockerfile, runs its image's own command") {
		t.Errorf("deploy_app: %s", app.Description)
	}
	if said := strings.ToLower(app.Description + string(app.InputSchema)); strings.Contains(said, "open later") || strings.Contains(said, "opens later") {
		t.Errorf("deploy_app still says images open later: %s %s", app.Description, app.InputSchema)
	}
	var schema struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(app.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for name, says := range map[string]string{
		"image":           "An image ready in a registry, in place of repo, url, folder or template",
		"username":        "With image and password_secret, for a private image: the name its registry is signed in to with.",
		"password_secret": "With image and username, for a private image: the secret, by its name",
		"dockerfile":      "With repo, url, folder or files: build it from the Dockerfile at this path in its code",
	} {
		if said := schema.Properties[name].Description; !strings.HasPrefix(said, says) {
			t.Errorf("%s: %s", name, said)
		}
	}
	if said := schema.Properties["start"].Description; !strings.Contains(said, "/bin/sh") {
		t.Errorf("start, of an image: %s", said)
	}
}

// Code with a Dockerfile in its top folder beside code of its own - a package.json, say - is built from its Dockerfile by deploy_app
// and deploy_service, as detect says, and runs its image's own command; port alone says nothing of how it builds. Given its build
// or its start, detect is asked as code (as_code), and it is built and started as code, what is not given as its files say.
func TestAnAgentsDockerfileBesideCodeIsUsedUnlessItsBuildOrStartIsGiven(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	f.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "bun", Dockerfile: api.Ptr("Dockerfile"),
		Note: api.Ptr("Built from its Dockerfile. To build it as code instead, say how it builds or starts.")}
	f.Deploy.GuessAsCode = &api.DeployGuess{Object: "deploy_guess", Runtime: "bun", Build: "bun install --frozen-lockfile", Start: "bun run start", Port: 3000}
	detected := func(what string, asCode bool) {
		t.Helper()
		seen, ok := f.Last(http.MethodPost, "/v1/deployments/detect")
		if !ok || strings.Contains(string(seen.Body), `"as_code"`) != asCode || asCode && !strings.Contains(string(seen.Body), `"as_code":true`) {
			t.Fatalf("%s: detect %v %s", what, ok, seen.Body)
		}
	}
	const board = "https://github.com/acme/board"
	for i, x := range []struct {
		args   map[string]any
		asCode bool
		want   api.DeploymentCreate
	}{
		{map[string]any{"url": board}, false, api.DeploymentCreate{Dockerfile: "Dockerfile"}},
		{map[string]any{"url": board, "name": "board-port", "port": 9000}, false, api.DeploymentCreate{Dockerfile: "Dockerfile", Port: 9000}},
		{map[string]any{"url": board, "name": "board-start", "start": "bun run server.ts"}, true,
			api.DeploymentCreate{Build: "bun install --frozen-lockfile", Start: "bun run server.ts", Port: 3000}},
		{map[string]any{"url": board, "name": "board-build", "build": "bun install"}, true, api.DeploymentCreate{Build: "bun install", Start: "bun run start", Port: 3000}},
	} {
		x.args["wait_s"] = 0
		if isErr, got := s.tool(2+i, "deploy_app", x.args); isErr {
			t.Fatalf("%v: %v", x.args, got)
		}
		detected(fmt.Sprint(x.args), x.asCode)
		if a := f.DeployAsked()[i]; a.Dockerfile != x.want.Dockerfile || a.Build != x.want.Build || a.Start != x.want.Start || a.Port != x.want.Port {
			t.Errorf("%v: %+v, want %+v", x.args, a, x.want)
		}
	}
	// and deploy_service, as deploy_app
	project := emptyProject(t, f, "stack")
	added := func(id int, args map[string]any, asCode bool, has, hasNot []string) {
		t.Helper()
		args["deploy_project"], args["wait_s"] = "stack", 0
		if isErr, got := s.tool(id, "deploy_service", args); isErr {
			t.Fatalf("%v: %v", args, got)
		}
		detected(fmt.Sprint(args), asCode)
		seen, ok := f.Last(http.MethodPost, "/v1/deploy/projects/"+project+"/services")
		for _, said := range has {
			if !ok || !strings.Contains(string(seen.Body), said) {
				t.Errorf("%v: %v %s", args, ok, seen.Body)
			}
		}
		for _, said := range hasNot {
			if strings.Contains(string(seen.Body), said) {
				t.Errorf("%v: %s", args, seen.Body)
			}
		}
	}
	added(10, map[string]any{"url": board, "name": "web"}, false, []string{`"dockerfile":"Dockerfile"`}, []string{`"build"`, `"start"`, `"port"`})
	added(11, map[string]any{"url": board, "name": "web-start", "start": "bun run server.ts"}, true,
		[]string{`"build":"bun install --frozen-lockfile"`, `"start":"bun run server.ts"`, `"port":3000`}, []string{`"dockerfile"`})
}
