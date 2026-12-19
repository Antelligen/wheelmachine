package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// The id wm said a service added has: "Added <name> to <project>: dep_...".
func addedID(t *testing.T, r result) string {
	t.Helper()
	m := regexp.MustCompile(`Added \S+ to \S+: (dep_\w+)`).FindStringSubmatch(r.stderr)
	if m == nil {
		t.Fatalf("nothing added:\n%s\n%s", r.stdout, r.stderr)
	}
	return m[1]
}

// A line of wm's details: its label, then its value.
func detailSays(out, label, value string) bool {
	return regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(label) + `:\s+` + regexp.QuoteMeta(value) + `$`).MatchString(out)
}

// wm deploy --into adds a service to a project: the first deployed at once, at the project's own address, as wm deploy deploys;
// the next waiting for Deploy, saying so and what to do - nothing of it running and none of its files sent - each at an
// address of its own once applied, a folder's files sent once its first run waits for them. A folder of a repository is named
// for itself, and shown; no name is added twice.
func TestAServiceIsAddedAtOnceOrOnceApplied(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Repo: "acme/shop"}}
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	dir := aFolder(t)

	r := h.wm("", "deploy", dir, "--into", "stack").must(t, 0)
	first := addedID(t, r)
	if !strings.Contains(r.stderr, "Added my-shop to stack: "+first) || !detailSays(r.stdout, "State", "live") ||
		!detailSays(r.stdout, "Address", "https://stack.run.wheelmachine.ai") || !strings.Contains(r.stderr, "What goes from "+dir) {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if sent := h.api.DeployFiles(first); !slices.Contains(sent, "index.js") || slices.Contains(sent, ".env") {
		t.Fatalf("%v", sent)
	}

	// a folder of a repository: named for that folder, its connection found in the project's team, nothing read of how it starts
	r = h.wm("", "deploy", "acme/shop", "--into", "stack", "--root", "apps/api", "--build", "go build -o app .", "--start", "./app",
		"--port", "8080").must(t, 0)
	api1 := addedID(t, r)
	if !detailSays(r.stdout, "State", "waiting_for_deploy") || !detailSays(r.stdout, "Folder", "apps/api") ||
		!strings.Contains(r.stderr, "api is added: press Deploy to deploy it (wm deployments apply "+api1+")") || strings.Contains(r.stderr, "Build:") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if added := h.api.DeployAdded(); len(added) != 2 || added[1].Name != "api" || added[1].Root != "apps/api" || added[1].Source.Connection != "code_a" ||
		added[1].Source.Repo != "acme/shop" || added[1].Build != "go build -o app ." || added[1].Start != "./app" || added[1].Port != 8080 ||
		added[1].Kind != "" || added[1].Region != "" {
		t.Fatalf("%+v", added)
	}
	if r := h.wm("", "deployments", "get", "api").must(t, 0); !detailSays(r.stdout, "Folder", "apps/api") || !detailSays(r.stdout, "Address", "-") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "changes", "api").must(t, 0); !strings.Contains(r.stdout, "api is added") {
		t.Fatalf("%s", r.stdout)
	}
	// no second of a name: said before anything is added
	r = h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "x", "--port", "1").must(t, 2)
	if !strings.Contains(r.stderr, "stack has a service called api already: give this one another name with --name") || len(h.api.DeployAdded()) != 2 {
		t.Fatalf("%s", r.stderr)
	}

	// a folder, into the project named by a service of it: nothing goes before Deploy, and what to do then is said
	r = h.wm("", "deploy", dir, "--into", "my-shop", "--name", "site").must(t, 0)
	site := addedID(t, r)
	if !detailSays(r.stdout, "Files", "none sent yet") || strings.Contains(r.stderr, "What goes") || !strings.Contains(r.stderr,
		"site is added: press Deploy to deploy it (wm deployments apply "+site+"), then send its files (wm deployments redeploy "+site+" --files "+
			strconv.Quote(dir)+")") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if sent := h.api.DeployFiles(site); len(sent) != 0 {
		t.Fatalf("sent before Deploy: %v", sent)
	}

	// applied: each deployed for the first time, the folder's waiting for its files, which redeploy sends
	r = h.wm("", "deployments", "apply", "api").must(t, 0)
	if !strings.Contains(r.stderr, "site waits for its files: wm deployments redeploy "+site+" --files <folder>") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "get", "api").must(t, 0); !detailSays(r.stdout, "State", "live") ||
		!detailSays(r.stdout, "Address", "https://api-stack.run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
	r = h.wm("", "deployments", "redeploy", site, "--files", dir).must(t, 0)
	if !detailSays(r.stdout, "State", "live") || !detailSays(r.stdout, "Address", "https://site-stack.run.wheelmachine.ai") ||
		!slices.Contains(h.api.DeployFiles(site), "index.js") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
}

