package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A project made alone, as the page's New project makes one, through the API: its id.
func emptyProject(t *testing.T, f *fakeapi.Server, name string) string {
	t.Helper()
	c, err := connectTo(f)()
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.CreateDeployProject(context.Background(), api.DeployProjectCreate{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// The first service of a project is deployed at once, at the project's own address, and followed as deploy_app follows a
// deployment, its folder sent first. The next ones wait for Deploy, saying so, and nothing of them is sent - each at its own
// address once a person has pressed Deploy, a folder's sent with redeploy as the tool said. A service is named for the
// folder of a repository it is, and none is added twice under a name.
func TestAServiceIsAddedAtOnceOrWaitsForDeploy(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Repo: "acme/shop"}}
	project := emptyProject(t, f, "stack")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	folder := aFolder(t)

	isErr, first := s.tool(2, "deploy_service", map[string]any{"deploy_project": "stack", "folder": folder})
	if isErr || first["state"] != api.DeployLive || first["name"] != "my-shop" || first["deploy_project"] != project ||
		first["url"] != "https://stack.run.wheelmachine.ai" {
		t.Fatalf("%v", first)
	}
	if left := first["left_out"].([]any); len(left) != 2 || left[0] != ".env" || left[1] != "node_modules/" {
		t.Fatalf("%v", left)
	}
	if sent := f.DeployFiles(first["id"].(string)); !slices.Contains(sent, "index.js") || slices.Contains(sent, ".env") {
		t.Fatalf("%v", sent)
	}
	// (how it builds and starts: read from its files, as it was not said)
	if added := f.DeployAdded(); len(added) != 1 || !added[0].Source.Upload || added[0].Start != "npm start" || added[0].Port != 3000 ||
		added[0].Build != "npm ci" {
		t.Fatalf("%+v", added)
	}

	// a folder of a repository, into a project that has a service: named for that folder, its connection found in the project's
	// team, and how it builds and starts as said - nothing is read of a folder of a repository
	isErr, api1 := s.tool(3, "deploy_service", map[string]any{"deploy_project": project, "repo": "acme/shop", "root": "apps/api",
		"build": "go build -o app .", "start": "./app", "port": 8080})
	note, _ := api1["note"].(string)
	if isErr || api1["state"] != api.DeployWaitingForDeploy || api1["name"] != "api" || api1["root"] != "apps/api" || api1["run"] != nil ||
		note != "It waits for Deploy: nothing of it runs until Deploy is pressed for stack - with apply_deploy_changes, on its page or with wm "+
			"deployments apply "+api1["id"].(string)+"." {
		t.Fatalf("%v", api1)
	}
	if added := f.DeployAdded()[1]; added.Name != "api" || added.Root != "apps/api" || added.Source.Connection != "code_a" ||
		added.Source.Repo != "acme/shop" || added.Build != "go build -o app ." || added.Start != "./app" || added.Port != 8080 || added.Kind != "" {
		t.Fatalf("%+v", added)
	}
	// a second of the same name is never added: a try after a failure finds the one there
	isErr, got := s.tool(4, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "start": "x", "port": 1})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" ||
		e["detail"] != "stack has a service called api already ("+api1["id"].(string)+", waiting_for_deploy): call redeploy with it, or give another name" {
		t.Fatalf("%v", e)
	}

	// a folder, into the project named by a service of it: nothing goes until it is deployed
	isErr, site := s.tool(5, "deploy_service", map[string]any{"deploy_project": "my-shop", "folder": folder, "name": "site"})
	note, _ = site["note"].(string)
	if isErr || site["state"] != api.DeployWaitingForDeploy || site["deploy_project"] != project || !strings.HasSuffix(note,
		"or with wm deployments apply "+site["id"].(string)+". Then call redeploy with this deployment and its folder, which sends its files.") {
		t.Fatalf("%v", site)
	}
	if sent := f.DeployFiles(site["id"].(string)); len(sent) != 0 {
		t.Fatalf("sent before Deploy: %v", sent)
	}
	if n := len(f.DeployAdded()); n != 3 {
		t.Fatalf("%d added", n)
	}

	// the person presses Deploy: each begins its first run, the folder's waiting for its files, which redeploy sends
	c, err := connectTo(f)()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeployChanges(context.Background(), project, ""); err != nil {
		t.Fatal(err)
	}
	isErr, got = s.tool(6, "redeploy", map[string]any{"deployment": "site", "folder": folder})
	if isErr || got["state"] != api.DeployLive || got["url"] != "https://site-stack.run.wheelmachine.ai" {
		t.Fatalf("%v", got)
	}
	if sent := f.DeployFiles(site["id"].(string)); !slices.Contains(sent, "index.js") {
		t.Fatalf("%v", sent)
	}
	isErr, got = s.tool(7, "get_deployment", map[string]any{"deployment": "api", "wait_s": 5})
	if isErr || got["state"] != api.DeployLive || got["url"] != "https://api-stack.run.wheelmachine.ai" {
		t.Fatalf("%v", got)
	}
}

