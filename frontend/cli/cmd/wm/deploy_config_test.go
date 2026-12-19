package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// configOpen opens settings files for a test, as they are once they open.
func configOpen(t *testing.T) {
	t.Helper()
	was := deployConfigOpen
	deployConfigOpen = true
	t.Cleanup(func() { deployConfigOpen = was })
}

// inCode makes a folder of these files - by their paths, with what is written in each - and works in it.
func inCode(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	t.Chdir(dir)
	return dir
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// idOf is a deployment's id, by its name.
func (h *harness) idOf(name string) string {
	h.t.Helper()
	var d api.Deployment
	if r := h.wm("", "deployments", "get", name, "--json").must(h.t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.ID == "" {
		h.t.Fatalf("%s", r.stdout)
	}
	return d.ID
}

// asked is how many requests the API was sent of a method to paths ending so.
func (h *harness) asked(method, end string) int {
	n := 0
	for _, q := range h.api.Requests() {
		if q.Method == method && strings.HasSuffix(q.Path, end) {
			n++
		}
	}
	return n
}

// A shop of two services built from one repository, as the tests of settings files deploy it: shop, at its top, made from what
// its files suggest (npm ci, npm start, 3000), and api, in its folder api, deployed beside it.
func (h *harness) shopAndAPI() string {
	h.t.Helper()
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(h.t, 0)
	h.wm("", "deploy", "https://github.com/acme/shop", "--into", "shop", "--root", "api", "--start", "./api", "--port", "8081").must(h.t, 0)
	h.wm("", "deployments", "apply", "api").must(h.t, 0)
	return h.idOf("shop")
}

// Settings files are checked as a deploy checks them - every one a deploy of this folder would send, or those named - each problem
// said on a line of its own as file:line:column: words, and wm exits 1 on any; with none, one short line. What a deploy leaves out
// is never sent.
func TestConfigCheckSaysFileLineAndColumn(t *testing.T) {
	configOpen(t)
	h := newHarness(t)
	dir := inCode(t, map[string]string{
		"wheelmachine.toml":                "start = \"npm start\"\nport = 3000\n",
		"web/wheelmachine.toml":            "# the site\nbuild = \"npm ci\"\nstart = \"npm start\"\nport = \"3000\"\n",
		".gitignore":                       "old/\n",
		"old/wheelmachine.toml":            "port = \"old\"\n",
		"node_modules/x/wheelmachine.toml": "port = \"x\"\n",
	})
	const problem = "web/wheelmachine.toml:4:8: port is a number, such as 3000\n"
	r := h.wm("", "deployments", "config", "check").must(t, 1)
	if r.stdout != problem {
		t.Fatalf("%q\n%s", r.stdout, r.stderr)
	}
	asked := h.api.ConfigAsked()
	if len(asked) != 1 || len(asked[0].Files) != 2 || asked[0].Files[0].Path != "wheelmachine.toml" || asked[0].Files[1].Path != "web/wheelmachine.toml" ||
		asked[0].Files[1].Text != "# the site\nbuild = \"npm ci\"\nstart = \"npm start\"\nport = \"3000\"\n" || asked[0].Source != nil ||
		asked[0].Deployment != "" || asked[0].DeployProject != "" {
		t.Fatalf("%+v", asked)
	}
	// those named alone, by their paths from here; and the same under wm deploy config
	if r := h.wm("", "deploy", "config", "check", "wheelmachine.toml").must(t, 0); r.stdout != "wheelmachine.toml checks out.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "check", "./web/wheelmachine.toml").must(t, 1); r.stdout != problem {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "check", filepath.Join(dir, "web", "wheelmachine.toml")).must(t, 1); r.stdout != problem {
		t.Fatalf("%q", r.stdout)
	}
	// as JSON: the check's own answer
	r = h.wm("", "deployments", "config", "check", "--json").must(t, 1)
	var out api.DeployConfigCheck
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Object != "deploy_config_check" || out.OK || len(out.Files) != 2 ||
		len(out.Files[0].Problems) != 0 || len(out.Files[1].Problems) != 1 || out.Files[1].Problems[0].Line != 4 || out.Files[1].Problems[0].Column != 8 ||
		text(out.Files[1].Problems[0].Setting) != "port" || out.Services != nil {
		t.Fatalf("%v %s", err, r.stdout)
	}
	// put right: one short line
	writeFiles(t, dir, map[string]string{"web/wheelmachine.toml": "build = \"npm ci\"\nstart = \"npm start\"\nport = 3000\n"})
	if r := h.wm("", "deployments", "config", "check").must(t, 0); r.stdout != "2 files check out.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "check", "-q").must(t, 0); r.stdout != "" {
		t.Fatalf("%q", r.stdout)
	}
	// the .gitignore left unread, what it names goes too - never what stays here whatever is said
	if r := h.wm("", "deployments", "config", "check", "--no-gitignore").must(t, 1); r.stdout != "old/wheelmachine.toml:1:8: port is a number, such as 3000\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "check", "--exclude", "web/").must(t, 0); r.stdout != "wheelmachine.toml checks out.\n" {
		t.Fatalf("%q", r.stdout)
	}
	// none outside this folder, none through a link, and none at all
	if r := h.wm("", "deployments", "config", "check", "../wheelmachine.toml").must(t, 2); !strings.Contains(r.stderr, "is not a file of this folder") {
		t.Fatalf("%s", r.stderr)
	}
	if err := os.Symlink("wheelmachine.toml", filepath.Join(dir, "linked.toml")); err != nil {
		t.Fatal(err)
	}
	if r := h.wm("", "deployments", "config", "check", "linked.toml").must(t, 1); !strings.Contains(r.stderr, "never through a link") {
		t.Fatalf("%s", r.stderr)
	}
	sent := len(h.api.ConfigAsked())
	inCode(t, map[string]string{"index.js": "1"})
	if r := h.wm("", "deployments", "config", "check").must(t, 1); !strings.Contains(r.stderr, "there's no wheelmachine.toml in this folder") ||
		len(h.api.ConfigAsked()) != sent {
		t.Fatalf("%s", r.stderr)
	}
	// what the API refuses, in its words
	h.api.ConfigClosed(true)
	writeFiles(t, ".", map[string]string{"wheelmachine.toml": "port = 3000\n"})
	if r := h.wm("", "deployments", "config", "check").must(t, 1); !strings.Contains(r.stderr, "Settings in wheelmachine.toml are not open yet") {
		t.Fatalf("%s", r.stderr)
	}
}

