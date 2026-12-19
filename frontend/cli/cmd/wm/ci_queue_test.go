// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A run of a group GitHub's merge queue tests: wm ci runs says merge_group with the pull request the group ends with, and wm ci
// show which queue it is of - the branch its group merges into, read from the queue's branch for it, a branch's slashes and all.
// Any other run says neither.
func TestCIRunsSayAGroupOfGitHubsMergeQueue(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	branch, commit, pull := "gh-readonly-queue/release/2.1/pr-7-"+strings.Repeat("a", 40), strings.Repeat("b", 40), 7
	group := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "merge_group", Branch: &branch, Commit: &commit,
		PullRequest: &pull, State: "passed"}
	group.Steps.Total, group.Steps.Passed = 3, 3
	onMain := "main"
	pushed := api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "push", Branch: &onMain, Commit: &commit, State: "passed"}
	h.api.CIHeld(group)
	h.api.CIHeld(pushed)
	r := h.wm("", "ci", "runs").must(t, 0)
	if !strings.Contains(r.stdout, "merge_group #7") {
		t.Fatalf("listed: %s", r.stdout)
	}
	r = h.wm("", "ci", "show", "cir_1").must(t, 0)
	if !strings.Contains(r.stdout, "GitHub's merge queue: #7 into release/2.1") {
		t.Fatalf("shown: %s", r.stdout)
	}
	if r = h.wm("", "ci", "show", "cir_2").must(t, 0); strings.Contains(r.stdout, "merge queue") {
		t.Fatalf("a push's run, shown: %s", r.stdout)
	}
}

// Wheelflow's own merge queue: wm ci queue shows a branch's line - how it is set, how many are tested and wait, and each pull
// request in its place, what is merged before it in its test and who added it - and none of those that left; wm ci queue add puts
// one last, or first with --jump, saying how many tests started again; show reads one, as it stands or as it left; rm takes one
// out, saying how to put it back. A pull request is named by its number, with or without #.
func TestCIQueueShowsALineAddsAPullRequestFirstAndTakesItOut(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Queue: "on",
		QueueBranches: []string{"main"}, QueueDepth: 5, QueueMethod: "squash", Worker: api.CIWorker{State: "ready"}})
	run, agent, failed := "cir_11", "agt_1", "failed"
	h.api.CIQueueEntries("ci_1",
		api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: "ci_1", Repo: "acme/shop", Pull: 11, Title: "Fix the cart", Branch: "main",
			State: "testing", Words: "Testing on main", Run: &run, Ahead: []int{}},
		api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: "ci_1", Repo: "acme/shop", Pull: 12, Title: "Faster search", Branch: "main",
			State: "testing", Words: "Testing on main with #11 ahead", Ahead: []int{11}, AddedBy: api.CIQueueAdder{Agent: &agent}},
		api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: "ci_1", Repo: "acme/shop", Pull: 9, Title: "Old work", Branch: "main",
			State: "left", Why: &failed, Words: "Its test failed: go test ./..."})
	r := h.wm("", "ci", "queue", "acme/shop").must(t, 0)
	for _, want := range []string{"on: 5 tested at once, merged by squash", "2 testing, 0 waiting", "#11", "#12", "an agent", "Testing on main with #11 ahead"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in the line: %s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "#9") {
		t.Fatalf("one that left, in line: %s", r.stdout)
	}
	var q api.CIQueue
	r = h.wm("", "ci", "queue", "ls", "ci_1", "--json").must(t, 0)
	if err := json.Unmarshal([]byte(r.stdout), &q); err != nil || q.By != "wheelflow" || len(q.Entries) != 2 || q.Entries[1].Place == nil || *q.Entries[1].Place != 2 {
		t.Fatalf("as JSON: %v %s", err, r.stdout)
	}
	r = h.wm("", "ci", "queue", "add", "acme/shop", "#13", "--jump").must(t, 0)
	if !strings.Contains(r.stdout, "1 (1 merges next)") || !strings.Contains(r.stdout, "2 tests started again for it") || !strings.Contains(r.stdout, "put first") {
		t.Fatalf("put first: %s", r.stdout)
	}
	r = h.wm("", "ci", "queue", "add", "acme/shop", "14").must(t, 0)
	if !strings.Contains(r.stdout, "4 (1 merges next)") || strings.Contains(r.stdout, "started again") {
		t.Fatalf("added last: %s", r.stdout)
	}
	r = h.wm("", "ci", "queue", "show", "acme/shop", "12").must(t, 0)
	if !strings.Contains(r.stdout, "3 (1 merges next)") || !strings.Contains(r.stdout, "#11 merged first") || !strings.Contains(r.stdout, "an agent") {
		t.Fatalf("shown: %s", r.stdout)
	}
	r = h.wm("", "ci", "queue", "rm", "acme/shop", "12").must(t, 0)
	if !strings.Contains(r.stdout, "removed") || !strings.Contains(r.stdout, "Taken out of the line by a person") ||
		!strings.Contains(r.stdout, "wm ci queue add acme/shop 12 within 10 minutes") || strings.Contains(r.stdout, "merges next") {
		t.Fatalf("taken out: %s", r.stdout)
	}
	if r = h.wm("", "ci", "queue", "show", "acme/shop", "9").must(t, 0); !strings.Contains(r.stdout, "failed") || strings.Contains(r.stdout, "merges next") {
		t.Fatalf("one that left: %s", r.stdout)
	}
	want := []fakeapi.CIQueueAsk{{Repo: "ci_1", Act: "add", Pull: 13, Jump: true}, {Repo: "ci_1", Act: "add", Pull: 14},
		{Repo: "ci_1", Act: "remove", Pull: 12}}
	if a := h.api.CIQueueAsked(); fmt.Sprint(a) != fmt.Sprint(want) {
		t.Fatalf("asked: %+v", a)
	}
	if r := h.wm("", "ci", "queue", "show", "acme/shop", "77").must(t, 1); !strings.Contains(r.stderr, "#77 was never in acme/shop's merge queue") {
		t.Fatalf("never in it: %s", r.stderr)
	}
	for _, args := range [][]string{{"add", "acme/shop", "twelve"}, {"rm", "acme/shop", "0"}, {"show", "acme/shop", "#-3"}} {
		if r := h.wm("", append([]string{"ci", "queue"}, args...)...).must(t, 2); !strings.Contains(r.stderr, "named by its number") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if r := h.wm("", "ci", "queue", "add", "acme/shop").must(t, 2); !strings.Contains(r.stderr, "which pull request") {
		t.Fatalf("no pull request: %s", r.stderr)
	}
	if a := h.api.CIQueueAsked(); len(a) != 3 {
		t.Fatalf("asked of the API for more: %+v", a)
	}
}