// What a service cannot be is refused before anything is asked: in deploy_app's words where it is what a deployment is, and in
// the API's where it is a service's own. A template of several services is a project of its own, never one added.
func TestAServicesArgumentsAreToldApart(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	emptyProject(t, f, "stack")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	folder := aFolder(t)
	for i, c := range []struct {
		args map[string]any
		says string
	}{
		{map[string]any{"url": "https://github.com/acme/api"}, "say which deploy project"},
		{map[string]any{"deploy_project": "stack"}, "give one of repo, url, folder or template"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "template": "go"}, "give one of repo, url, folder or template"},
		{map[string]any{"deploy_project": "stack", "folder": folder, "root": "apps/web"}, "root is a folder of a repository: files and templates have none"},
		{map[string]any{"deploy_project": "stack", "template": "go", "root": "apps/web"}, "root is a folder of a repository: files and templates have none"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "root": "apps/web", "start": "x"}, "give start and port with root"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "cpus": 3}, "cpus is 1, 2, 4, 6 or 8"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "size": "standard-1x-256mb", "cpus": 2}, "give one of size, cpus or type"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "kind": "cron"}, "kind is app, worker or job"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "kind": "worker", "port": 3000}, "a worker or a job has no address: leave port out"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "kind": "job", "time_limit_s": 30}, "time_limit_s is from 60"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "kind": "worker", "root": "apps/q"}, "give start with root"},
		{map[string]any{"deploy_project": "stack", "folder": folder, "branch": "main"}, "branch is for a repository"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "previews": true}, "push_deploys and previews go with repo"},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "secrets": []string{"lower"}}, "is not a secret's name"},
		// (its team and its place are its project's)
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "project": "default"}, `no argument "project" here`},
		{map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "region": "eu"}, `no argument "region" here`},
		{map[string]any{"deploy_project": "stack", "template": "next-go-api"}, "Next.js + Go API is a project of several services, never added to " +
			"another: a person makes a project of it, with wm deployments projects new <name> --template next-go-api"},
	} {
		isErr, got := s.tool(10+i, "deploy_service", c.args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || !strings.Contains(e["detail"].(string), c.says) {
			t.Fatalf("%v: %v", c.args, e)
		}
	}
	// a project there is not, by its name or an id - nor a deployment of that name - is said missing as the API says it
	isErr, got := s.tool(30, "deploy_service", map[string]any{"deploy_project": "nope", "url": "https://github.com/acme/api", "start": "x", "port": 1})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || !strings.Contains(e["detail"].(string), "deploy project") {
		t.Fatalf("%v", e)
	}
	isErr, got = s.tool(31, "deploy_service", map[string]any{"deploy_project": "dpj_0123456789abcdefghijklmnop", "url": "https://github.com/acme/api",
		"start": "x", "port": 1})
	if e := toolFailed(t, isErr, got); e["code"] != "not_found" || e["detail"] != "no such deploy project" {
		t.Fatalf("%v", e)
	}
	if added := f.DeployAdded(); len(added) != 0 {
		t.Fatalf("%+v", added)
	}
}

// A worker and a scheduled job are added as services of their own (kind), with no port whatever their files suggest - a job with
// its schedule and time limit - and neither has an address.
func TestAWorkerAndAScheduledJobAreAddedAsServices(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	emptyProject(t, f, "stack")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, queue := s.tool(2, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/queue", "kind": "worker",
		"start": "python3 worker.py"})
	if isErr || queue["runs_as"] != "worker" || queue["url"] != nil || queue["state"] != api.DeployLive {
		t.Fatalf("%v", queue)
	}
	isErr, job := s.tool(3, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/report", "kind": "job",
		"schedule": "0 2 * * *", "time_limit_s": 600})
	if isErr || job["runs_as"] != "job" || job["schedule"] != "0 2 * * *" || job["time_limit_s"] != float64(600) || job["state"] != api.DeployWaitingForDeploy {
		t.Fatalf("%v", job)
	}
	added := f.DeployAdded()
	if len(added) != 2 || added[0].Kind != "worker" || added[0].Port != 0 || added[1].Kind != "job" || added[1].Port != 0 ||
		added[1].Start != "npm start" || added[1].Schedule != "0 2 * * *" || added[1].TimeLimitS != 600 {
		t.Fatalf("%+v", added)
	}
}

// A template of one service is added by its id under the template's own name; and a dry run says what a folder would send,
// adding nothing.
func TestAServiceFromATemplateOrADryRun(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	emptyProject(t, f, "stack")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "deploy_service", map[string]any{"deploy_project": "stack", "folder": aFolder(t), "dry_run": true})
	if isErr || got["sent"] != false || got["files"] != float64(3) {
		t.Fatalf("%v", got)
	}
	isErr, got = s.tool(3, "deploy_service", map[string]any{"deploy_project": "stack", "template": "go", "wait_s": 0})
	if isErr || got["name"] != "go-app" || got["template"] != "go" || got["url"] != nil && got["url"] != "https://stack.run.wheelmachine.ai" {
		t.Fatalf("%v", got)
	}
	if added := f.DeployAdded(); len(added) != 1 || added[0].Template != "go" || added[0].Name != "" || added[0].Source.Upload {
		t.Fatalf("%+v", added)
	}
}

// A service added that its person's rules make an agent ask first is answered with the request, in the hosted server's words,
// nothing added.
func TestAServiceWaitingForApprovalIsAnsweredWithItsRequest(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	emptyProject(t, f, "stack")
	f.HoldDeployCalls(true)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "deploy_service", map[string]any{"deploy_project": "stack", "url": "https://github.com/acme/api", "start": "./app", "port": 8080})
	if isErr || got["object"] != "request" || got["state"] != "waiting" || got["what"] != "Add the service api" || got["note"] != heldNoteOf(f, got["id"].(string)) {
		t.Fatalf("%v", got)
	}
	if added := f.DeployAdded(); len(added) != 0 {
		t.Fatalf("%+v", added)
	}
}
