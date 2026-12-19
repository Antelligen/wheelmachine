// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci workflows lists a repository's GitHub workflow files as Wheelflow reads them, by its path or its id: what of them runs
// here, each file's events with their filters - one Wheelflow does not hear so marked - its problems at their lines, the secrets
// its runs are not given, and each check its jobs make, by the name GitHub gives it, with whether it runs here or why not; a file
// with a problem shows no check, as GitHub runs none of it. --commit reads them at a commit, --quiet lists the files alone, and
// --json says the API's answer.
func TestCIWorkflowsSaysWhatRunsHereAndWhy(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	one, two := 1, 2
	mac := "Runs on macOS, which Wheelflow does not have. Not run here."
	h.api.CIWorkflows("ci_1", api.CIWorkflows{Object: "ci_workflows", CIRepo: "ci_1",
		Words: "Wheelflow reads these files and does not run them here yet: the checks it finds in the repository run instead.",
		Workflows: []api.CIWorkflow{
			{Path: ".github/workflows/bad.yml", Name: ".github/workflows/bad.yml",
				Problems: []api.CIWorkflowProblem{{Line: 3, Words: "`runs-on` is missing in job build."}},
				Jobs:     []api.CIWorkflowJob{{Key: "build", Name: "build", Legs: &one, Checks: []api.CIWorkflowCheck{{Name: "build"}}}}},
			{Path: ".github/workflows/ci.yml", Name: "CI", Valid: true,
				Triggers: []api.CIWorkflowTrigger{{Event: "push", Heard: true, Branches: []string{"main", "release/**"}},
					{Event: "pull_request", Heard: true, Types: []string{"opened", "synchronize", "reopened"}},
					{Event: "schedule", Words: "Wheelflow does not hear schedule yet."}},
				Jobs: []api.CIWorkflowJob{
					{Key: "test", Name: "test", Legs: &two, RunsHere: true, Words: "Some of its legs are not run here: each one's check says why.",
						Checks: []api.CIWorkflowCheck{{Name: "test (ubuntu-24.04)", RunsHere: true}, {Name: "test (macos-14)", Words: mac}}},
					{Key: "lint", Name: "lint", Words: "Its matrix is an expression, which Wheelflow does not work out yet. Not run here."}},
				SecretsMissing: []string{"NPM_TOKEN"},
				Inputs: []api.CIWorkflowInput{{Name: "environment", Type: "choice", Required: true, Options: []string{"staging", "production"}},
					{Name: "dry", Type: "boolean", Default: "true"}}},
		}})

	r := h.wm("", "ci", "workflows", "acme/shop").must(t, 0)
	for _, want := range []string{"does not run them here yet", ".github/workflows/ci.yml", "CI", "push (branches main release/**)",
		"pull_request, schedule (not heard here yet)", "secrets not given", "NPM_TOKEN", "environment: choice of staging, production, required",
		"dry: boolean, default true", "CHECK", "RUNS HERE", "test (ubuntu-24.04)",
		"test (macos-14)", mac, "does not work out yet", ".github/workflows/bad.yml", "line 3", "`runs-on` is missing in job build.",
		"GitHub runs no workflow file with a problem"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	// (the file with a problem shows no check of its own)
	if _, after, _ := strings.Cut(r.stdout, "bad.yml"); strings.Contains(strings.SplitN(after, "file:", 2)[0], "CHECK") {
		t.Fatalf("a file GitHub runs none of shows its checks:\n%s", r.stdout)
	}

	if r := h.wm("", "ci", "workflows", "ci_1", "--quiet").must(t, 0); r.stdout != ".github/workflows/bad.yml\n.github/workflows/ci.yml\n" {
		t.Fatalf("%q", r.stdout)
	}
	sha := strings.Repeat("ab", 20)
	r = h.wm("", "ci", "workflows", "ci_1", "--commit", strings.ToUpper(sha), "--json").must(t, 0)
	for _, want := range []string{`"commit": "` + sha + `"`, `"secrets_missing": [`, `"runs_here": false`, `"legs": null`} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if r := h.wm("", "ci", "workflows").must(t, 2); !strings.Contains(r.stderr, "which repository") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "ci", "workflows", "acme/other").must(t, 2); !strings.Contains(r.stderr, "no repository acme/other") {
		t.Fatalf("%s", r.stderr)
	}
}

