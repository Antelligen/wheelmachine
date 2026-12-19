// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci show says what a run waits for as it waits to start - why, how many times its copy was asked for and when next, how many
// runs are ahead of it, and until when at most - and once it started, how long it waited, apart from its copy's making; nothing of
// a wait where it waited for none (#1029).
func TestCIShowSaysWhatARunWaitsForAndHowLongItWaited(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	why := "No host could take it just then."
	next := time.Date(2026, 12, 15, 16, 52, 10, 0, time.UTC)
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", State: "running", Waiting: &api.CIWaiting{For: "copy",
		Since: next.Add(-14 * time.Minute), Why: &why, Tries: 3, NextTryAt: &next, Until: next.Add(106 * time.Minute)}})
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	r := h.wm("", "ci", "show", "cir_1").must(t, 0)
	if want := "for its copy: No host could take it just then (asked 3 times; next at 16:52:10 UTC; until 18:38 UTC at most)"; !strings.Contains(r.stdout, want) {
		t.Fatalf("no %q in: %s", want, r.stdout)
	}

	ran := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", State: "passed"}
	copyS, waitedS := 6.5, 902.0
	ran.Timings.CopyS, ran.Timings.WaitedS = &copyS, &waitedS
	h.api.CISteps(ran)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("b", 40)).must(t, 0)
	r = h.wm("", "ci", "show", "cir_2").must(t, 0)
	if !strings.Contains(r.stdout, "6.5s") || !strings.Contains(r.stdout, "waited to start") || !strings.Contains(r.stdout, "902.0s") ||
		strings.Contains(r.stdout, "waiting ") {
		t.Fatalf("its copy's making and its wait apart, nothing said of a wait now: %s", r.stdout)
	}

	atOnce := api.CIRun{Object: "ci_run", ID: "cir_3", Repo: "acme/shop", State: "passed"}
	none := 0.0
	atOnce.Timings.CopyS, atOnce.Timings.WaitedS = &copyS, &none
	h.api.CISteps(atOnce)
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("c", 40)).must(t, 0)
	if r = h.wm("", "ci", "show", "cir_3").must(t, 0); strings.Contains(r.stdout, "waited to start") {
		t.Fatalf("a run that started at once said to wait: %s", r.stdout)
	}

	// each wait, in words
	ahead := "runs of its repository ahead of it wait for theirs"
	again := "its copy could not be made: Its host took longer than 1 s to make it."
	fork := "This pull request comes from a fork, and its author is new to the repository, so its checks wait for a person to start them."
	for _, c := range []struct {
		w    api.CIWaiting
		want string
	}{
		{api.CIWaiting{For: "worker", Until: next}, "for its worker to be ready (until 16:52 UTC at most)"},
		{api.CIWaiting{For: "turn", Why: &ahead, Ahead: 2, Until: next}, "its turn for its copy: runs of its repository ahead of it wait for theirs " +
			"(2 ahead of it; until 16:52 UTC at most)"},
		{api.CIWaiting{For: "copy", Why: &why, Tries: 1, NextTryAt: &next, Until: next.Add(2 * time.Hour)}, "for its copy: No host could take " +
			"it just then (asked once; next at 16:52:10 UTC; until 18:52 UTC at most)"},
		{api.CIWaiting{For: "again", Why: &again, Tries: 2, NextTryAt: &next, Until: next}, "to start again: its copy could not be made: Its host " +
			"took longer than 1 s to make it (started again 2 times; next at 16:52:10 UTC; until 16:52 UTC at most)"},
		{api.CIWaiting{For: "person", Why: &fork, Since: next, Until: next.Add(30 * 24 * time.Hour)}, "for a person to start it: This pull " +
			"request comes from a fork, and its author is new to the repository, so its checks wait for a person to start them (until " +
			"16:52 UTC, 14 Jan at most)"},
		{api.CIWaiting{For: "something new", Until: next}, "something new (until 16:52 UTC at most)"},
	} {
		if got := ciWaitingSaid(c.w); got != c.want {
			t.Fatalf("%+v: %q, not %q", c.w, got, c.want)
		}
	}
}

// wm ci days says how many runs waited for their copies, and for how long in all, where any did; nothing of it where none did.
func TestCIDaysSaysHowManyRunsWaitedForTheirCopies(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	none := map[string]int{}
	day := api.CIDayCounts{Runs: 4, Passed: 4, ErrorCauses: none, StartedAgainCauses: none, WaitedForCopy: 2, WaitedForCopyS: 130}
	h.api.CIDaysHeld("ci_1", api.CIDays{Object: "ci_days", CIRepo: "ci_1", Repo: "acme/shop", Since: "2026-12-15", Until: "2026-12-15",
		CIDayCounts: day, Days: []api.CIDay{{Day: "2026-12-15", CIDayCounts: day}}})
	r := h.wm("", "ci", "days", "acme/shop", "--days", "1").must(t, 0)
	if !strings.Contains(r.stdout, "waited for copies") || !strings.Contains(r.stdout, "2 runs, 2 min 10 s in all") {
		t.Fatalf("no wait for copies said: %s", r.stdout)
	}
	day.WaitedForCopy, day.WaitedForCopyS = 0, 0
	h.api.CIDaysHeld("ci_1", api.CIDays{Object: "ci_days", CIRepo: "ci_1", Repo: "acme/shop", Since: "2026-12-15", Until: "2026-12-15",
		CIDayCounts: day, Days: []api.CIDay{{Day: "2026-12-15", CIDayCounts: day}}})
	if r = h.wm("", "ci", "days", "acme/shop", "--days", "1").must(t, 0); strings.Contains(r.stdout, "waited for copies") {
		t.Fatalf("a wait for copies said where none waited: %s", r.stdout)
	}
}
