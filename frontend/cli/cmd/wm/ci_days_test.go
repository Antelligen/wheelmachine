// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci days shows a repository's runs by day: the days' sums - each error and each start again by its cause - and a line for
// each day, the newest first; --days asks for as many days, and one outside 1 to 31 is refused before anything is asked. -q
// gives each day, its runs and its errors alone.
func TestCIDaysShowsEachDaysRunsAndErrorsByCause(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	none := map[string]int{}
	h.api.CIDaysHeld("ci_1", api.CIDays{Object: "ci_days", CIRepo: "ci_1", Repo: "acme/shop", Since: "2026-12-09", Until: "2026-12-10",
		CIDayCounts: api.CIDayCounts{Runs: 5, Passed: 2, Failed: 1, Canceled: 0, Errors: 2, ErrorCauses: map[string]int{"copy": 1, "worker": 1},
			StartedAgain: 3, StartedAgainCauses: map[string]int{"copy": 2, "runner": 1}},
		Days: []api.CIDay{
			{Day: "2026-12-10", CIDayCounts: api.CIDayCounts{Runs: 5, Passed: 2, Failed: 1, Errors: 2, ErrorCauses: map[string]int{"copy": 1,
				"worker": 1}, StartedAgain: 3, StartedAgainCauses: map[string]int{"copy": 2, "runner": 1}}},
			{Day: "2026-12-09", CIDayCounts: api.CIDayCounts{ErrorCauses: none, StartedAgainCauses: none}},
		}})
	r := h.wm("", "ci", "days", "acme/shop", "--days", "2").must(t, 0)
	for _, want := range []string{"2026-12-09 to 2026-12-10, UTC", "5: 2 passed, 1 failed, 0 canceled, 2 errors (copy 1, worker 1)",
		"3 times by itself (copy 2, runner 1)", "2: copy 1, worker 1", "3: copy 2, runner 1", "2 errors in 5 runs: 1 in 2.5"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in: %s", want, r.stdout)
		}
	}
	if strings.Index(r.stdout, "2026-12-10  ") > strings.Index(r.stdout, "2026-12-09  ") {
		t.Fatalf("the newest day is not first: %s", r.stdout)
	}
	if asked := h.api.CIDaysAsked(); len(asked) != 1 || asked[0] != "days=2" {
		t.Fatalf("asked %q", asked)
	}
	r = h.wm("", "ci", "days", "ci_1", "-q").must(t, 0)
	if r.stdout != "2026-12-10 5 2\n2026-12-09 0 0\n" {
		t.Fatalf("quiet: %q", r.stdout)
	}
	if asked := h.api.CIDaysAsked(); len(asked) != 2 || asked[1] != "" {
		t.Fatalf("asked %q", asked)
	}
	r = h.wm("", "ci", "days", "acme/shop", "--days", "40")
	if r.code == 0 || !strings.Contains(r.stderr, "--days is between 1 and 31") {
		t.Fatalf("40 days: %d %s", r.code, r.stderr)
	}
	if len(h.api.CIDaysAsked()) != 2 {
		t.Fatal("a refused --days asked the API")
	}
	// (errors on Wheelmachine's side counted apart from the account's own and the change's, and how often one came)
	for _, c := range []struct {
		runs   int
		causes map[string]int
		want   string
	}{
		{412, map[string]int{"copy": 1, "worker": 1, "account": 3, "change": 2, "other": 1}, "2 errors in 412 runs: 1 in 206"},
		{1, map[string]int{"restart": 1}, "1 error in 1 run: 1 in 1"},
		{7, map[string]int{"runner": 2}, "2 errors in 7 runs: 1 in 3.5"},
		{40, map[string]int{"account": 4}, "no error in 40 runs"},
		{0, map[string]int{}, "no error in 0 runs"},
	} {
		if got := ciOursSaid(c.runs, c.causes); got != c.want {
			t.Fatalf("%d runs, %v: %q, not %q", c.runs, c.causes, got, c.want)
		}
	}
}