// diff says what a deploy of the files here would change in what runs - a line a change, in the check's words, with its line in
// the file - then what the file no longer sets, which keeps its value; what a service needs and is not given; what the files
// describe that the project lacks; and what no file describes. Nothing to change: "Nothing changes.". With --branch, of the files
// pushed there, through the repository and its branch, and no file is sent. wm exits 1 only for a problem in a file.
func TestConfigDiffSaysEachChangeAndWhatIsKept(t *testing.T) {
	configOpen(t)
	fastDeploy(t)
	h := newHarness(t)
	shop := h.shopAndAPI()
	live := "build = \"npm ci\"\nstart = \"npm start\"\nport = 3000\nhealth_path = \"/up\"\n"
	h.api.ConfigLive(shop, live)
	dir := inCode(t, map[string]string{
		"wheelmachine.toml":        "# shop\nbuild = \"npm ci\"\nstart = \"node server.js\"\nport = 8080\nneeds = [\"SENTRY_DSN\"]\n\n[vars]\nLOG_LEVEL = \"debug\"\n",
		"worker/wheelmachine.toml": "runs_as = \"worker\"\nstart = \"node worker.js\"\n",
	})
	ofShop := "shop: Start command changes (line 3)\n" +
		"shop: Port: 3000 → 8080 (line 4)\n" +
		"shop: Variable LOG_LEVEL is added (line 8)\n" +
		"shop: health_path stays as it is: no longer in the file\n" +
		"shop: needs SENTRY_DSN, which it is not given\n"
	r := h.wm("", "deployments", "config", "diff", "shop").must(t, 0)
	if want := ofShop + "worker: not in the project; config apply adds it\n" +
		"api: no file describes it; its file would be api/wheelmachine.toml\n"; r.stdout != want {
		t.Fatalf("%s\nnot\n%s", r.stdout, want)
	}
	asked := h.api.ConfigAsked()
	if last := asked[len(asked)-1]; last.DeployProject == "" || last.Deployment != "" || len(last.Files) != 2 || last.Source != nil {
		t.Fatalf("%+v", last)
	}
	// of one deployment: its own; an environment is a project's
	if r := h.wm("", "deploy", "config", "diff", shop).must(t, 0); r.stdout != ofShop {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "diff", shop, "--env", "production").must(t, 2); !strings.Contains(r.stderr, "--env is for a project") {
		t.Fatalf("%s", r.stderr)
	}
	// as JSON: the check's own answer
	r = h.wm("", "deployments", "config", "diff", "shop", "--json").must(t, 0)
	var out api.DeployConfigCheck
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Services == nil || len(*out.Services) != 1 || len((*out.Services)[0].Changes) != 3 ||
		!slices.Equal((*out.Services)[0].Kept, []string{"health_path"}) || !slices.Equal((*out.Services)[0].NeedsMissing, []string{"SENTRY_DSN"}) ||
		out.Missing == nil || len(*out.Missing) != 1 || text((*out.Missing)[0].Name) != "worker" || out.Undescribed == nil || len(*out.Undescribed) != 1 {
		t.Fatalf("%v %s", err, r.stdout)
	}
	// another environment: its own services, against what they run - and none it lacks, as a service is added to Production
	h.wm("", "deploy", "env", "new", "staging").must(t, 0)
	r = h.wm("", "deployments", "config", "diff", "shop", "--env", "staging").must(t, 0)
	if want := "shop: Start command changes (line 3)\n" +
		"shop: Port: 3000 → 8080 (line 4)\n" +
		"shop: Variable LOG_LEVEL is added (line 8)\n" +
		"shop: needs SENTRY_DSN, which it is not given\n" +
		"api: no file describes it; its file would be api/wheelmachine.toml\n"; r.stdout != want {
		t.Fatalf("%s\nnot\n%s", r.stdout, want)
	}
	if asked := h.api.ConfigAsked(); asked[len(asked)-1].Environment == "" || asked[len(asked)-1].DeployProject == "" {
		t.Fatalf("%+v", asked[len(asked)-1])
	}
	// a problem in a file: said, and wm exits 1 - never that nothing changes
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": "# shop\nbuild = \"npm ci\"\nstart = \"node server.js\"\nport = \"8080\"\n"})
	r = h.wm("", "deployments", "config", "diff", "shop").must(t, 1)
	if !strings.HasPrefix(r.stdout, "wheelmachine.toml:4:8: port is a number, such as 3000\n") || strings.Contains(r.stdout, "Nothing changes.") {
		t.Fatalf("%s", r.stdout)
	}
	// (of the deployment alone, with nothing else to say: the problem, and no more)
	if r := h.wm("", "deployments", "config", "diff", shop).must(t, 1); r.stdout != "wheelmachine.toml:4:8: port is a number, such as 3000\n" {
		t.Fatalf("%s", r.stdout)
	}
	// as what runs: nothing changes
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": live})
	if err := os.RemoveAll(filepath.Join(dir, "worker")); err != nil {
		t.Fatal(err)
	}
	if r := h.wm("", "deployments", "config", "diff", shop).must(t, 0); r.stdout != "Nothing changes.\n" {
		t.Fatalf("%s", r.stdout)
	}

	// --branch: of the files pushed there, those here neither read nor sent
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": "port = \"not read\"\n"})
	h.api.ConfigRepo("https://github.com/acme/shop", "next", "abc1234", map[string]string{"wheelmachine.toml": "build = \"npm ci\"\nstart = \"npm run serve\"\nport = 3000\n"})
	branch := "shop: Start command changes (line 2)\n" +
		"shop: health_path stays as it is: no longer in the file\n" +
		"api: no file describes it; its file would be api/wheelmachine.toml\n"
	for _, args := range [][]string{{"shop", "--branch", "next"}, {"--branch", "next", "shop"}, {"--branch=next", "shop"}} {
		r := h.wm("", append([]string{"deployments", "config", "diff"}, args...)...).must(t, 0)
		if r.stdout != branch {
			t.Fatalf("%v: %s", args, r.stdout)
		}
		asked := h.api.ConfigAsked()
		last := asked[len(asked)-1]
		if last.Files != nil || last.Source == nil || text(last.Source.URL) != "https://github.com/acme/shop" || last.Branch != "next" || last.DeployProject == "" {
			t.Fatalf("%v: %+v", args, last)
		}
	}
	// its own branch, where none is named: the repository's default here, which has nothing pushed yet - in the API's words
	for _, args := range [][]string{{"shop", "--branch"}, {"--branch", "shop"}} {
		r := h.wm("", append([]string{"deployments", "config", "diff"}, args...)...).must(t, 1)
		if !strings.Contains(r.stderr, "there's no branch in https://github.com/acme/shop yet: push to it first") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
		if last := h.api.ConfigAsked()[len(h.api.ConfigAsked())-1]; last.Branch != "" || last.Source == nil || last.Files != nil {
			t.Fatalf("%v: %+v", args, last)
		}
	}
	if r := h.wm("", "deployments", "config", "diff", "shop", "--branch", "nope").must(t, 1); !strings.Contains(r.stderr, "there's no branch nope in https://github.com/acme/shop") {
		t.Fatalf("%s", r.stderr)
	}
	// a project's, as JSON: a check of each repository and branch
	r = h.wm("", "deployments", "config", "diff", "shop", "--branch", "next", "--json").must(t, 0)
	var list []api.DeployConfigCheck
	if err := json.Unmarshal([]byte(r.stdout), &list); err != nil || len(list) != 1 || text(list[0].Commit) != "abc1234" {
		t.Fatalf("%v %s", err, r.stdout)
	}
	if r := h.wm("", "deployments", "config", "diff", "shop", "--branch", "next", "--no-gitignore").must(t, 2); !strings.Contains(r.stderr, "--branch reads those pushed") {
		t.Fatalf("%s", r.stderr)
	}
}

