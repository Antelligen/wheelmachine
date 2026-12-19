// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// wm ci fix asks for a fix of a pull request's clashes and answers it at once, working, saying how to follow it - or, with --watch,
// follows it to its end: pushed, with what it chose, each file it changed, the run of its checks, what it cost and until when it
// can be undone. One that could not begin says why. A pull request is named by its number, with or without #.
func TestCIFixAsksForAFixAndFollowsItToItsEnd(t *testing.T) {
	was := ciFixPollEvery
	ciFixPollEvery = time.Millisecond
	t.Cleanup(func() { ciFixPollEvery = was })
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "fix", "acme/shop", "12").must(t, 0)
	for _, want := range []string{"cfx_", "#12 of acme/shop, into main", "working: the model fixes its clashes in its copy", "wm ci fix show cfx_"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in the answer: %s", want, r.stdout)
		}
	}
	head, run, until := strings.Repeat("b", 40), "cir_9", time.Now().Add(24*time.Hour)
	h.api.CIFixWillEnd(api.CIFix{State: "pushed", Words: "Kept both changes to the cart's total.", HeadAfter: &head, Run: &run, Model: "the model",
		Files:  []api.CIFixFile{{Path: "cart/total.go", Clashes: 2, Lines: 7, Chose: "kept the discount and the new rounding"}},
		Tokens: api.CIFixTokens{Input: 900, Output: 400, CacheWrite: 3000, CacheRead: 12000}, SpendUSD: 0.0221, Turns: 3, TookMS: 95_000,
		UndoUntil: &until})
	r = h.wm("", "ci", "fix", "acme/shop", "#13", "--watch").must(t, 0)
	for _, want := range []string{"pushed to pr-13 as bbbbbbbb", "Kept both changes", "cart/total.go: 2 clashes, 7 lines changed - kept the discount",
		"cir_9 - wm ci show cir_9", "3 answers, 3900 tokens in and 400 out, 12000 read from its cache", "$0.0221 on the account's Anthropic key",
		"wm ci fix undo cfx_"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q at its end: %s", want, r.stdout)
		}
	}
	noKey := "no_key"
	h.api.CIFixWillEnd(api.CIFix{State: "failed", Why: &noKey, Words: "Wheelflow fixes clashes on the account's own AI key"})
	r = h.wm("", "ci", "fix", "acme/shop", "14", "--watch").must(t, 0)
	if !strings.Contains(r.stdout, "failed (no_key)") || !strings.Contains(r.stdout, "own AI key") || strings.Contains(r.stdout, "undo") {
		t.Fatalf("one that could not begin: %s", r.stdout)
	}
	var x api.CIFix
	r = h.wm("", "ci", "fix", "acme/shop", "15", "--json").must(t, 0)
	if err := json.Unmarshal([]byte(r.stdout), &x); err != nil || x.State != "working" || x.Pull != 15 {
		t.Fatalf("as JSON: %v %s", err, r.stdout)
	}
	want := []fakeapi.CIFixAsk{{Repo: "ci_1", Act: "fix", Pull: 12}, {Repo: "ci_1", Act: "fix", Pull: 13}, {Repo: "ci_1", Act: "fix", Pull: 14},
		{Repo: "ci_1", Act: "fix", Pull: 15}}
	if a := h.api.CIFixAsked(); fmt.Sprint(a) != fmt.Sprint(want) {
		t.Fatalf("asked: %+v", a)
	}
	if r := h.wm("", "ci", "fix", "acme/shop", "12").must(t, 1); !strings.Contains(r.stderr, "a fix of #12 goes already") {
		t.Fatalf("a second fix of #12: %s", r.stderr)
	}
	for _, args := range [][]string{{"acme/shop", "twelve"}, {"acme/shop", "0"}} {
		if r := h.wm("", append([]string{"ci", "fix"}, args...)...).must(t, 2); !strings.Contains(r.stderr, "named by its number") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if r := h.wm("", "ci", "fix", "acme/shop").must(t, 2); !strings.Contains(r.stderr, "which pull request") {
		t.Fatalf("no pull request: %s", r.stderr)
	}
}

