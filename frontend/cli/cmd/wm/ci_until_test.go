// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A run's first failure is said the moment its step fails, while its other steps still run. wm ci watch --until failure ends
// there, with exit code 1, saying the failure and that the run goes on - and wm ci run, rerun and start with --watch do the same;
// wm ci watch with no --until follows it on to its end, as ever. --until is end or failure, and goes with --watch.
func TestCIWatchUntilFailureEndsAtTheFirstFailure(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	file, line, log := "tools/lint.sh", 3, "logs/lint.log"
	states := func(id string) (going, failing, ended api.CIRun) {
		going = api.CIRun{Object: "ci_run", ID: id, Repo: "acme/shop", Why: "api", State: "running"}
		going.Steps.Total = 3
		failing = going
		failing.Steps.Failed = 1
		failing.Failures = []api.CIFailure{{Step: "lint", File: &file, Line: &line, Words: "tools/lint.sh: line 3: not tidy", Log: &log}}
		ended = failing
		ended.State, ended.Steps.Passed = "failed", 2
		return going, failing, ended
	}
	going, failing, ended := states("cir_1")
	h.api.CIHeld(going, failing, ended)
	r := h.wm("", "ci", "watch", "cir_1", "--until", "failure").must(t, 1)
	if !strings.Contains(r.stdout, "FAIL lint at tools/lint.sh:3") || !strings.Contains(r.stdout, "not tidy") ||
		!strings.Contains(r.stdout, "cir_1 failed a step and still runs: wm ci watch cir_1 follows it to its end") ||
		strings.Contains(r.stdout, "cir_1 failed: ") {
		t.Fatalf("watched until its first failure: %s", r.stdout)
	}
	// (as JSON, the run as it was then: running, its failure in it)
	r = h.wm("", "--json", "ci", "watch", "cir_1", "--until", "failure").must(t, 1)
	var then api.CIRun
	if err := json.Unmarshal([]byte(r.stdout), &then); err != nil || then.State != "running" || len(then.Failures) != 1 {
		t.Fatalf("as JSON: %v %s", err, r.stdout)
	}
	// to its end, with no --until
	if r = h.wm("", "ci", "watch", "cir_1").must(t, 1); !strings.Contains(r.stdout, "cir_1 failed: 2 passed, 1 failed of 3") {
		t.Fatalf("watched to its end: %s", r.stdout)
	}

	// a run started, run again, and one started for a person, each followed until its first failure
	queued, failing2, ended2 := states("cir_2")
	queued.State = "queued"
	h.api.CISteps(queued, failing2, ended2)
	if r := h.wm("", "ci", "run", "acme/shop", "--branch", "main", "--watch", "--until", "failure").must(t, 1); !strings.Contains(r.stdout,
		"cir_2 failed a step and still runs") || !strings.Contains(r.stdout, "FAIL lint") {
		t.Fatalf("run: %s", r.stdout)
	}
	going3, failing3, ended3 := states("cir_3")
	h.api.CISteps(going3, failing3, ended3)
	if r := h.wm("", "ci", "rerun", "cir_1", "--watch", "--until", "failure").must(t, 1); !strings.Contains(r.stdout, "cir_3 failed a step and still runs") {
		t.Fatalf("rerun: %s", r.stdout)
	}
	waiting, failing4, ended4 := states("cir_4")
	waiting.State = "waiting"
	queued4 := waiting
	queued4.State = "queued"
	h.api.CIHeld(waiting, queued4, failing4, ended4)
	if r := h.wm("", "ci", "start", "cir_4", "--watch", "--until", "failure").must(t, 1); !strings.Contains(r.stdout, "cir_4 failed a step and still runs") {
		t.Fatalf("start: %s", r.stdout)
	}

	// --until is end or failure, and with --watch where a run is started
	for _, args := range [][]string{{"ci", "watch", "cir_1", "--until", "never"}, {"ci", "run", "acme/shop", "--branch", "main", "--until", "failure"},
		{"ci", "rerun", "cir_1", "--until", "failure"}, {"ci", "start", "cir_4", "--until", "failure"}} {
		if r := h.wm("", args...).must(t, 2); !strings.Contains(r.stderr, "--until") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if asked := len(h.api.CIAsked()); asked != 1 {
		t.Fatalf("runs asked for: %d", asked)
	}
}

// A run whose step failed, and which ended by the time it was read whole, is said as any end is: not as one that still runs.
func TestCIWatchUntilFailureSaysARunThatEndedMeanwhileAsItsEnd(t *testing.T) {
	h := newHarness(t)
	going := api.CIRun{Object: "ci_run", ID: "cir_9", Repo: "acme/shop", Why: "api", State: "running"}
	going.Steps.Total = 3
	failing := going
	failing.Steps.Failed = 1
	ended := failing
	ended.State, ended.Steps.Passed = "failed", 2
	var mu sync.Mutex
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		// (read first as it runs, the wait answers its failed step, and every read after it, its end)
		now := ended
		switch {
		case r.URL.Path == "/v1/ci/runs/cir_9/wait":
			now = failing
		case r.URL.Path == "/v1/ci/runs/cir_9" && reads == 0:
			now = going
		case r.URL.Path != "/v1/ci/runs/cir_9":
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/v1/ci/runs/cir_9" {
			reads++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(now)
	}))
	t.Cleanup(srv.Close)
	h.env[api.EnvBaseURL] = srv.URL
	r := h.wm("", "ci", "watch", "cir_9", "--until", "failure").must(t, 1)
	if strings.Contains(r.stdout, "still runs") || !strings.Contains(r.stdout, "cir_9 failed: 2 passed, 1 failed of 3") {
		t.Fatalf("a run that ended meanwhile: %s", r.stdout)
	}
}