// pull writes the file of what runs where its code keeps it - each service's in its folder, for a project - and never writes over
// a file without --force, nor ever through a link. With --vars, its plain variables, but never a value that looks like a secret,
// which is named in needs instead. A diff of what it wrote says nothing changes.
func TestConfigPullWritesAndWillNotWriteOver(t *testing.T) {
	configOpen(t)
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	shop := h.idOf("shop")
	const secretish = "abc123-session-value-for-tests"
	h.wm("", "deployments", "vars", "set", "shop", "LOG_LEVEL=debug", "SESSION_SECRET="+secretish).must(t, 0)
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	dir := inCode(t, nil)
	r := h.wm("", "deployments", "config", "pull", "shop").must(t, 0)
	if r.stdout != "Wrote wheelmachine.toml\n" {
		t.Fatalf("%q\n%s", r.stdout, r.stderr)
	}
	first, err := os.ReadFile(filepath.Join(dir, "wheelmachine.toml"))
	if err != nil || !strings.HasPrefix(string(first), "# wheelmachine.toml: how shop builds and runs.") || !strings.Contains(string(first), "\nstart = \"npm start\"\n") ||
		!strings.Contains(string(first), "\nport = 3000\n") || strings.Contains(string(first), "[vars]") || strings.Contains(string(first), "SESSION_SECRET") {
		t.Fatalf("%v %s", err, first)
	}
	if last, _ := h.api.Last(http.MethodGet, "/v1/deployments/"+shop+"/config"); last.Query.Get("vars") != "" {
		t.Fatalf("%v", last.Query)
	}
	// never written over without --force
	r = h.wm("", "deployments", "config", "pull", "shop").must(t, 1)
	if now, _ := os.ReadFile(filepath.Join(dir, "wheelmachine.toml")); !strings.Contains(r.stderr, "wheelmachine.toml is there already: --force writes over it") ||
		string(now) != string(first) {
		t.Fatalf("%s\n%s", r.stderr, now)
	}
	// --force, with its plain variables: a value that looks like a secret is named in needs, never written or said
	r = h.wm("", "deployments", "config", "pull", "shop", "--vars", "--force").must(t, 0)
	got, _ := os.ReadFile(filepath.Join(dir, "wheelmachine.toml"))
	if !strings.Contains(string(got), "\nneeds = [\"SESSION_SECRET\"]\n") || !strings.HasSuffix(string(got), "\n[vars]\nLOG_LEVEL = \"debug\"\n") ||
		strings.Contains(string(got)+r.stdout+r.stderr, secretish) {
		t.Fatalf("%s\n%s%s", got, r.stdout, r.stderr)
	}
	if last, _ := h.api.Last(http.MethodGet, "/v1/deployments/"+shop+"/config"); last.Query.Get("vars") != "1" {
		t.Fatalf("%v", last.Query)
	}
	// a deploy of what it wrote changes nothing
	if r := h.wm("", "deployments", "config", "diff", "shop").must(t, 0); r.stdout != "Nothing changes.\n" {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "config", "check").must(t, 0); r.stdout != "wheelmachine.toml checks out.\n" {
		t.Fatalf("%s", r.stdout)
	}
	// -o: one file, where it is said - its folder made; as JSON, the route's own answer
	r = h.wm("", "deployments", "config", "pull", shop, "-o", filepath.Join("other", "shop.toml"), "--json").must(t, 0)
	var w api.DeployConfigWritten
	written, _ := os.ReadFile(filepath.Join(dir, "other", "shop.toml"))
	if err := json.Unmarshal([]byte(r.stdout), &w); err != nil || w.Object != "deploy_config_written" || w.Path != "wheelmachine.toml" || w.Text != string(written) ||
		w.Text != string(first) {
		t.Fatalf("%v %s\n%s", err, r.stdout, written)
	}
	// never through a link, --force or not
	if err := os.Symlink(filepath.Join(dir, "wheelmachine.toml"), filepath.Join(dir, "linked.toml")); err != nil {
		t.Fatal(err)
	}
	r = h.wm("", "deployments", "config", "pull", "shop", "-o", "linked.toml", "--force").must(t, 1)
	if now, _ := os.ReadFile(filepath.Join(dir, "wheelmachine.toml")); !strings.Contains(r.stderr, "linked.toml is there, and is not a file: wm writes over files alone") ||
		string(now) != string(got) {
		t.Fatalf("%s", r.stderr)
	}

	// a project: each service's file in its folder; -o is for one alone
	h.wm("", "deploy", "https://github.com/acme/shop", "--into", "shop", "--root", "api", "--start", "./api", "--port", "8081").must(t, 0)
	here := inCode(t, nil)
	r = h.wm("", "deployments", "config", "pull", "shop").must(t, 0)
	if got := lines(r.stdout); !slices.Contains(got, "Wrote wheelmachine.toml") || !slices.Contains(got, "Wrote "+filepath.Join("api", "wheelmachine.toml")) || len(got) != 2 {
		t.Fatalf("%q", got)
	}
	if api, _ := os.ReadFile(filepath.Join(here, "api", "wheelmachine.toml")); !strings.Contains(string(api), "start = \"./api\"\nport = 8081\n") {
		t.Fatalf("%s", api)
	}
	if r := h.wm("", "deployments", "config", "pull", "shop", "-o", "x.toml").must(t, 2); !strings.Contains(r.stderr, "-o writes one file, and shop has 2") {
		t.Fatalf("%s", r.stderr)
	}
	if _, err := os.Lstat(filepath.Join(here, "x.toml")); err == nil {
		t.Fatal("written with -o")
	}
}