// A service added and not yet deployed goes as it came: discarding the change that adds it deletes it.
func TestDiscardingTheChangeThatAddsAServiceDeletesIt(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--start", "x", "--port", "3000").must(t, 0)
	api1 := addedID(t, h.wm("", "deploy", "https://github.com/acme/api", "--into", "shop", "--start", "./app", "--port", "8080").must(t, 0))
	var changes []api.DeployChange
	if r := h.wm("", "deployments", "changes", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &changes) != nil ||
		len(changes) != 1 || changes[0].Kind != "add" || changes[0].Service != api1 {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "discard", "shop", changes[0].ID).must(t, 0)
	if r := h.wm("", "deployments", "get", api1).must(t, 1); !strings.Contains(r.stderr, "no such deployment") {
		t.Fatalf("%s", r.stderr)
	}
	if got := lines(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

// What a service cannot be is refused before anything is added: its team, its place and its plan are its project's, a root is a
// folder of a repository, of which how it starts is said, and a template of several services is a project of its own.
func TestWhatAServiceCannotBeIsRefusedFirst(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	dir := aFolder(t)
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"deploy", "https://github.com/acme/api", "--root", "apps/api"}, "--root and --kind go with --into"},
		{[]string{"deploy", "https://github.com/acme/api", "--kind", "app"}, "--root and --kind go with --into"},
		{[]string{"deploy", "https://github.com/acme/api", "--into", "stack", "--project", "default"}, "a service runs in its project's team: leave --project out"},
		{[]string{"deploy", "https://github.com/acme/api", "--into", "stack", "--region", "eu"}, "a service runs where its project runs: leave --region out"},
		{[]string{"deploy", dir, "--into", "stack", "--root", "apps/web"}, "--root is a folder of a repository: files and templates have none"},
		{[]string{"deploy", "--template", "go", "--into", "stack", "--root", "apps/web"}, "--root is a folder of a repository: files and templates have none"},
		{[]string{"deploy", "https://github.com/acme/api", "--into", "stack", "--root", "apps/api", "--start", "./app"}, "with --root, say how it starts with --start and --port"},
		{[]string{"deploy", "--template", "next-go-api"}, "Next.js + Go API is a project of several services: make one from it with wm deployments projects new <name> --template next-go-api"},
		{[]string{"deploy", "--template", "next-go-api", "--into", "stack"}, "Next.js + Go API is a project of several services"},
	} {
		if r := h.wm("", c.args...).must(t, 2); !strings.Contains(r.stderr, c.says) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}
	for _, args := range [][]string{{"--kind", "cron"}, {"--kind", "job", "--runs-as", "worker"}} {
		if r := h.wm("", append([]string{"deploy", "https://github.com/acme/api", "--into", "stack", "--start", "x"}, args...)...).must(t, 2); !strings.Contains(r.stderr, "--kind") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	// what the API alone knows: refused in its words
	if r := h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--kind", "worker", "--start", "x", "--port", "1").must(t, 1); !strings.Contains(r.stderr, "a worker has no web address: leave port out") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deploy", "https://github.com/acme/api", "--into", "nope", "--start", "x", "--port", "1").must(t, 1); !strings.Contains(r.stderr, "nope") {
		t.Fatalf("%s", r.stderr)
	}
	if added := h.api.DeployAdded(); len(added) != 0 {
		t.Fatalf("%+v", added)
	}
}

