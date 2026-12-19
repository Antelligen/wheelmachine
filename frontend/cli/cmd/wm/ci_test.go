package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci run checks a machine's change in a repository named by its path, and --watch follows it: each failure said once, with
// its file and line, as it comes, and the run's end with where its kept machine is - exit code 1, as it did not pass.
func TestCIRunOnAMachinesChangeIsWatchedToItsEnd(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	file, line, first, total, kept := "test/sum.test.js", 12, 2.4, 9.8, "m_kept"
	running := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", State: "running"}
	running.Steps.Total = 3
	failing := running
	failing.Steps.Failed, failing.Steps.Reused = 1, 1
	failing.Failures = []api.CIFailure{{Step: "test test/sum.test.js", File: &file, Line: &line, Words: "Expected 3, got 4"}}
	ended := failing
	ended.State, ended.Steps.Passed, ended.Machine = "failed", 1, &kept
	ended.Timings.FirstFailureS, ended.Timings.TotalS = &first, &total
	h.api.CISteps(running, failing, ended)
	m := h.api.AddMachine("builder", "running")
	r := h.wm("", "ci", "run", "acme/shop", "--machine", "builder", "--watch").must(t, 1)
	if strings.Count(r.stdout, "FAIL test test/sum.test.js at test/sum.test.js:12") != 1 || !strings.Contains(r.stdout, "Expected 3, got 4") ||
		!strings.Contains(r.stdout, "cir_1 failed: 1 passed, 1 failed, 1 reused of 3 in 9.8s (first failure 2.4s)") {
		t.Fatalf("%s", r.stdout)
	}
	if asked := h.api.CIAsked(); len(asked) != 1 || asked[0].CIRepo != "ci_1" || asked[0].Machine != m.ID {
		t.Fatalf("asked: %+v", asked)
	}
	if r := h.wm("", "ci", "run", "acme/other").must(t, 2); !strings.Contains(r.stderr, "no repository acme/other is set up for CI") {
		t.Fatalf("%s", r.stderr)
	}
}
