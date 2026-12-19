// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci runs says where a run was much slower than its usual, and that usual; wm ci show says by how much, and the step that grew
// the most; a run that was not says nothing of it. wm ci set --alert-slow turns its alert off, asking for it alone.
func TestCISaysASlowRunAndSetsItsAlert(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"},
		Alerts: &api.CIAlerts{CantStart: true, To: "pusher", Failed: true, Fixed: true, Slow: true, Email: true, Folded: true}})
	usual, took := 48.0, 130.0
	quick := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "push", State: "passed"}
	quick.Timings.TotalS = &usual
	h.api.CISteps(quick)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	step, more := "go test ./api", int64(70_000)
	slow := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "push", State: "passed",
		Slow: &api.CISlow{UsualMS: 48_000, TookMS: 130_000, Step: &step, StepMoreMS: &more}}
	slow.Timings.TotalS = &took
	h.api.CISteps(slow)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("b", 40)).must(t, 0)

	r := h.wm("", "ci", "runs").must(t, 0)
	seen := 0
	for _, line := range strings.Split(r.stdout, "\n") {
		switch {
		case strings.HasPrefix(line, "cir_2"):
			seen++
			if !strings.Contains(line, "130.0s (slow: usual 48.0s)") {
				t.Errorf("the slow run: %q", line)
			}
		case strings.HasPrefix(line, "cir_1"):
			seen++
			if strings.Contains(line, "slow") {
				t.Errorf("a run that was not slow: %q", line)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("runs: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "cir_2").must(t, 0); !strings.Contains(r.stdout, "slower than usual") ||
		!strings.Contains(r.stdout, "2 min 10 s, where it takes 48 s; go test ./api took 1 min 10 s more") {
		t.Fatalf("show, slow: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "cir_1").must(t, 0); strings.Contains(r.stdout, "slower") {
		t.Fatalf("show, not slow: %s", r.stdout)
	}

	r = h.wm("", "ci", "set", "acme/shop", "--alert-slow", "off").must(t, 0)
	if !strings.Contains(r.stdout, "failed, fixed, can't start, to the person who pushed") {
		t.Fatalf("its alerts, slow off: %s", r.stdout)
	}
	p := h.api.CIPatches()
	if len(p) != 1 || len(p[0].Body) != 1 {
		t.Fatalf("asked: %+v", p)
	}
	if al, _ := p[0].Body["alerts"].(map[string]any); len(al) != 1 || al["slow"] != false {
		t.Fatalf("slow off, asked: %+v", p[0].Body)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--alert-slow", "maybe").must(t, 2); !strings.Contains(r.stderr, "--alert-slow is on or off") {
		t.Fatalf("neither on nor off: %s", r.stderr)
	}
}
