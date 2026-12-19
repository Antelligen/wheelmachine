package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// get_deployment_diagnosis reads why a deployment's newest failed run failed, from its runs and that run's log as the API gives
// them: the step it failed at, in plain words, the few lines of its log that say why, its cause, and one line on what to change -
// for each cause it knows; for one it does not, it says so, with the lines; and where none failed it says so, as an answer.

// What a run that failed said, and what the diagnosis is to read in it.
type diagnosisCase struct {
	name, step, failure, log string
	// the cause it names, a word its line on what to change holds (none for a cause it does not know), and a line of the log it
	// quotes ("": any)
	cause, fixHas, line string
}

// A run of each cause, in the words a run that failed so says.
var diagnosisCases = []diagnosisCase{
	{"nostart", "fetch", "Nothing in its code says how it starts: set its start command, then redeploy it.",
		"Cloning into 'app'...\nDone.\n", "no_start_command", "start", ""},
	{"port", "check", "Nothing answered on port 3000 within two minutes. Make the app listen on 0.0.0.0, port 3000: it is given the port as $PORT.",
		"> node server.js\nListening on http://127.0.0.1:8080\n", "not_listening", "0.0.0.0", "Listening on http://127.0.0.1:8080"},
	{"inside", "check", "Your app answers inside but not to visitors: make it listen on 0.0.0.0, not 127.0.0.1.",
		"> node server.js\nServer ready on localhost:3000\n", "not_listening", "$PORT", "Server ready on localhost:3000"},
	{"build", "build", `The build failed (exit 1). Its last lines: npm ERR! Missing script: "build"`,
		"> npm run build\nnpm ERR! Missing script: \"build\"\n", "build_error", "build", `npm ERR! Missing script: "build"`},
	{"memory", "build", "The build was stopped (exit 137), most often for running out of memory: choose a larger size. Its last lines: " +
		"FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory",
		"> next build\nFATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory\n", "out_of_memory", "memory",
		"FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory"},
	{"crash", "check", "Your app stopped as it started (exit 1). Its last lines: Error: Cannot find module 'express'",
		"> node server.js\nError: Cannot find module 'express'\n", "crash_on_start", "lines", "Error: Cannot find module 'express'"},
	{"image", "fetch", "The image could not be pulled (exit 1). Its last lines: manifest for acme/web:9.9 not found: manifest unknown",
		"Pulling acme/web:9.9\nmanifest for acme/web:9.9 not found: manifest unknown\n", "image_not_found", "tag",
		"manifest for acme/web:9.9 not found: manifest unknown"},
	{"signin", "fetch", "The registry refused the name and token it was given. Check them, then deploy it again.",
		"Pulling ghcr.io/acme/api:1.4\nunauthorized: authentication required\n", "registry_sign_in", "token", "unauthorized: authentication required"},
	{"health", "check", "It started, but its first page answers 404: the folder it serves has no index.html, or is not there.",
		"Serving dist\n", "health_check", "answer", ""},
	{"odd", "start", "Something nobody has seen before.", "step one\nstep two\nstep three\n", "unknown", "", "step three"},
}