// wm ci run --workflow asks for one of a repository's GitHub workflow files run alone, at a commit or a branch's newest, and says
// its run - the workflow and its number - and refuses it beside where changes are, a stack or --only-reached.
func TestCIRunsAWorkflowAlone(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	commit, event, title, number, attempt := strings.Repeat("a", 40), "push", "CI", 4, 1
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "api", Commit: &commit, State: "queued",
		Workflow: &api.CIRunWorkflow{Path: ".github/workflows/ci.yml", Name: "CI"}, Event: &event, Title: &title, Number: &number,
		Attempt: &attempt})
	r := h.wm("", "ci", "run", "acme/shop", "--workflow", "ci.yml", "--branch", "main").must(t, 0)
	if !strings.Contains(r.stdout, "cir_1 begun, CI (.github/workflows/ci.yml), run 4: wm ci watch cir_1") {
		t.Fatalf("%s", r.stdout)
	}
	asked := h.api.CIAsked()
	if len(asked) != 1 || asked[0].Workflow != "ci.yml" || asked[0].Branch != "main" || asked[0].Machine != "" || asked[0].Folder != "" {
		t.Fatalf("asked: %+v", asked)
	}
	for _, args := range [][]string{{"--stack", "12"}, {"--only-reached"}, {"--machine", "m_01jbother00000000000000000"}, {"--path", "."},
		{"--folder", "work/shop"}} {
		r := h.wm("", append([]string{"ci", "run", "acme/shop", "--workflow", "ci.yml"}, args...)...).must(t, 2)
		if !strings.Contains(r.stderr, "--workflow") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if n := len(h.api.CIAsked()); n != 1 {
		t.Fatalf("%d runs asked for", n)
	}
}

// wm ci run --workflow with --input runs it by hand, as GitHub's Run workflow does, given each input as name=value - and with
// --by-hand alone, each input its default - and wm ci show says the inputs a run was given. --input without --workflow, one not
// name=value, or one given twice is refused.
func TestCIRunsAWorkflowByHandWithItsInputs(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	commit, event, title, number, attempt := strings.Repeat("a", 40), "workflow_dispatch", "Deploy", 2, 1
	run := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "api", Commit: &commit, State: "queued",
		Workflow: &api.CIRunWorkflow{Path: ".github/workflows/deploy.yml", Name: "Deploy"}, Event: &event, Title: &title, Number: &number,
		Attempt: &attempt, Inputs: map[string]any{"environment": "staging", "dry": true, "replicas": 3}}
	h.api.CISteps(run)
	h.wm("", "ci", "run", "acme/shop", "--workflow", "deploy.yml", "--input", "environment=staging", "--input", "replicas=3").must(t, 0)
	run.ID = "cir_2"
	h.api.CISteps(run)
	h.wm("", "ci", "run", "acme/shop", "--workflow", "deploy.yml", "--by-hand").must(t, 0)
	asked := h.api.CIAsked()
	if len(asked) != 2 || asked[0].Workflow != "deploy.yml" || len(asked[0].Inputs) != 2 || asked[0].Inputs["environment"] != "staging" ||
		asked[0].Inputs["replicas"] != "3" || asked[1].Inputs == nil || len(asked[1].Inputs) != 0 {
		t.Fatalf("asked: %+v", asked)
	}
	r := h.wm("", "ci", "show", "cir_1").must(t, 0)
	for _, want := range []string{"workflow_dispatch", "dry = true", "environment = staging", "replicas = 3"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	for _, c := range []struct {
		args  []string
		words string
	}{
		{[]string{"--input", "environment=staging"}, "--input and --by-hand run a workflow file by hand: give --workflow, the file"},
		{[]string{"--workflow", "deploy.yml", "--input", "environment"}, "--input is name=value"},
		{[]string{"--workflow", "deploy.yml", "--input", "a=1", "--input", "a=2"}, "--input a is given twice: give it once"},
	} {
		if r := h.wm("", append([]string{"ci", "run", "acme/shop"}, c.args...)...).must(t, 2); !strings.Contains(r.stderr, c.words) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}
	if n := len(h.api.CIAsked()); n != 2 {
		t.Fatalf("%d runs asked for", n)
	}
}