// A worker and a scheduled job are added to a project as services of their own, with no port whatever their files suggest - said
// with --kind, or with --runs-as as for a deployment - a job with its schedule and time limit; neither has an address, and the
// first app added after them is reached at its project's.
func TestAWorkerAndAScheduledJobAreAddedAsServices(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	r := h.wm("", "deploy", "https://github.com/acme/queue", "--into", "stack", "--kind", "worker", "--start", "python3 worker.py").must(t, 0)
	if !detailSays(r.stdout, "State", "live") || strings.Contains(r.stdout, "Address:") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	r = h.wm("", "deploy", "https://github.com/acme/report", "--into", "stack", "--runs-as", "job", "--schedule", "0 2 * * *", "--time-limit", "10m",
		"--start", "python3 report.py").must(t, 0)
	report := addedID(t, r)
	if !detailSays(r.stdout, "State", "waiting_for_deploy") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	added := h.api.DeployAdded()
	if len(added) != 2 || added[0].Kind != "worker" || added[0].Port != 0 || added[1].Kind != "job" || added[1].Schedule != "0 2 * * *" ||
		added[1].TimeLimitS != 600 || added[1].Port != 0 {
		t.Fatalf("%+v", added)
	}
	h.wm("", "deploy", "https://github.com/acme/web", "--into", "stack", "--start", "npm start", "--port", "3000").must(t, 0)
	h.wm("", "deployments", "apply", "web").must(t, 0)
	if r := h.wm("", "deployments", "get", "web").must(t, 0); !detailSays(r.stdout, "Address", "https://stack.run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
	var job api.Deployment
	if r := h.wm("", "deployments", "get", report, "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &job) != nil || job.RunsAs != "job" ||
		job.URL != nil || job.Schedule == nil || *job.Schedule != "0 2 * * *" {
		t.Fatalf("%s", r.stdout)
	}
}

// A template of one service is added to a project under its own name; one an agent's rules hold is said waiting, nothing added.
func TestAServiceFromATemplateAndOneHeld(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	r := h.wm("", "deploy", "--template", "go", "--into", "stack").must(t, 0)
	if !strings.Contains(r.stderr, "Added go-app to stack: ") || !detailSays(r.stdout, "Template", "go") || !detailSays(r.stdout, "State", "live") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].Template != "go" || added[0].Name != "" || added[0].Source.Upload {
		t.Fatalf("%+v", added)
	}
	h.api.HoldDeployCalls(true)
	r = h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./app", "--port", "8080").must(t, 0)
	if !strings.HasPrefix(r.stdout, "Waiting for your approval: rq_") || !strings.Contains(r.stderr, "runs out in a day") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	var q api.Request
	if r := h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./app", "--port", "8080", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &q) != nil ||
		q.Kind != api.RequestDeploy || q.What == nil || *q.What != "Add the service api" {
		t.Fatalf("%s", r.stdout)
	}
	if added := h.api.DeployAdded(); len(added) != 1 {
		t.Fatalf("%+v", added)
	}
}

// wm deployments projects new --template makes a project of each of a template's services, wired to each other, follows each
// until it is live, and says each with its address; a variable naming another shows what it comes to. Without waiting it says
// the project as it was made.
func TestAProjectIsMadeFromATemplateOfSeveralServices(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deployments", "projects", "new", "stack", "--template", "next-go-api").must(t, 0)
	if !strings.Contains(r.stderr, "Made stack: dpj_") || !detailSays(r.stdout, "Address", "https://stack.run.wheelmachine.ai") ||
		!regexp.MustCompile(`(?m)^Service:\s+web, live, https://stack\.run\.wheelmachine\.ai \(dep_\w+\)$`).MatchString(r.stdout) ||
		!regexp.MustCompile(`(?m)^Service:\s+api, live, https://api-stack\.run\.wheelmachine\.ai \(dep_\w+\)$`).MatchString(r.stdout) {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	r = h.wm("", "deployments", "vars", "ls", "web").must(t, 0)
	if !strings.Contains(r.stdout, "${{api.ADDRESS}} → https://api-stack.run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "vars", "ls", "api").must(t, 0); !strings.Contains(r.stdout, "${{web.ADDRESS}} → https://stack.run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
	var made api.DeployProject
	if r := h.wm("", "deployments", "projects", "new", "shop", "--template", "next-go-api", "--no-wait", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &made) != nil ||
		len(made.Services) != 2 || made.Services[0].Name != "web" || made.Services[1].Name != "api" || made.Services[0].Template == nil ||
		*made.Services[0].Template != "next-go-api/web" || made.Services[1].State != api.DeployBuilding {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "projects", "new", "blog", "--no-wait").must(t, 2); !strings.Contains(r.stderr, "--timeout and --no-wait go with --template") {
		t.Fatalf("%s", r.stderr)
	}
	// an empty project, as before: its address, no service
	if r := h.wm("", "deployments", "projects", "new", "blog").must(t, 0); !detailSays(r.stdout, "Address", "https://blog.run.wheelmachine.ai") ||
		strings.Contains(r.stdout, "Service") {
		t.Fatalf("%s", r.stdout)
	}
}

// wm deployments projects new with blocks makes one of each kind asked, in the order blocks are made: one from a template deployed
// at once and followed until it is live, an empty one ("empty") waiting for its code and said with what it needs - each wired to
// the others by their addresses. Its code comes as any files do. What wm cannot read of the flags is refused before anything is
// asked, and what a block cannot be in the API's words.
func TestAProjectIsMadeOfBlocksEachWiredToTheOthers(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deployments", "projects", "new", "shop", "--worker", "empty", "--frontend", "nextjs", "--backend", "", "--instances", "frontend=2").must(t, 0)
	if !strings.Contains(r.stderr, "Made shop: dpj_") ||
		!regexp.MustCompile(`(?m)^Service:\s+web, live, https://shop\.run\.wheelmachine\.ai \(dep_\w+\)$`).MatchString(r.stdout) ||
		!regexp.MustCompile(`(?m)^Service:\s+api, waiting_for_code \(dep_\w+\)\nNeeds:\s+Send its files and it deploys them\. \(wm deployments redeploy dep_\w+ --files <folder>\)$`).MatchString(r.stdout) ||
		!regexp.MustCompile(`(?m)^Service:\s+worker, waiting_for_code \(dep_\w+\)$`).MatchString(r.stdout) {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	asked, _ := h.api.Last("POST", "/v1/deploy/projects")
	var body api.DeployProjectCreate
	if json.Unmarshal(asked.Body, &body) != nil || !slices.Equal(body.Blocks, []api.DeployBlock{
		{Kind: "frontend", Template: "nextjs", Instances: 2}, {Kind: "backend"}, {Kind: "worker"}}) {
		t.Fatalf("asked: %+v", body)
	}
	if r := h.wm("", "deployments", "vars", "ls", "web").must(t, 0); !strings.Contains(r.stdout, "${{api.ADDRESS}}") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "vars", "ls", "api").must(t, 0); !strings.Contains(r.stdout, "${{web.ADDRESS}} → https://shop.run.wheelmachine.ai") {
		t.Fatalf("%s", r.stdout)
	}
	r = h.wm("", "deployments", "get", "api").must(t, 0)
	if !detailSays(r.stdout, "State", "waiting_for_code") || !strings.Contains(r.stdout, "Send its files and it deploys them.") ||
		!detailSays(r.stdout, "Files", "none sent yet") {
		t.Fatalf("%s", r.stdout)
	}
	// its code, come as any files do
	r = h.wm("", "deployments", "redeploy", "api", "--files", aFolder(t), "--yes").must(t, 0)
	if !detailSays(r.stdout, "State", "live") || strings.Contains(r.stdout, "Needs") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	// what wm cannot read, refused before anything is asked
	for _, c := range []struct {
		args  []string
		words string
	}{
		{[]string{"--frontend", "nextjs", "--template", "next-go-api"}, "give --template or blocks, not both"},
		{[]string{"--backend", "", "--instances", "backend"}, "--instances is a block's kind and a number, as backend=3"},
		{[]string{"--backend", "", "--instances", "frontend=2"}, "--instances frontend=2: give --frontend first"},
	} {
		if r := h.wm("", append([]string{"deployments", "projects", "new", "data"}, c.args...)...).must(t, 2); !strings.Contains(r.stderr, c.words) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}
	// and what a block cannot be, in the API's words
	if r := h.wm("", "deployments", "projects", "new", "data", "--backend", "nextjs").must(t, 1); !strings.Contains(r.stderr,
		"Next.js is a frontend template: choose a backend one, or leave template out for an empty backend.") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "projects", "new", "data", "--database", "empty").must(t, 1); !strings.Contains(r.stderr,
		"Database blocks open later: they need a private network between services.") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "projects", "ls").must(t, 0); strings.Contains(r.stdout, "data") {
		t.Fatalf("%s", r.stdout)
	}
}

// A project put on GitHub: each of its services then deploys from its folder of the repository made for it, and one waiting for
// its code says it waits for a push there; the repository's name and whether anyone may see it as the flags say; and what the API
// refuses, in its words.
func TestAProjectIsPutOnGitHubAFolderForEachService(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deployments", "projects", "new", "shop", "--frontend", "nextjs", "--backend", "empty").must(t, 0)
	r := h.wm("", "deployments", "projects", "github", "shop").must(t, 0)
	if !regexp.MustCompile(`(?m)^Service:\s+web: web/ of acme/shop on GitHub$`).MatchString(r.stdout) ||
		!regexp.MustCompile(`(?m)^Service:\s+api: api/ of acme/shop on GitHub\nNeeds:\s+Push its code to api/ of acme/shop and it deploys it\.$`).MatchString(r.stdout) {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if asked := h.api.GitHubAsked(); len(asked) != 1 || len(asked[0]) != 0 {
		t.Fatalf("asked: %v", asked)
	}
	r = h.wm("", "deployments", "get", "api").must(t, 0)
	if !strings.Contains(r.stdout, "Push its code to api/ of acme/shop and it deploys it.") || strings.Contains(r.stdout, "--files") {
		t.Fatalf("%s", r.stdout)
	}
	// once on GitHub, never again; and another made public under a name of its own
	if r := h.wm("", "deployments", "projects", "github", "shop").must(t, 1); !strings.Contains(r.stderr,
		"web deploys from a repository already: a project goes on GitHub from its files and templates.") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "projects", "new", "blog", "--frontend", "nextjs").must(t, 0)
	h.wm("", "deployments", "projects", "github", "blog", "--name", "my-blog", "--public", "--connection", "code_1").must(t, 0)
	if asked := h.api.GitHubAsked(); len(asked) != 3 || asked[2]["name"] != "my-blog" || asked[2]["private"] != false || asked[2]["connection"] != "code_1" {
		t.Fatalf("asked: %v", asked)
	}
	h.api.Deploy.GitHubLater = true
	h.wm("", "deployments", "projects", "new", "docs", "--frontend", "nextjs").must(t, 0)
	if r := h.wm("", "deployments", "projects", "github", "docs").must(t, 1); !strings.Contains(r.stderr,
		"Putting a project on GitHub opens later: until then its services take their code as files.") {
		t.Fatalf("%s", r.stderr)
	}
}

// A variable naming another service shows what it comes to now - or, where that service has gone since, that it can't be
// filled in now. One naming a service there is not is refused as it is set, in the API's words.
func TestAVariableNamingAnotherServiceShowsWhatItComesTo(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "web", "--start", "x", "--port", "3000").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "web", "--name", "api", "--start", "./app", "--port", "8080").must(t, 0)
	h.wm("", "deployments", "apply", "api").must(t, 0)
	if r := h.wm("", "deployments", "vars", "set", "web", "GONE=${{nope.ADDRESS}}").must(t, 1); !strings.Contains(r.stderr, "no service of this environment is called nope") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "vars", "set", "web", "API_URL=${{api.ADDRESS}}", "API_PORT=${{ api.PORT }}", "PLAIN=1").must(t, 0)
	h.wm("", "deployments", "apply", "web").must(t, 0)
	r := h.wm("", "deployments", "vars", "ls", "web").must(t, 0)
	for _, want := range []string{"${{api.ADDRESS}} → https://api-web.run.wheelmachine.ai", "${{ api.PORT }} → 8080"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("%s: %s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "1 →") {
		t.Fatalf("a plain value naming nothing is shown as it is: %s", r.stdout)
	}
	h.wm("", "deployments", "rm", "--yes", "api").must(t, 0)
	if r := h.wm("", "deployments", "vars", "ls", "web").must(t, 0); !strings.Contains(r.stdout, "${{api.ADDRESS}} → can't be filled in now") {
		t.Fatalf("%s", r.stdout)
	}
}
