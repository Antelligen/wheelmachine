// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A run whose change reached no step says so: wm ci runs says "nothing to test" where it counts a run's steps, and wm ci show
// says its words, with the files its change changed; a run that ran its steps counts them as ever.
func TestCISaysARunWithNothingToTest(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	words, took := "Nothing to test: the change reaches no step (README.md)", 0.04
	nothing := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "push", State: "passed", Words: &words}
	nothing.Timings.TotalS = &took
	h.api.CISteps(nothing)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	ran := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "push", State: "passed"}
	ran.Steps.Total, ran.Steps.Passed = 2, 2
	h.api.CISteps(ran)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("b", 40)).must(t, 0)

	r := h.wm("", "ci", "runs").must(t, 0)
	seen := 0
	for _, line := range strings.Split(r.stdout, "\n") {
		switch {
		case strings.HasPrefix(line, "cir_1"):
			seen++
			if !strings.Contains(line, "nothing to test") || strings.Contains(line, "0 passed") {
				t.Errorf("the run with nothing to test: %q", line)
			}
		case strings.HasPrefix(line, "cir_2"):
			seen++
			if !strings.Contains(line, "2 passed, 0 failed") || strings.Contains(line, "nothing") {
				t.Errorf("a run of its steps: %q", line)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("runs: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "cir_1").must(t, 0); !strings.Contains(r.stdout, "said") || !strings.Contains(r.stdout, words) {
		t.Fatalf("show, nothing to test: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "cir_2").must(t, 0); strings.Contains(r.stdout, "Nothing to test") || strings.Contains(r.stdout, "said") {
		t.Fatalf("show, its steps run: %s", r.stdout)
	}
}
