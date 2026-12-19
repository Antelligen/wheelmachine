package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy --image deploys an image ready in a registry: nothing is read of any files, and it runs its own command on the port
// it says unless told otherwise. A private one signs in with a name and a secret, by the secret's name. What an image cannot
// take is refused before anything is made.
func TestAnImageIsDeployedByItsName(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", "--image", "ghcr.io/acme/web:1.4").must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 1 || asked[0].Source != (api.DeploySourceCreate{Image: "ghcr.io/acme/web:1.4"}) || asked[0].Name != "" ||
		asked[0].Build != "" || asked[0].Start != "" || asked[0].Port != 0 || asked[0].Dockerfile != "" || asked[0].Template != "" {
		t.Fatalf("%+v", asked)
	}
	if _, read := h.api.Last(http.MethodPost, "/v1/deployments/detect"); read {
		t.Fatal("files were read for an image")
	}
	for _, want := range []string{"Made web", "its own command", "live"} {
		if !strings.Contains(r.stdout+r.stderr, want) {
			t.Fatalf("no %q in %s%s", want, r.stdout, r.stderr)
		}
	}
	if machineWord.MatchString(r.stdout + r.stderr) {
		t.Fatalf("a deployment is said to be a machine: %s%s", r.stdout, r.stderr)
	}
	// its name taken already - its image's last part - refused before anything is made
	if r := h.wm("", "deploy", "--image", "docker.io/acme/web:2").must(t, 2); !strings.Contains(r.stderr, "web") || !strings.Contains(r.stderr, "--name") {
		t.Fatalf("%s", r.stderr)
	}
	digest := "registry.example.com:5000/team/api@sha256:" + strings.Repeat("a", 64)
	h.wm("", "deploy", "--image", digest, "--name", "api", "--username", "acme", "--password-secret", "REGISTRY_TOKEN",
		"--start", "serve --fast", "--port", "9000", "--secret", "A").must(t, 0)
	if a := h.api.DeployAsked()[1]; a.Source != (api.DeploySourceCreate{Image: digest, Username: "acme", PasswordSecret: "REGISTRY_TOKEN"}) ||
		a.Name != "api" || a.Start != "serve --fast" || a.Port != 9000 || len(a.Secrets) != 1 {
		t.Fatalf("%+v", a)
	}
	for _, args := range [][]string{
		{"deploy", "--image", "acme/web", "acme/shop"},
		{"deploy", "--image", "acme/web", "."},
		{"deploy", "--image", "acme/web", "--template", "nextjs"},
		{"deploy", "--image", "acme/web", "--build", "make"},
		{"deploy", "--image", "acme/web", "--dockerfile", "Dockerfile"},
		{"deploy", "--image", "acme/web", "--branch", "main"},
		{"deploy", "--image", "acme/web", "--connection", "code_a"},
		{"deploy", "--image", "acme/web", "--previews"},
		{"deploy", "--image", "acme/web", "--dry-run"},
		{"deploy", "--image", "acme/web", "--username", "acme"},
		{"deploy", "--image", "acme/web", "--password-secret", "REGISTRY_TOKEN"},
		{"deploy", "--image", "acme/web", "--username", "acme", "--password-secret", "the token itself"},
		{"deploy", "https://github.com/acme/shop", "--username", "acme", "--password-secret", "REGISTRY_TOKEN"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if len(h.api.DeployAsked()) != 2 {
		t.Fatalf("%+v", h.api.DeployAsked())
	}
}

// Code with a Dockerfile is built from it: one in its top folder (detect says so), or the one --dockerfile names. It runs with its
// image's own command on the port its image says, unless told otherwise; told how it builds, it is built so, and never from its
// Dockerfile.
func TestCodeWithADockerfileIsBuiltFromIt(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Dockerfile: api.Ptr("Dockerfile"),
		Note: api.Ptr("Built from its Dockerfile, and run with its own command on the port it says.")}
	r := h.wm("", "deploy", "https://github.com/acme/shop").must(t, 0)
	if a := h.api.DeployAsked()[0]; a.Source.URL != "https://github.com/acme/shop" || a.Dockerfile != "Dockerfile" || a.Build != "" || a.Start != "" ||
		a.Port != 0 {
		t.Fatalf("%+v", a)
	}
	if !strings.Contains(r.stdout+r.stderr, "Built from its Dockerfile") || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	h.wm("", "deploy", "https://github.com/acme/api", "--dockerfile", "docker/api.Dockerfile", "--port", "9000").must(t, 0)
	if a := h.api.DeployAsked()[1]; a.Dockerfile != "docker/api.Dockerfile" || a.Build != "" || a.Start != "" || a.Port != 9000 {
		t.Fatalf("%+v", a)
	}
	h.wm("", "deploy", "https://github.com/acme/tool", "--build", "make", "--start", "./tool", "--port", "8080").must(t, 0)
	if a := h.api.DeployAsked()[2]; a.Dockerfile != "" || a.Build != "make" || a.Start != "./tool" || a.Port != 8080 {
		t.Fatalf("%+v", a)
	}
	for _, args := range [][]string{
		{"deploy", "https://github.com/acme/x", "--dockerfile", "Dockerfile", "--build", "make"},
		{"deploy", "--template", "nextjs", "--dockerfile", "Dockerfile"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if len(h.api.DeployAsked()) != 3 {
		t.Fatalf("%+v", h.api.DeployAsked())
	}
}

// Code with a Dockerfile in its top folder beside code of its own - a package.json, say - is built from its Dockerfile, which
// detect says, and run with its own command; --port alone says nothing of how it builds. With --build or --start said, detect is
// asked as code (as_code), and it is built and started as code, what is not said as its files say - never from its Dockerfile.
func TestADockerfileBesideCodeIsUsedUnlessHowItBuildsOrStartsIsSaid(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	const first = "Built from its Dockerfile. To build it as code instead, say how it builds or starts."
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "node", Dockerfile: api.Ptr("Dockerfile"), Note: api.Ptr(first)}
	h.api.Deploy.GuessAsCode = &api.DeployGuess{Object: "deploy_guess", Runtime: "node", Build: "bun install --frozen-lockfile",
		Start: "bun run start", Port: 3000}
	detected := func(asCode bool) {
		t.Helper()
		seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/detect")
		if !ok || strings.Contains(string(seen.Body), `"as_code"`) != asCode || asCode && !strings.Contains(string(seen.Body), `"as_code":true`) {
			t.Fatalf("detect, as code %v: %v %s", asCode, ok, seen.Body)
		}
	}
	r := h.wm("", "deploy", "https://github.com/acme/board").must(t, 0)
	detected(false)
	if !strings.Contains(r.stdout+r.stderr, first) || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	h.wm("", "deploy", "https://github.com/acme/board", "--name", "board-port", "--port", "9000").must(t, 0)
	detected(false)
	h.wm("", "deploy", "https://github.com/acme/board", "--name", "board-start", "--start", "bun run server.ts").must(t, 0)
	detected(true)
	h.wm("", "deploy", "https://github.com/acme/board", "--name", "board-build", "--build", "bun install").must(t, 0)
	detected(true)
	asked := h.api.DeployAsked()
	if len(asked) != 4 {
		t.Fatalf("%+v", asked)
	}
	for i, want := range []api.DeploymentCreate{
		{Dockerfile: "Dockerfile"},
		{Dockerfile: "Dockerfile", Port: 9000},
		{Build: "bun install --frozen-lockfile", Start: "bun run server.ts", Port: 3000},
		{Build: "bun install", Start: "bun run start", Port: 3000},
	} {
		if a := asked[i]; a.Dockerfile != want.Dockerfile || a.Build != want.Build || a.Start != want.Start || a.Port != want.Port {
			t.Errorf("%d: %+v, want %+v", i, a, want)
		}
	}
}

// A deployment of an image says its image, and the image live now; a run says the step that pulls it.
func TestAnImagesDeploymentSaysItsImage(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "--image", "acme/web:1.4", "--no-wait").must(t, 0)
	r := h.wm("", "deployments", "get", "web").must(t, 0)
	if !strings.Contains(r.stdout, "acme/web:1.4") || machineWord.MatchString(r.stdout) {
		t.Fatalf("%s", r.stdout)
	}
	if deploySteps["pull"] == "" {
		t.Fatal("the step that pulls an image has no words")
	}
}

// wm deploy --into adds an image, or code built from its Dockerfile, to a project as a service of it, as wm deploy deploys one
// alone: the image by its name - a private one signed in to with a secret's name - and code with a Dockerfile built from it,
// the one in its top folder that detect finds, or the one --dockerfile names.
func TestAnImageAndADockerfileAreAddedToAProject(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	r := h.wm("", "deploy", "--image", "ghcr.io/acme/web:1.4", "--into", "stack").must(t, 0)
	if !strings.Contains(r.stderr, "Added web to stack: "+addedID(t, r)) || !strings.Contains(r.stdout+r.stderr, "its own command") ||
		machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	h.wm("", "deploy", "--image", "registry.example.com/team/api:3", "--into", "stack", "--username", "acme", "--password-secret",
		"REGISTRY_TOKEN", "--port", "9000").must(t, 0)
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Dockerfile: api.Ptr("Dockerfile")}
	h.wm("", "deploy", "https://github.com/acme/tool", "--into", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/admin", "--into", "stack", "--dockerfile", "docker/admin.Dockerfile", "--port", "8080").must(t, 0)
	added := h.api.DeployAdded()
	said := func(i int) string {
		raw, _ := json.Marshal(added[i])
		return string(raw)
	}
	if len(added) != 4 || added[0].Source != (api.DeploySourceCreate{Image: "ghcr.io/acme/web:1.4"}) || added[0].Start != "" || added[0].Port != 0 ||
		added[1].Source != (api.DeploySourceCreate{Image: "registry.example.com/team/api:3", Username: "acme", PasswordSecret: "REGISTRY_TOKEN"}) ||
		added[1].Port != 9000 || !strings.Contains(said(2), `"dockerfile":"Dockerfile"`) || added[2].Build != "" || added[2].Start != "" ||
		!strings.Contains(said(3), `"dockerfile":"docker/admin.Dockerfile"`) || added[3].Port != 8080 {
		t.Fatalf("%+v", added)
	}
	// (one an image cannot be: refused before anything is added)
	h.wm("", "deploy", "--image", "acme/web", "--into", "stack", "--root", "apps/web").must(t, 2)
	if len(h.api.DeployAdded()) != 4 {
		t.Fatalf("%+v", h.api.DeployAdded())
	}
}

// wm deploy's help says --image, its registry's sign-in and --dockerfile as they work now, and that code with a Dockerfile is
// built from it: nothing of them opens later.
func TestDeploysHelpSaysAnImageAndADockerfileAreThere(t *testing.T) {
	h := newHarness(t)
	help := h.wm("", "deploy", "-h").must(t, 0).stdout
	for _, flag := range []string{"--image", "--username", "--password-secret", "--dockerfile"} {
		at := strings.Index(help, "  "+flag+" ")
		if at < 0 {
			t.Fatalf("no %s in %s", flag, help)
		}
		said, _, _ := strings.Cut(help[at:], "\n")
		if strings.Contains(said, "opens later") || strings.Contains(said, "once it opens") {
			t.Errorf("%s", said)
		}
	}
	about := strings.Join(strings.Fields(help), " ")
	if strings.Contains(about, "which opens later") || strings.Contains(about, "once images open") ||
		!strings.Contains(about, "code with a Dockerfile is built from it") {
		t.Errorf("wm deploy's help: %s", help)
	}
}
