package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// --before-start, a deployment's command run once before each new version starts: sent as it is made - trimmed - and with a
// service added to a project; its step said as the run comes to it, and among the run's steps between its build and its
// start; shown by get while it has one; changed in place of the one it has, "" taking it off, each sent as it is; with --stage
// it waits for wm deployments apply in words that never say it; what the API refuses is said in its words; and the flag is in
// the help of both.
func TestDeploymentsBeforeStart(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	r := h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--before-start", "  npm run migrate ").must(t, 0)
	if asked := h.api.DeployAsked(); len(asked) != 1 || asked[0].BeforeStart != "npm run migrate" {
		t.Fatalf("%+v", asked)
	}
	if !strings.Contains(r.stderr, "Running its command before it starts...") || !detailSays(r.stdout, "Command before it starts", "npm run migrate") ||
		!strings.Contains(r.stdout, "build 1s, before start 1s, start 1s") || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	var d api.Deployment
	shown := func() *string {
		t.Helper()
		if r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil {
			t.Fatalf("%s", r.stdout)
		}
		return d.BeforeStart
	}
	if c := shown(); c == nil || *c != "npm run migrate" {
		t.Fatalf("%v", c)
	}
	patched := func() string {
		t.Helper()
		seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID)
		if !ok {
			t.Fatal("nothing changed")
		}
		return strings.TrimSpace(string(seen.Body))
	}
	// changed in place of the one it has, and shown
	r = h.wm("", "deployments", "set", "shop", "--before-start", "python manage.py migrate --noinput").must(t, 0)
	if patched() != `{"before_start":"python manage.py migrate --noinput"}` ||
		!detailSays(r.stdout, "Command before it starts", "python manage.py migrate --noinput") {
		t.Fatalf("%s %s", patched(), r.stdout)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !detailSays(r.stdout, "Command before it starts", "python manage.py migrate --noinput") {
		t.Fatalf("%s", r.stdout)
	}
	// taken off with "" - spaces alone among them: sent as "", and no longer shown, nor run
	for _, none := range []string{"", "   "} {
		r := h.wm("", "deployments", "set", "shop", "--before-start", none).must(t, 0)
		if patched() != `{"before_start":""}` || shown() != nil || strings.Contains(r.stdout, "Command before it starts") {
			t.Fatalf("%q: %s %s", none, patched(), r.stdout)
		}
		h.wm("", "deployments", "set", "shop", "--before-start", "npm run migrate").must(t, 0)
	}
	h.wm("", "deployments", "set", "shop", "--before-start", "").must(t, 0)
	r = h.wm("", "deployments", "redeploy", "shop").must(t, 0)
	if strings.Contains(r.stderr, "before it starts") || strings.Contains(r.stdout, "before start") || !strings.Contains(r.stdout, "build 1s, start 1s") {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	// what the API refuses, in its words
	if r := h.wm("", "deployments", "set", "shop", "--before-start", strings.Repeat("y", 4097)).must(t, 1); !strings.Contains(r.stderr,
		"before_start is a command of at most 4096 bytes") {
		t.Fatalf("%s", r.stderr)
	}
	if shown() != nil {
		t.Fatalf("changed: %v", *d.BeforeStart)
	}
	// kept to wait, in words that never say it, and applied
	h.wm("", "deployments", "set", "shop", "--stage", "--before-start", "npm run migrate").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+text(d.DeployProject)+"/services/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"before_start":"npm run migrate"}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	var list []api.DeployChange
	if r := h.wm("", "deployments", "changes", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil || len(list) != 1 ||
		text(list[0].Field) != "before_start" || list[0].Before != "" || list[0].After != "npm run migrate" ||
		list[0].Words != "Command before it starts: none → set" {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "changes", "shop").must(t, 0); !strings.Contains(r.stdout, "Command before it starts: none → set") ||
		strings.Contains(r.stdout, "migrate") {
		t.Fatalf("%s", r.stdout)
	}
	if shown() != nil {
		t.Fatalf("changed before apply: %v", *d.BeforeStart)
	}
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	if c := shown(); c == nil || *c != "npm run migrate" {
		t.Fatalf("applied: %v", c)
	}
	// a service added to a project, with one
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./api", "--port", "8080", "--before-start", "./api migrate").must(t, 0)
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].BeforeStart != "./api migrate" {
		t.Fatalf("%+v", added)
	}
	// said in the help of both, in its own words (up to the next flag's)
	for _, cmd := range [][]string{{"deploy", "-h"}, {"deployments", "set", "-h"}} {
		help := strings.Join(strings.Fields(h.wm("", cmd...).must(t, 0).stdout), " ")
		at := strings.Index(help, "--before-start command ")
		if at < 0 {
			t.Fatalf("%v: no --before-start: %s", cmd, help)
		}
		own := help[at:]
		if next := strings.Index(own[2:], " --"); next >= 0 {
			own = own[:next+2]
		}
		if !strings.Contains(own, "run once before each new version starts, such as a migration") || machineWord.MatchString(own) {
			t.Fatalf("%v: %s", cmd, own)
		}
	}
	if help := strings.Join(strings.Fields(h.wm("", "deployments", "set", "-h").must(t, 0).stdout), " "); !strings.Contains(help, `"" for none`) ||
		!strings.Contains(help, "--before-start among them") {
		t.Fatalf("%s", help)
	}
	// and its step named so that it is not read as a time: "before 3s"
	if stepName(api.DeployStepBefore) != "before start" || stepName(api.DeployStepMachine) != "prepare" || stepName("build") != "build" {
		t.Fatal(stepName(api.DeployStepBefore))
	}
}