// apply adds each service the pushed files describe that the project lacks, as its file says, and redeploys each whose file
// changes what runs, following each run - and never removes one: those no file describes are named and left as they are, and
// Deploy is left to the person where a change waiting there would remove one. It says what it would do and asks first; and where
// a file here is not as pushed, or is in no branch, it names it and applies nothing.
func TestConfigApplyAddsWhatIsMissingAndRemovesNothing(t *testing.T) {
	configOpen(t)
	fastDeploy(t)
	h := newHarness(t)
	shop := h.shopAndAPI()
	const repo = "https://github.com/acme/shop"
	pushed := map[string]string{
		"wheelmachine.toml":        "build = \"npm ci\"\nstart = \"node server.js\"\nport = 3000\n",
		"worker/wheelmachine.toml": "runs_as = \"worker\"\nstart = \"node worker.js\"\n",
	}
	h.api.ConfigRepo(repo, "", "abc1234", pushed)
	dir := inCode(t, pushed)
	added, redeploys, presses := len(h.api.DeployAdded()), h.asked(http.MethodPost, "/redeploy"), h.asked(http.MethodPost, "/deploy")

	// asked first: where nobody is there to answer, how to say yes - and nothing is done
	r := h.wm("no\n", "deployments", "config", "apply", "shop").must(t, 2)
	for _, said := range []string{"Adds worker, as worker/wheelmachine.toml says", "Redeploys shop: Start command changes (line 2)",
		"Leaves api as it is: no file describes it", "add --yes"} {
		if !strings.Contains(r.stderr, said) {
			t.Fatalf("%q not said:\n%s", said, r.stderr)
		}
	}
	if len(h.api.DeployAdded()) != added || h.asked(http.MethodPost, "/redeploy") != redeploys || h.asked(http.MethodPost, "/deploy") != presses {
		t.Fatal("done before it was said yes to")
	}

	// yes: worker added as its file says, Deploy pressed for it, shop redeployed, api left as it is - each run followed to its end
	r = h.wm("", "deployments", "config", "apply", "shop", "--yes").must(t, 0)
	all := h.api.DeployAdded()
	if len(all) != added+1 {
		t.Fatalf("%+v", all)
	}
	if w := all[len(all)-1]; w.Name != "worker" || w.Kind != api.DeployRunsWorker || w.Root != "worker" || w.Start != "node worker.js" || w.Port != 0 ||
		w.Source.URL != repo || w.Branch != "" || w.Environment != "" {
		t.Fatalf("%+v", w)
	}
	if h.asked(http.MethodPost, "/redeploy") != redeploys+1 || h.asked(http.MethodPost, "/"+shop+"/redeploy") != 1 || h.asked(http.MethodPost, "/deploy") != presses+1 {
		t.Fatalf("%d %d", h.asked(http.MethodPost, "/redeploy"), h.asked(http.MethodPost, "/deploy"))
	}
	if !regexp.MustCompile(`(?m)^dep_\w+\s+worker\s+live\b`).MatchString(r.stdout) || !regexp.MustCompile(`(?m)^`+shop+`\s+shop\s+live\b`).MatchString(r.stdout) ||
		regexp.MustCompile(`(?m)\sapi\s`).MatchString(r.stdout) || !strings.Contains(r.stderr, "Added worker: dep_") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if h.asked(http.MethodDelete, "") != 0 {
		t.Fatal("something removed")
	}
	if r := h.wm("", "deployments", "get", "api").must(t, 0); !detailSays(r.stdout, "State", "live") {
		t.Fatalf("%s", r.stdout)
	}

	// a file here not as pushed: named, and nothing applied for its repository
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": "build = \"npm ci\"\nstart = \"node server.js\"\nport = 8080\n"})
	added, redeploys = len(h.api.DeployAdded()), h.asked(http.MethodPost, "/redeploy")
	r = h.wm("", "deployments", "config", "apply", "shop", "--yes").must(t, 1)
	if !strings.Contains(r.stderr, "wheelmachine.toml here is not as "+repo+" has it: push it, then apply again") || r.stdout != "" ||
		len(h.api.DeployAdded()) != added || h.asked(http.MethodPost, "/redeploy") != redeploys {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	// and one that no branch has
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": pushed["wheelmachine.toml"], "jobs/wheelmachine.toml": "runs_as = \"worker\"\nstart = \"node jobs.js\"\n"})
	r = h.wm("", "deployments", "config", "apply", "shop", "--yes").must(t, 1)
	if !strings.Contains(r.stderr, "jobs/wheelmachine.toml here is in no branch shop is deployed from: push it, then apply again") ||
		len(h.api.DeployAdded()) != added || h.asked(http.MethodPost, "/redeploy") != redeploys {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if err := os.RemoveAll(filepath.Join(dir, "jobs")); err != nil {
		t.Fatal(err)
	}

	// a change waiting there removes a service: Deploy is not pressed, the service added waits for it, and nothing is removed
	h.wm("", "deployments", "rm", "--stage", "api").must(t, 0)
	pushed["cron/wheelmachine.toml"] = "runs_as = \"worker\"\nstart = \"node cron.js\"\n"
	h.api.ConfigRepo(repo, "", "def5678", pushed)
	writeFiles(t, dir, pushed)
	presses = h.asked(http.MethodPost, "/deploy")
	r = h.wm("", "deployments", "config", "apply", "shop", "--yes").must(t, 0)
	if !strings.Contains(r.stderr, "Leaves Deploy to you, as a change waiting there removes api (dep_") || strings.Contains(r.stderr, "Presses Deploy") ||
		h.asked(http.MethodPost, "/deploy") != presses || !regexp.MustCompile(`(?m)^dep_\w+\s+cron\s+waiting_for_deploy\b`).MatchString(r.stdout) ||
		h.asked(http.MethodDelete, "") != 0 {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "get", "api").must(t, 0); !detailSays(r.stdout, "State", "live") {
		t.Fatalf("%s", r.stdout)
	}
	// and one kept to wait there while wm said what it would do, the removal let go first: Deploy is looked at again before it is
	// pressed, and is not
	var list []api.DeployChange
	if r := h.wm("", "deployments", "changes", "api", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil {
		t.Fatalf("%s", r.stdout)
	}
	for _, x := range list {
		if x.Kind == "remove" {
			h.wm("", "deployments", "discard", "api", x.ID).must(t, 0)
		}
	}
	var staged result
	var once sync.Once
	h.api.Refuse = func(q *http.Request) *fakeapi.Refusal {
		if q.Method == http.MethodPost && strings.HasSuffix(q.URL.Path, "/services") {
			once.Do(func() { staged = h.wm("", "deployments", "rm", "--stage", "api") })
		}
		return nil
	}
	pushed["mail/wheelmachine.toml"] = "runs_as = \"worker\"\nstart = \"node mail.js\"\n"
	h.api.ConfigRepo(repo, "", "def6789", pushed)
	writeFiles(t, dir, pushed)
	deletes := h.asked(http.MethodDelete, "")
	r = h.wm("", "deployments", "config", "apply", "shop", "--yes").must(t, 0)
	h.api.Refuse = nil
	if staged.code != 0 || !strings.Contains(r.stderr, "Presses Deploy for those added") ||
		!strings.Contains(r.stderr, "Leaves Deploy to you, as a change waiting there now removes api (dep_") || h.asked(http.MethodPost, "/deploy") != presses ||
		!regexp.MustCompile(`(?m)^dep_\w+\s+mail\s+waiting_for_deploy\b`).MatchString(r.stdout) || h.asked(http.MethodDelete, "") != deletes {
		t.Fatalf("%d %s\n%s\n%s", staged.code, staged.stderr, r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "get", "api").must(t, 0); !detailSays(r.stdout, "State", "live") {
		t.Fatalf("%s", r.stdout)
	}

	// pushed as what runs: nothing changes, and nothing is asked
	pushed["wheelmachine.toml"] = "build = \"npm ci\"\nstart = \"npm start\"\nport = 3000\n"
	h.api.ConfigRepo(repo, "", "fed4321", pushed)
	writeFiles(t, dir, pushed)
	if r := h.wm("", "deployments", "config", "apply", "shop").must(t, 0); r.stdout != "Nothing changes.\n" {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "config", "apply", "shop", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("%s", r.stdout)
	}
	// a deployment names its project
	if r := h.wm("", "deployments", "config", "apply", shop).must(t, 0); r.stdout != "Nothing changes.\n" {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	// a project built from no repository has nothing pushed to apply
	h.wm("", "deploy", aFolder(t), "--name", "site").must(t, 0)
	if r := h.wm("", "deployments", "config", "apply", "site", "--yes").must(t, 1); !strings.Contains(r.stderr, "site is built from no repository") {
		t.Fatalf("%s", r.stderr)
	}
}

// wm deploy of a folder whose wheelmachine.toml goes with it says its settings come from the file, and sends no guess of its own
// for what the file sets - no guess at all where the file says how it builds, starts and listens; what the file leaves out is
// read from the folder's files as for any folder. A flag that says otherwise than the file is refused, and a file with a problem
// deploys nothing. Until settings files open, a deploy is as it was.
func TestDeployOfAFolderWithTheFileSendsNoGuess(t *testing.T) {
	configOpen(t)
	fastDeploy(t)
	h := newHarness(t)
	guesses := func() int { return h.asked(http.MethodPost, "/v1/deployments/detect") }
	dir := aFolder(t)
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": "build = \"npm run build\"\nstart = \"node server.js\"\nport = 8080\n"})
	r := h.wm("", "deploy", dir, "--name", "shop").must(t, 0)
	if !strings.Contains(r.stderr, "Its settings come from wheelmachine.toml") || strings.Contains(r.stderr, "Start:") || strings.Contains(r.stderr, "Build:") || guesses() != 0 {
		t.Fatalf("%s", r.stderr)
	}
	added := h.api.DeployAdded()
	if len(added) != 1 || added[0].Name != "shop" || added[0].Build != "npm run build" || added[0].Start != "node server.js" || added[0].Port != 8080 ||
		!added[0].Source.Upload || len(h.api.DeployAsked()) != 0 {
		t.Fatalf("%+v", added)
	}
	id := addedID(t, r)
	if sent := h.api.DeployFiles(id); !slices.Contains(sent, "wheelmachine.toml") || !slices.Contains(sent, "index.js") || slices.Contains(sent, ".env") {
		t.Fatalf("%v", sent)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !detailSays(r.stdout, "State", "live") {
		t.Fatalf("%s", r.stdout)
	}
	// checked alone first, then as the service it adds to its project
	asked := h.api.ConfigAsked()
	if len(asked) != 2 || asked[0].DeployProject != "" || asked[1].DeployProject == "" || len(asked[1].Files) != 1 || asked[1].Files[0].Path != "wheelmachine.toml" {
		t.Fatalf("%+v", asked)
	}

	// a file that says only the port: the rest read from the folder's files, the port never guessed
	other := aFolder(t)
	writeFiles(t, other, map[string]string{"wheelmachine.toml": "port = 8080\n"})
	r = h.wm("", "deploy", other, "--name", "site").must(t, 0)
	if !strings.Contains(r.stderr, "Its settings come from wheelmachine.toml") || !strings.Contains(r.stderr, "Start: npm start") || strings.Contains(r.stderr, "Port:") ||
		guesses() != 1 {
		t.Fatalf("%s", r.stderr)
	}
	if site := h.api.DeployAdded()[1]; site.Start != "npm start" || site.Build != "npm ci" || site.Port != 8080 {
		t.Fatalf("%+v", site)
	}

	// a flag that says otherwise than the file: refused, and the project made for it taken away
	projects := h.asked(http.MethodDelete, "")
	r = h.wm("", "deploy", dir, "--name", "again", "--start", "node other.js").must(t, 2)
	if !strings.Contains(r.stderr, "start is set by wheelmachine.toml: change it there, or leave --start out") || len(h.api.DeployAdded()) != 2 ||
		h.asked(http.MethodDelete, "") != projects+1 {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deploy", dir, "--name", "same", "--port", "8080", "--no-wait").must(t, 0); !strings.Contains(r.stderr, "Its settings come from") {
		t.Fatalf("%s", r.stderr)
	}
	// a file with a problem: said, and nothing made
	made := h.asked(http.MethodPost, "/v1/deploy/projects")
	writeFiles(t, other, map[string]string{"wheelmachine.toml": "port = \"8080\"\n"})
	r = h.wm("", "deploy", other, "--name", "broken").must(t, 1)
	if !strings.Contains(r.stderr, "wheelmachine.toml:1:8: port is a number, such as 3000") || h.asked(http.MethodPost, "/v1/deploy/projects") != made {
		t.Fatalf("%s", r.stderr)
	}

	// until settings files open: guessed as before, and nothing said of the file
	deployConfigOpen = false
	checks := len(h.api.ConfigAsked())
	r = h.wm("", "deploy", dir, "--name", "closed").must(t, 0)
	if strings.Contains(r.stderr, "Its settings come from") || !strings.Contains(r.stderr, "Start: npm start") || len(h.api.ConfigAsked()) != checks {
		t.Fatalf("%s", r.stderr)
	}
	if asked := h.api.DeployAsked(); len(asked) != 1 || asked[0].Start != "npm start" || asked[0].Port != 3000 {
		t.Fatalf("%+v", asked)
	}
}

// wm deploy of a folder whose wheelmachine.toml says how it starts, a Dockerfile in its top folder beside its code: detect is asked
// as code, and it is built and started as code, what the file leaves out read from its files. A file that says nothing of how it
// builds or starts leaves it built from its Dockerfile, as detect says.
func TestAFileThatSaysHowItStartsBuildsCodeBesideADockerfileAsCode(t *testing.T) {
	configOpen(t)
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "node", Dockerfile: api.Ptr("Dockerfile"),
		Note: api.Ptr("Built from its Dockerfile. To build it as code instead, say how it builds or starts.")}
	h.api.Deploy.GuessAsCode = &api.DeployGuess{Object: "deploy_guess", Runtime: "node", Build: "npm ci", Start: "npm start", Port: 3000}
	detected := func(asCode bool) {
		t.Helper()
		seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/detect")
		if !ok || strings.Contains(string(seen.Body), `"as_code"`) != asCode || asCode && !strings.Contains(string(seen.Body), `"as_code":true`) {
			t.Fatalf("detect, as code %v: %v %s", asCode, ok, seen.Body)
		}
	}
	dir := aFolder(t)
	writeFiles(t, dir, map[string]string{"wheelmachine.toml": "start = \"node server.js\"\n", "Dockerfile": "FROM node:22\n"})
	h.wm("", "deploy", dir, "--name", "shop").must(t, 0)
	detected(true)
	other := aFolder(t)
	writeFiles(t, other, map[string]string{"wheelmachine.toml": "port = 8080\n", "Dockerfile": "FROM node:22\n"})
	h.wm("", "deploy", other, "--name", "site").must(t, 0)
	detected(false)
	added := h.api.DeployAdded()
	if len(added) != 2 || added[0].Dockerfile != "" || added[0].Build != "npm ci" || added[0].Start != "node server.js" || added[0].Port != 3000 ||
		added[1].Dockerfile != "Dockerfile" || added[1].Build != "" || added[1].Start != "" || added[1].Port != 8080 {
		t.Fatalf("%+v", added)
	}
}

// Until settings files open, nothing of them is in wm's help, their commands answer as commands that are not there, wm deploy says
// nothing of a folder's file, and wm deploy config deploys a folder called config, as it did.
func TestSettingsFilesAreHiddenUntilTheyOpen(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	for _, args := range [][]string{{"deployments", "-h"}, {"deploy", "-h"}} {
		if r := h.wm("", args...).must(t, 0); strings.Contains(r.stdout, "wheelmachine.toml") || strings.Contains(r.stdout, "deployments config") ||
			regexp.MustCompile(`(?m)^\s+config\s`).MatchString(r.stdout) {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	for _, args := range [][]string{{"deployments", "config", "check"}, {"deployments", "config", "-h"}, {"deployments", "config", "pull", "shop"}} {
		if r := h.wm("", args...).must(t, 2); !strings.Contains(r.stderr, `no command "config" in wm deployments`) {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	inCode(t, map[string]string{"config/package.json": `{"scripts":{"start":"node ."}}`, "config/index.js": "1", "config/wheelmachine.toml": "port = 8080\n"})
	r := h.wm("", "deploy", "config", "check").must(t, 2)
	if !strings.Contains(r.stderr, "too many words: check") || len(h.api.DeployAsked()) != 0 {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deploy", "config").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 1 || asked[0].Name != "config" || !asked[0].Source.Upload || asked[0].Port != 3000 ||
		strings.Contains(r.stderr, "Its settings come from") || len(h.api.ConfigAsked()) != 0 {
		t.Fatalf("%+v\n%s", asked, r.stderr)
	}

	// open: in the help, each command's help free of any machine
	configOpen(t)
	if r := h.wm("", "deployments", "-h").must(t, 0); !strings.Contains(r.stdout, "wm deployments config -h") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deploy", "-h").must(t, 0); !strings.Contains(r.stdout, "wheelmachine.toml") {
		t.Fatalf("%s", r.stdout)
	}
	runs := [][]string{{"deployments", "config", "-h"}, {"deploy", "config", "-h"}}
	for name := range deployConfigCommands {
		runs = append(runs, []string{"deployments", "config", name, "-h"})
	}
	for _, args := range runs {
		r := h.wm("", args...).must(t, 0)
		if machineWord.MatchString(r.stdout + r.stderr) {
			t.Fatalf("%v: %s", args, r.stdout)
		}
	}
	// a folder called config, as ./config
	h.wm("", "deploy", "./config", "--name", "config-2").must(t, 0)
	if r := h.wm("", "deploy", "config", "nope").must(t, 2); !strings.Contains(r.stderr, `no command "nope" in wm deployments config`) {
		t.Fatalf("%s", r.stderr)
	}
}