// A repository whose merge queue is off refuses an add, saying how it is turned on; wm ci set turns it on and sets it - its
// branches, how many it tests at once, how it merges and whether a failed test runs once more - asking for those alone, and the
// repository says it. A wrong value is refused before anything is asked.
func TestCISetSetsItsMergeQueue(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Queue: "off",
		QueueBranches: []string{"main"}, QueueDepth: 5, QueueMethod: "merge", Worker: api.CIWorker{State: "ready"}})
	if r := h.wm("", "ci", "show", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "off: wm ci set acme/shop --queue on") {
		t.Fatalf("its queue, off: %s", r.stdout)
	}
	if r := h.wm("", "ci", "queue", "add", "acme/shop", "12").must(t, 1); !strings.Contains(r.stderr, "wm ci set acme/shop --queue on") {
		t.Fatalf("added with its queue off: %s", r.stderr)
	}
	if r := h.wm("", "ci", "queue", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "off for main") || !strings.Contains(r.stdout, "No pull request in line") {
		t.Fatalf("its line, off: %s", r.stdout)
	}
	r := h.wm("", "ci", "set", "acme/shop", "--queue", "on", "--queue-branches", "main, release/*", "--queue-depth", "3", "--queue-method", "rebase",
		"--queue-retry", "off").must(t, 0)
	if !strings.Contains(r.stdout, "on for main, release/*: 3 tested at once, merged by rebase; a pull request whose test failed leaves at once - wm ci queue acme/shop") {
		t.Fatalf("its queue, on: %s", r.stdout)
	}
	p := h.api.CIPatches()
	if len(p) != 1 || len(p[0].Body) != 5 || p[0].Body["queue"] != "on" || p[0].Body["queue_depth"] != 3.0 || p[0].Body["queue_method"] != "rebase" ||
		p[0].Body["queue_retry_off"] != true || fmt.Sprint(p[0].Body["queue_branches"]) != "[main release/*]" {
		t.Fatalf("asked: %+v", p)
	}
	h.wm("", "ci", "set", "acme/shop", "--queue-branches", "none", "--queue-retry", "on").must(t, 0)
	if p = h.api.CIPatches(); len(p) != 2 || len(p[1].Body) != 2 || fmt.Sprint(p[1].Body["queue_branches"]) != "[]" || p[1].Body["queue_retry_off"] != false {
		t.Fatalf("its own branch and a failed test run once more, asked: %+v", p)
	}
	for _, c := range [][2]string{{"--queue", "maybe"}, {"--queue-depth", "21"}, {"--queue-method", "octopus"}, {"--queue-retry", "twice"}} {
		if r := h.wm("", "ci", "set", "acme/shop", c[0], c[1]).must(t, 2); !strings.Contains(r.stderr, c[0]+" is") {
			t.Fatalf("%s %s: %s", c[0], c[1], r.stderr)
		}
	}
	if p = h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// A test of Wheelflow's own merge queue: wm ci runs says queue with the pull requests it tests, and wm ci show which line it is of.
func TestCIRunsSayATestOfWheelflowsMergeQueue(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	branch, commit, pull := "main", strings.Repeat("b", 40), 12
	test := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "queue", Branch: &branch, Commit: &commit, PullRequest: &pull,
		State: "running", Stack: []api.CIStacked{{Pull: 11}, {Pull: 12}}}
	h.api.CIHeld(test)
	if r := h.wm("", "ci", "runs").must(t, 0); !strings.Contains(r.stdout, "queue +#11 +#12") {
		t.Fatalf("listed: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "cir_1").must(t, 0); !strings.Contains(r.stdout, "Wheelflow's merge queue: #12 into main") {
		t.Fatalf("shown: %s", r.stdout)
	}
}