// wm ci fixes lists the fixes, the newest first - of a repository, of its pull request, in a state; wm ci fix show reads one, and
// with --log each step it took; wm ci fix undo undoes one that pushed, and is refused one that did not, saying why.
func TestCIFixesAreListedShownWithTheirStepsAndUndone(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Worker: api.CIWorker{State: "ready"}})
	head, until, at, checks := strings.Repeat("c", 40), time.Now().Add(time.Hour), time.Now().Add(-time.Hour), "checks_failed"
	pushed := api.CIFix{Object: "ci_fix", ID: "cfx_1", CIRepo: "ci_1", Repo: "acme/shop", Pull: 12, PullBranch: "cart", Branch: "main", State: "pushed",
		Words: "Kept both.", HeadBefore: strings.Repeat("a", 40), HeadAfter: &head, SpendUSD: 0.05, Turns: 4, UndoUntil: &until, CreatedAt: at,
		StartedBy: api.CIFixStarter{By: "queue"}}
	failed := api.CIFix{Object: "ci_fix", ID: "cfx_2", CIRepo: "ci_1", Repo: "acme/shop", Pull: 9, PullBranch: "search", Branch: "main", State: "failed",
		Why: &checks, Words: "Its checks failed: go test ./...", HeadBefore: strings.Repeat("d", 40), CreatedAt: at,
		StartedBy: api.CIFixStarter{By: "agent"}}
	run, lines := "cir_9", []api.CIFixFile{{Path: "cart/total.go", Lines: 2, Chose: "Rounded the total once"}}
	checked := api.CIFix{Object: "ci_fix", ID: "cfx_3", CIRepo: "ci_1", Repo: "acme/shop", Pull: 14, PullBranch: "total", Branch: "main", State: "pushed",
		Kind: "failure", FailedRun: &run, Words: "Rounded once.", HeadBefore: strings.Repeat("e", 40), HeadAfter: &head, Files: lines, UndoUntil: &until,
		CreatedAt: at, StartedBy: api.CIFixStarter{By: "checks"}}
	// a revert that opened its pull request, and one at work, none opened yet
	broke, ran, reverted := "cir_8", "cir_10", strings.Repeat("f", 40)
	opened := api.CIFix{Object: "ci_fix", ID: "cfx_4", CIRepo: "ci_1", Repo: "acme/shop", Pull: 15, PullBranch: "wheelflow/revert-eeeeeee", Branch: "main",
		State: "pushed", Kind: "revert", FailedRun: &broke, Words: "Reverted eeeeeeee on main in #15.", HeadBefore: strings.Repeat("e", 40),
		HeadAfter: &reverted, Run: &ran, Files: []api.CIFixFile{{Path: "cart/total.go", Lines: 3}}, CreatedAt: at, StartedBy: api.CIFixStarter{By: "checks"}}
	reverting := api.CIFix{Object: "ci_fix", ID: "cfx_5", CIRepo: "ci_1", Repo: "acme/shop", PullBranch: "wheelflow/revert-bbbbbbb", Branch: "main",
		State: "working", Kind: "revert", FailedRun: &broke, Words: "Reverting bbbbbbbb on main.", HeadBefore: strings.Repeat("b", 40), CreatedAt: at,
		StartedBy: api.CIFixStarter{By: "checks"}}
	pushed.Kind, failed.Kind = "clash", "clash"
	h.api.CIFixesHeld(pushed, failed, checked, opened, reverting)
	code := 1
	h.api.CIFixLogHeld("cfx_2", api.CIFixLog{Object: "ci_fix_log", CIFix: "cfx_2", Steps: []api.CIFixStep{
		{At: at, Kind: "merge", What: "Merged main into #9: 1 file clashes", TookMS: 40},
		{At: at, Kind: "checks", What: "go test ./...", Code: &code, TookMS: 61_000}}})
	r := h.wm("", "ci", "fixes", "acme/shop").must(t, 0)
	for _, want := range []string{"cfx_1", "cfx_2", "#12", "pushed", "failed (checks_failed)", "$0.05", "clashes", "failing checks"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q listed: %s", want, r.stdout)
		}
	}
	// a fix of failing checks: the run whose steps failed, the lines it changed, and its beginning by those checks
	r = h.wm("", "ci", "fix", "show", "cfx_3").must(t, 0)
	for _, want := range []string{"its failing checks, as run cir_9 failed - wm ci show cir_9", "cart/total.go: 2 lines changed - Rounded the total once",
		"its failing checks", "wm ci fix undo cfx_3 until"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q shown: %s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "clashes,") || strings.Contains(r.stdout, "a person") {
		t.Fatalf("a fix of failing checks shown as a clash's: %s", r.stdout)
	}
	// a revert: the commit it reverts and the run that failed at it, the pull request it opened, the lines it changed - and no model,
	// no cost and no undo
	r = h.wm("", "ci", "fix", "show", "cfx_4").must(t, 0)
	for _, want := range []string{"#15 of acme/shop, into main", "eeeeeeee on main, as run cir_8 failed at it - wm ci show cir_8",
		"opened #15: wheelflow/revert-eeeeeee, ffffffff into main", "cart/total.go: 3 lines changed", "cir_10 - wm ci show cir_10",
		"the run that failed at the commit it reverts"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q shown: %s", want, r.stdout)
		}
	}
	for _, not := range []string{"model", "Anthropic", "wm ci fix undo", "clashes,"} {
		if strings.Contains(r.stdout, not) {
			t.Fatalf("a revert shown with %q: %s", not, r.stdout)
		}
	}
	r = h.wm("", "ci", "fix", "show", "cfx_5").must(t, 0)
	for _, want := range []string{"none opened, of acme/shop into main", "working: the commit is reverted in its copy", "wm ci fix show cfx_5"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q shown: %s", want, r.stdout)
		}
	}
	r = h.wm("", "ci", "fixes", "acme/shop").must(t, 0)
	listed := false
	for _, line := range strings.Split(r.stdout, "\n") {
		if f := strings.Fields(line); len(f) > 4 && f[0] == "cfx_5" {
			if listed = true; f[2] != "-" || f[3] != "a" || f[4] != "revert" {
				t.Fatalf("a revert with no pull request yet listed as %q", line)
			}
		}
	}
	if !listed || !strings.Contains(r.stdout, "#15") {
		t.Fatalf("the reverts not listed: %s", r.stdout)
	}
	if r := h.wm("", "ci", "fixes", "acme/shop", "--state", "failed", "-q").must(t, 0); strings.TrimSpace(r.stdout) != "cfx_2" {
		t.Fatalf("those that failed: %q", r.stdout)
	}
	if r := h.wm("", "ci", "fixes", "acme/shop", "--pr", "#12", "-q").must(t, 0); strings.TrimSpace(r.stdout) != "cfx_1" {
		t.Fatalf("#12's: %q", r.stdout)
	}
	r = h.wm("", "ci", "fix", "show", "cfx_2", "--log").must(t, 0)
	for _, want := range []string{"failed (checks_failed)", "begun by", "an agent", "merge", "Merged main into #9", "go test ./... (ended 1)", "1m1s"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q shown: %s", want, r.stdout)
		}
	}
	if r := h.wm("", "ci", "fix", "show", "cfx_1").must(t, 0); !strings.Contains(r.stdout, "the merge queue") || !strings.Contains(r.stdout, "wm ci fix undo cfx_1 until") {
		t.Fatalf("one that pushed: %s", r.stdout)
	}
	if r := h.wm("", "ci", "fix", "undo", "cfx_2").must(t, 1); !strings.Contains(r.stderr, "only a fix that pushed is undone") {
		t.Fatalf("an undo of one that failed: %s", r.stderr)
	}
	r = h.wm("", "ci", "fix", "undo", "cfx_1").must(t, 0)
	if !strings.Contains(r.stdout, "undone: cart set back to aaaaaaaa") || strings.Contains(r.stdout, "wm ci fix undo") {
		t.Fatalf("undone: %s", r.stdout)
	}
	if a := h.api.CIFixAsked(); len(a) != 1 || a[0] != (fakeapi.CIFixAsk{Repo: "ci_1", Act: "undo", Pull: 12, Fix: "cfx_1"}) {
		t.Fatalf("asked: %+v", a)
	}
	for _, c := range [][]string{{"--state", "done"}, {"--limit", "201"}, {"--pr", "12"}} {
		if r := h.wm("", append([]string{"ci", "fixes"}, c...)...).must(t, 2); !strings.Contains(r.stderr, c[0]) {
			t.Fatalf("%v: %s", c, r.stderr)
		}
	}
	if r := h.wm("", "ci", "fixes").must(t, 0); !strings.Contains(r.stdout, "cfx_1") {
		t.Fatalf("every repository's: %s", r.stdout)
	}
}

