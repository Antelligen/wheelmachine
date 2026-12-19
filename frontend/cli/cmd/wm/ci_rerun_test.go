// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// wm ci rerun runs a run that ended again - with --job, one job of it alone - and --watch follows the new run to its end; wm ci show
// says which run it runs again, the job, and each step kept as it ended there. A run the API does not know is said so.
func TestCIRerunRunsOneJobAgainAndShowsWhatItKept(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", State: "failed"})
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	old, job := "cir_1", "go test ./api"
	again := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", State: "running", RerunOf: &old, Job: &job}
	again.Steps.Total = 2
	ended := again
	ended.State, ended.Steps.Passed = "passed", 2
	ended.StepList = []struct {
		Step  string  `json:"step"`
		State string  `json:"state"`
		S     float64 `json:"s"`
		Phase string  `json:"phase"`
	}{{Step: "go test ./api", State: "passed", S: 1.5, Phase: "first"}, {Step: "go test ./web", State: "passed", S: 2, Phase: "kept"}}
	h.api.CISteps(again, ended)
	r := h.wm("", "ci", "rerun", "cir_1", "--job", "go test ./api", "--watch").must(t, 0)
	if !strings.Contains(r.stdout, "cir_2 passed: 2 passed, 0 failed of 2") {
		t.Fatalf("%s", r.stdout)
	}
	if asked := h.api.CIReruns(); len(asked) != 1 || asked[0] != (fakeapi.CIRerun{Run: "cir_1", Job: "go test ./api"}) {
		t.Fatalf("asked: %v", asked)
	}
	r = h.wm("", "ci", "show", "cir_2").must(t, 0)
	if !strings.Contains(r.stdout, "runs again") || !strings.Contains(r.stdout, "cir_1") || !strings.Contains(r.stdout, "go test ./api alone") ||
		!strings.Contains(r.stdout, "kept") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "ci", "rerun", "cir_9").must(t, 1); !strings.Contains(r.stderr, "no such CI run") {
		t.Fatalf("%s", r.stderr)
	}
}

// wm ci rerun --failed runs a GitHub workflow's run's failed legs again, with the legs that need them; wm ci show says the legs the
// new run kept as they ended, each with the attempt it ran in, and with --job the leg asked and the jobs that need it. --job and
// --failed are not given together.
func TestCIRerunRunsAWorkflowsFailedLegsAgainAndShowsThoseItKept(t *testing.T) {
	h := newHarness(t)
	commit, event, number, one, two := strings.Repeat("a", 40), "push", 4, 1, 2
	workflow := &api.CIRunWorkflow{Path: ".github/workflows/ci.yml", Name: "CI"}
	h.api.CIHeld(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "push", Commit: &commit, State: "failed",
		Workflow: workflow, Event: &event, Number: &number, Attempt: &one})
	old, failed, kept := "cir_1", "Its step Run make test failed.", "cij_1"
	again := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "push", Commit: &commit, State: "passed", RerunOf: &old,
		Workflow: workflow, Event: &event, Number: &number, Attempt: &two,
		Jobs: []api.CIJob{
			{ID: "cij_4", Key: "test", Name: "test (18)", State: "passed", Attempt: 1, ReusedFrom: &kept},
			{ID: "cij_5", Key: "test", Name: "test (20)", State: "passed", Attempt: 2},
			{ID: "cij_6", Key: "lint", Name: "lint", State: "passed", Attempt: 2},
		}}
	again.Steps.Total, again.Steps.Passed = 3, 3
	h.api.CISteps(again)
	r := h.wm("", "ci", "rerun", "cir_1", "--failed").must(t, 0)
	if !strings.Contains(r.stdout, "cir_2 begun: wm ci watch cir_2") {
		t.Fatalf("%s", r.stdout)
	}
	if asked := h.api.CIReruns(); len(asked) != 1 || asked[0] != (fakeapi.CIRerun{Run: "cir_1", Failed: true}) {
		t.Fatalf("asked: %v", asked)
	}
	r = h.wm("", "ci", "show", "cir_2").must(t, 0)
	if !strings.Contains(r.stdout, "attempt 2") || !strings.Contains(r.stdout, "kept as it ended in attempt 1") ||
		strings.Count(r.stdout, "kept as it ended") != 1 || strings.Contains(r.stdout, "the jobs that need it") {
		t.Fatalf("%s", r.stdout)
	}
	// (a leg asked: it and the jobs that need it)
	job, words := "test (20)", failed
	asked := again
	asked.Jobs = slices.Clone(again.Jobs)
	asked.ID, asked.Job, asked.State, asked.Jobs[1].State, asked.Jobs[1].Words = "cir_3", &job, "failed", "failed", &words
	h.api.CISteps(asked)
	h.wm("", "ci", "rerun", "cir_1", "--job", "test (20)").must(t, 0)
	r = h.wm("", "ci", "show", "cir_3").must(t, 0)
	if !strings.Contains(r.stdout, "test (20) and the jobs that need it, every other kept as it ended there") ||
		!strings.Contains(r.stdout, "kept as it ended in attempt 1") || !strings.Contains(r.stdout, failed) {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "ci", "rerun", "cir_1", "--failed", "--job", "lint").must(t, 2); !strings.Contains(r.stderr, "give --job or --failed, not both") {
		t.Fatalf("%s", r.stderr)
	}
	if n := len(h.api.CIReruns()); n != 2 {
		t.Fatalf("%d runs asked to run again", n)
	}
}