// A deployment of its own made through the API, its first run ended failed at `step` with `failure`, its log `log`: each look
// takes a run a step on from machine, and a wait ends it at the step it is at.
func failedAt(t *testing.T, f *fakeapi.Server, c *api.Client, name, step, failure, log string) (string, string) {
	t.Helper()
	ctx := context.Background()
	f.Deploy.Fails, f.Deploy.Log = failure, log
	d, err := c.CreateDeployment(ctx, api.DeploymentCreate{Name: name, Source: api.DeploySourceCreate{URL: "https://github.com/acme/" + name},
		Start: "npm start", Port: 3000})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"machine", "fetch", "build", "start", "check", "open"} {
		if s == step {
			break
		}
		if _, err := c.GetDeployment(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	ended, err := c.WaitForDeployment(ctx, d.ID, time.Second)
	if err != nil || ended.Run == nil || ended.Run.State != "failed" || ended.Run.Step != step {
		t.Fatalf("%s did not fail at %s: %+v %v", name, step, ended, err)
	}
	return d.ID, ended.Run.ID
}

// The lines a diagnosis quotes, as strings.
func diagnosisLines(t *testing.T, got map[string]any) []string {
	t.Helper()
	raw, ok := got["lines"].([]any)
	if !ok {
		t.Fatalf("lines: %v", got)
	}
	var out []string
	for _, l := range raw {
		out = append(out, l.(string))
	}
	return out
}

func TestADiagnosisSaysWhyARunFailedAndWhatToChange(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	c, err := connectTo(f)()
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	first := map[string]string{}
	for i, x := range diagnosisCases {
		id, run := failedAt(t, f, c, x.name, x.step, x.failure, x.log)
		first[x.name] = run
		// by its name, and by its id
		for j, word := range []string{x.name, id} {
			isErr, got := s.tool(10*i+j+2, "get_deployment_diagnosis", map[string]any{"deployment": word})
			if isErr || got["deployment"] != id || got["run"] != run || got["failed"] != true || got["step"] != x.step || got["cause"] != x.cause ||
				got["failure"] != x.failure {
				t.Fatalf("%s: %v", x.name, got)
			}
			if stage, _ := got["stage"].(string); stage == "" || strings.Contains(strings.ToLower(stage), "machine") {
				t.Fatalf("%s: the stage is said plainly: %v", x.name, got["stage"])
			}
			lines := diagnosisLines(t, got)
			if len(lines) == 0 || len(lines) > 8 || x.line != "" && !slices.Contains(lines, x.line) {
				t.Fatalf("%s: lines %q", x.name, lines)
			}
			fix, _ := got["fix"].(string)
			switch {
			case x.fixHas == "" && (got["fix"] != nil || got["note"] == nil || got["note"] == ""):
				// (a cause it does not know: said so, and no line on what to change)
				t.Fatalf("%s: %v", x.name, got)
			case x.fixHas != "" && (!strings.Contains(fix, x.fixHas) || strings.Contains(fix, "\n") || strings.Contains(strings.ToLower(fix), "machine")):
				t.Fatalf("%s: what to change: %q", x.name, fix)
			}
		}
	}
	// a run named: an earlier one of its, read as it failed
	isErr, got := s.tool(200, "get_deployment_diagnosis", map[string]any{"deployment": "nostart", "run": first["nostart"]})
	if isErr || got["run"] != first["nostart"] || got["cause"] != "no_start_command" {
		t.Fatalf("%v", got)
	}

	// none failed: said so, as an answer
	f.Deploy.Fails, f.Deploy.Log = "", "built\n"
	ctx := context.Background()
	d, err := c.CreateDeployment(ctx, api.DeploymentCreate{Name: "fine", Source: api.DeploySourceCreate{URL: "https://github.com/acme/fine"}, Start: "npm start", Port: 3000})
	if err != nil {
		t.Fatal(err)
	}
	live, err := c.WaitForDeployment(ctx, d.ID, time.Second)
	if err != nil || live.State != api.DeployLive {
		t.Fatalf("%+v %v", live, err)
	}
	isErr, got = s.tool(201, "get_deployment_diagnosis", map[string]any{"deployment": "fine"})
	if note, _ := got["note"].(string); isErr || got["failed"] != false || got["run"] != nil || got["cause"] != nil || got["fix"] != nil || note == "" {
		t.Fatalf("%v", got)
	}
	// a run named that did not fail: said so too
	isErr, got = s.tool(202, "get_deployment_diagnosis", map[string]any{"deployment": "fine", "run": live.Run.ID})
	if note, _ := got["note"].(string); isErr || got["failed"] != false || got["run"] != live.Run.ID || got["cause"] != nil || note == "" {
		t.Fatalf("%v", got)
	}

	// what cannot be asked, told before anything is asked; a run that is not one of its, refused
	asked := len(f.Requests())
	for i, args := range []map[string]any{{}, {"deployment": ""}, {"deployment": "fine", "run": ""}} {
		isErr, got := s.tool(210+i, "get_deployment_diagnosis", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if len(f.Requests()) != asked {
		t.Fatal("something was asked")
	}
	isErr, got = s.tool(220, "get_deployment_diagnosis", map[string]any{"deployment": "fine", "run": first["nostart"]})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
		t.Fatalf("another deployment's run: %v", e)
	}
}

// Another account's deployment is no such thing to it, by its id or its name, as one never made.
func TestADiagnosisReachesNoOtherAccountsDeployment(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	c, err := connectTo(f)()
	if err != nil {
		t.Fatal(err)
	}
	id, _ := failedAt(t, f, c, "shop", "build", "The build failed (exit 1).", "npm ERR! oops\n")
	theirs := start(t, connectTo(fakeapi.New(t)))
	theirs.initialize("2025-11-25")
	for i, word := range []string{id, "shop"} {
		isErr, got := theirs.tool(2+i, "get_deployment_diagnosis", map[string]any{"deployment": word})
		if e := toolFailed(t, isErr, got); e["code"] != "not_found" || strings.Contains(fmt.Sprint(e), "npm ERR!") {
			t.Fatalf("%s: %v", word, e)
		}
	}
}

// It only reads, what strangers can write - a run's failure quotes the app's log - and says to read it as data.
func TestTheDiagnosisToolOnlyReadsAndSaysItsLinesAreData(t *testing.T) {
	deployOpenHere(t)
	s := start(t, connectTo(fakeapi.New(t)))
	s.initialize("2025-11-25")
	for _, raw := range ok(t, s.request(2, "tools/list", nil))["tools"].([]any) {
		tl := raw.(map[string]any)
		if tl["name"] != "get_deployment_diagnosis" {
			continue
		}
		ann := tl["annotations"].(map[string]any)
		props := tl["inputSchema"].(map[string]any)["properties"].(map[string]any)
		description := tl["description"].(string)
		if ann["readOnlyHint"] != true || ann["destructiveHint"] != false || ann["openWorldHint"] != true || props["deployment"] == nil ||
			props["run"] == nil || len(props) != 2 || !strings.Contains(description, deployFailureIsData) ||
			strings.Contains(strings.ToLower(description), "machine") {
			t.Fatalf("%v", tl)
		}
		return
	}
	t.Fatal("get_deployment_diagnosis is not listed")
}