// wm ci log prints the end of a step's log, passed or failed: with no --step, the run's first failure's; with --job alone, in a
// workflow's run, that leg's first failed step's, by its number - the leg by its name or its id; with --step, the step it names, by
// its name in the run's failures or in its job - one that passed as one that failed. A job of many legs, a job the run has not, a
// job alone with no failed step, a step with no log kept and a run with no failure are refused, each saying so; --json says the
// log with its step. wm ci watch of a workflow's run lists its legs at its end, those that failed first, and says how its first
// failed step's log is read.
func TestCILogReadsAFailedStepsLog(t *testing.T) {
	h := newHarness(t)
	commit, event, number, attempt := strings.Repeat("a", 40), "push", 4, 1
	file, line, words := "b/b.go", 5, "Its step Run make test failed: Double is wrong (b/b.go:5)."
	h.api.CIHeld(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "push", Commit: &commit, State: "failed",
		Workflow: &api.CIRunWorkflow{Path: ".github/workflows/ci.yml", Name: "CI"}, Event: &event, Number: &number, Attempt: &attempt,
		Failures: []api.CIFailure{{Step: "test (18) / Run make test", File: &file, Line: &line, Words: "Double is wrong"}},
		Jobs: []api.CIJob{
			{ID: "cij_2", Key: "lint", Name: "lint", State: "passed", Steps: []api.CIJobStep{{Number: 1, Name: "Set up job", State: "passed"}}},
			{ID: "cij_1", Key: "test", Name: "test (18)", State: "failed", Words: &words,
				Steps: []api.CIJobStep{{Number: 1, Name: "Set up job", State: "passed"}, {Number: 2, Name: "Run make test", State: "failed", Words: &words}}},
			{ID: "cij_3", Key: "test", Name: "test (20)", State: "passed"},
		}})
	h.api.CIHeld(api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "push", Commit: &commit, State: "passed"})
	const log = "go test ./...\n--- FAIL: TestDouble\n##[error]Process completed with exit code 2.\n"
	for _, at := range [][2]string{{"", "test (18) / Run make test"}, {"test (18)", "2"}, {"cij_1", "2"}, {"test (18)", "Run make test"}} {
		h.api.CILog("cir_1", at[0], at[1], log)
	}
	for _, args := range [][]string{{}, {"--job", "test (18)"}, {"--job", "cij_1"}, {"--step", "test (18) / Run make test"},
		{"--job", "test (18)", "--step", "Run make test"}, {"--job", "test (18)", "--step", "2"}} {
		if r := h.wm("", append([]string{"ci", "log", "cir_1"}, args...)...).must(t, 0); r.stdout != log {
			t.Fatalf("%v: %q", args, r.stdout)
		}
	}
	// a step that passed, as one that failed
	const setUp = "Current runner version: '2.330.0'\nRunner Image: ubuntu-24.04\n"
	h.api.CILog("cir_1", "lint", "1", setUp)
	if r := h.wm("", "ci", "log", "cir_1", "--job", "lint", "--step", "1").must(t, 0); r.stdout != setUp {
		t.Fatalf("a step that passed: %q", r.stdout)
	}
	r := h.wm("", "ci", "log", "cir_1", "--job", "test (18)", "--json").must(t, 0)
	for _, want := range []string{`"job": "test (18)"`, `"step": "2"`, `"run": "cir_1"`, `"log": "go test ./...\n--- FAIL: TestDouble\n`} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	for _, c := range []struct {
		args  []string
		code  int
		words string
	}{
		{[]string{"cir_1", "--job", "test"}, 2, `its job test has 2 legs: say which with --job, by its name, such as "test (18)"`},
		{[]string{"cir_1", "--job", "nope"}, 1, "no job nope in cir_1: wm ci show cir_1 lists its jobs"},
		{[]string{"cir_1", "--job", "lint"}, 1, "no step of lint failed: say which step's log to read with --step, by its number or its name"},
		{[]string{"cir_1", "--step", "lint / Run make lint"}, 1, "no log of it was kept"},
		{[]string{"cir_2"}, 1, "no step of cir_2 failed: say which step's log to read with --step"},
		{nil, 2, "which run"},
	} {
		if r := h.wm("", append([]string{"ci", "log"}, c.args...)...).must(t, c.code); !strings.Contains(r.stderr, c.words) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}

	r = h.wm("", "ci", "watch", "cir_1").must(t, 1)
	failed, passed := strings.Index(r.stdout, "test (18)  "), strings.Index(r.stdout, "lint  ")
	if !strings.Contains(r.stdout, "FAIL test (18) / Run make test at b/b.go:5") || !strings.Contains(r.stdout, "JOB") || failed < 0 ||
		passed < failed || !strings.Contains(r.stdout, "the end of its first failed step's log: wm ci log cir_1") {
		t.Fatalf("%s", r.stdout)
	}
}
