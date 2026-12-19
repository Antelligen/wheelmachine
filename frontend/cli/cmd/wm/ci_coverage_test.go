// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci show says how much of the code a run's tests ran, where its steps wrote coverage reports, and nothing of it where they
// wrote none.
func TestCIShowSaysARunsCoverage(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	p := 71.3
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", State: "passed", CoveragePercent: &p})
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	if r := h.wm("", "ci", "show", "cir_1").must(t, 0); !strings.Contains(r.stdout, "coverage") || !strings.Contains(r.stdout, "71.3%") {
		t.Fatalf("%s", r.stdout)
	}
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", State: "passed"})
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("b", 40)).must(t, 0)
	if r := h.wm("", "ci", "show", "cir_2").must(t, 0); strings.Contains(r.stdout, "coverage") {
		t.Fatalf("%s", r.stdout)
	}
}