// A Go test a change breaks can be said early, while its step still runs: wm ci watch says it plainly - its test, and that its
// step still runs and decides - and then the step's own failure when it comes. --until failure ends at that one, never at a
// failure said early: it fails no step, and its step may take it back - a test that failed beside others and passed run again
// alone, as a flaky test does - so the watch goes on past it, each wait told how many failures were seen.
func TestCIWatchSaysAFailureSaidEarlyAndUntilFailureEndsAtItsStepsOwn(t *testing.T) {
	h := newHarness(t)
	file, line, log := "calc/add_test.go", 12, "logs/go-test.log"
	going := api.CIRun{Object: "ci_run", ID: "cir_5", Repo: "acme/calc", Why: "api", State: "running"}
	going.Steps.Total = 3
	early := going
	early.Failures = []api.CIFailure{{Step: "go-test", File: &file, Line: &line, Words: "add_test.go:12: got 3, want 4", Early: true,
		Test: "TestAdd"}}
	failing := going
	failing.Steps.Failed = 1
	failing.Failures = []api.CIFailure{{Step: "go-test", File: &file, Line: &line, Words: "--- FAIL: TestAdd", Log: &log}}
	ended := failing
	ended.State, ended.Steps.Passed = "failed", 2
	waited := func(from int, failures string) bool {
		for _, raw := range h.api.CIWaits()[from:] {
			if q, err := url.ParseQuery(raw); err == nil && q.Get("since") != "" && q.Get("failures") == failures {
				return true
			}
		}
		return false
	}

	h.api.CIHeld(going, early, failing, ended)
	r := h.wm("", "ci", "watch", "cir_5", "--until", "failure").must(t, 1)
	saidEarly := strings.Index(r.stdout, "EARLY TestAdd failed in go-test at calc/add_test.go:12: its step still runs, and decides\n")
	saidFail := strings.Index(r.stdout, "FAIL go-test at calc/add_test.go:12\n")
	if saidEarly < 0 || saidFail < saidEarly || !strings.Contains(r.stdout, "got 3, want 4") || !strings.Contains(r.stdout, "--- FAIL: TestAdd") ||
		strings.Contains(r.stdout, "said a failure early") ||
		!strings.HasSuffix(r.stdout, "cir_5 failed a step and still runs: wm ci watch cir_5 follows it to its end\n") {
		t.Fatalf("until its first failed step, past the failure said early: %s", r.stdout)
	}
	if !waited(0, "1") {
		t.Fatalf("its wait after the failure said early was not told it: %v", h.api.CIWaits())
	}
	// (and shown as it stands, said early, while its step still runs)
	h.api.CIHeld(early)
	if r := h.wm("", "ci", "show", "cir_5").must(t, 0); !strings.Contains(r.stdout,
		"TestAdd failed in go-test at calc/add_test.go:12: its step still runs, and decides") || !strings.Contains(r.stdout, "failed early") {
		t.Fatalf("shown: %s", r.stdout)
	}
	h.api.CIHeld(going, early, failing, ended)
	r = h.wm("", "--json", "ci", "watch", "cir_5", "--until", "failure").must(t, 1)
	var then api.CIRun
	if err := json.Unmarshal([]byte(r.stdout), &then); err != nil || then.State != "running" || then.Steps.Failed != 1 ||
		len(then.Failures) != 1 || then.Failures[0].Early || then.Failures[0].Words != "--- FAIL: TestAdd" {
		t.Fatalf("as JSON: %v %s", err, r.stdout)
	}
	// (a failure said early that its step takes back, as it passes: --until failure follows the run to its end, which passed)
	passing := going
	passing.Steps.Passed = 1
	passed := going
	passed.State, passed.Steps.Passed = "passed", 3
	h.api.CIHeld(going, early, passing, passed)
	r = h.wm("", "ci", "watch", "cir_5", "--until", "failure").must(t, 0)
	if !strings.Contains(r.stdout, "EARLY TestAdd failed in go-test") || strings.Contains(r.stdout, "and still runs: wm ci watch") ||
		!strings.Contains(r.stdout, "cir_5 passed: 3 passed, 0 failed of 3") {
		t.Fatalf("until a failure, past one said early that its step took back: %s", r.stdout)
	}

	// to its end: said early, then its step's own failure, and the end
	h.api.CIHeld(going, early, failing, ended)
	from := len(h.api.CIWaits())
	r = h.wm("", "ci", "watch", "cir_5").must(t, 1)
	saidEarly = strings.Index(r.stdout, "EARLY TestAdd failed in go-test")
	saidFail = strings.Index(r.stdout, "FAIL go-test at calc/add_test.go:12\n")
	if saidEarly < 0 || saidFail < saidEarly || !strings.Contains(r.stdout, "--- FAIL: TestAdd") ||
		!strings.Contains(r.stdout, "cir_5 failed: 2 passed, 1 failed of 3") {
		t.Fatalf("to its end: %s", r.stdout)
	}
	if !waited(from, "1") {
		t.Fatalf("its wait after the failure said early was not told it: %v", h.api.CIWaits()[from:])
	}
}