// wm ci set sets the fixer - on for the merge queue or off, how far a fix may reach, its model, and what a fix and a month of fixes
// may cost - asking for those alone, and wm ci show says it. A wrong value is refused before anything is asked.
func TestCISetSetsItsClashFixer(t *testing.T) {
	h := newHarness(t)
	most, month, spent := 2.0, 50.0, 0.0221
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", FixClashes: "queue",
		FixScope: "clashes", FixModel: "the model", FixCapUSD: &most, FixMonthUSD: &month, FixesMonthUSD: &spent, Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "show", "acme/shop").must(t, 0)
	if !strings.Contains(r.stdout, "a queued pull request that clashes is fixed on the account's own Anthropic key, by the model, at most $2 a fix and $50 a month - $0.0221 this month") {
		t.Fatalf("its fixer: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--fix-clashes", "off", "--fix-scope", "wide", "--fix-cap", "1.5", "--fix-month", "20").must(t, 0)
	if !strings.Contains(r.stdout, "off for its merge queue") {
		t.Fatalf("its fixer, off: %s", r.stdout)
	}
	p := h.api.CIPatches()
	if len(p) != 1 || len(p[0].Body) != 4 || p[0].Body["fix_clashes"] != "off" || p[0].Body["fix_scope"] != "wide" || p[0].Body["fix_cap_usd"] != 1.5 ||
		p[0].Body["fix_month_usd"] != 20.0 {
		t.Fatalf("asked: %+v", p)
	}
	for _, c := range [][2]string{{"--fix-clashes", "all"}, {"--fix-scope", "everything"}, {"--fix-cap", "0.1"}, {"--fix-cap", "21"}, {"--fix-month", "0.5"}} {
		if r := h.wm("", "ci", "set", "acme/shop", c[0], c[1]).must(t, 2); !strings.Contains(r.stderr, c[0]+" is") {
			t.Fatalf("%s %s: %s", c[0], c[1], r.stderr)
		}
	}
	if p = h.api.CIPatches(); len(p) != 1 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
	// fixing failing checks with nobody asking: turned on alone, said as the repository is shown, and a wrong value refused
	h.wm("", "ci", "set", "acme/shop", "--fix-failures", "pulls").must(t, 0)
	if p = h.api.CIPatches(); len(p) != 2 || len(p[1].Body) != 1 || p[1].Body["fix_failures"] != "pulls" {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--fix-failures", "all").must(t, 2); !strings.Contains(r.stderr, "--fix-failures is pulls or off") {
		t.Fatalf("--fix-failures all: %s", r.stderr)
	}
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", FixClashes: "queue", FixFailures: "pulls",
		Worker: api.CIWorker{State: "ready"}})
	if r := h.wm("", "ci", "show", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "a pull request whose checks failed is fixed on the account's own Anthropic key - wm ci fixes acme/shop") {
		t.Fatalf("its fixer of failing checks: %s", r.stdout)
	}
	// its reverts: turned on alone, said as the repository is shown, and a wrong value refused
	h.wm("", "ci", "set", "acme/shop", "--revert-breaks", "pulls").must(t, 0)
	if p = h.api.CIPatches(); len(p) != 3 || len(p[2].Body) != 1 || p[2].Body["revert_breaks"] != "pulls" {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--revert-breaks", "pushes").must(t, 2); !strings.Contains(r.stderr, "--revert-breaks is pulls or off") {
		t.Fatalf("--revert-breaks pushes: %s", r.stderr)
	}
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", FixClashes: "queue", RevertBreaks: "pulls",
		Worker: api.CIWorker{State: "ready"}})
	if r := h.wm("", "ci", "show", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "a push that broke main is reverted in a pull request of its own - wm ci fixes acme/shop") {
		t.Fatalf("its reverts: %s", r.stdout)
	}
}
