// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci run --stack asks for pull requests merged on the commit first, in their order - each by its number, a head named after @
// - and refuses one named twice, or a stack beside where changes are. wm ci runs and wm ci show say a run's stack, each head
// merged and the tree they made, and a clash with its files and what it clashes with.
func TestCIRunsAStackOfPullRequests(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	commit, head, tree, pull := strings.Repeat("a", 40), strings.Repeat("c", 40), strings.Repeat("d", 40), 13
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "api", Commit: &commit, PullRequest: &pull, State: "passed",
		Stack: []api.CIStacked{{Pull: 12, Head: &head}, {Pull: 13, Head: &head}}, Tree: &tree})
	h.wm("", "ci", "run", "acme/shop", "--branch", "main", "--stack", "12, #13@"+head).must(t, 0)
	asked := h.api.CIAsked()
	if len(asked) != 1 || asked[0].Branch != "main" || len(asked[0].Stack) != 2 || asked[0].Stack[0].Pull != 12 || asked[0].Stack[0].Head != nil ||
		asked[0].Stack[1].Pull != 13 || asked[0].Stack[1].Head == nil || *asked[0].Stack[1].Head != head {
		t.Fatalf("asked: %+v", asked)
	}
	if r := h.wm("", "ci", "runs").must(t, 0); !strings.Contains(r.stdout, "api +#12 +#13") {
		t.Fatalf("listed: %s", r.stdout)
	}
	r := h.wm("", "ci", "show", "cir_1").must(t, 0)
	if !strings.Contains(r.stdout, "+#12 (cccccccc) +#13 (cccccccc)") || !strings.Contains(r.stdout, tree) || strings.Contains(r.stdout, "clash") {
		t.Fatalf("shown: %s", r.stdout)
	}

	with, words := 12, "#13 clashes with #12 in a.go and b.go"
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_2", Repo: "acme/shop", Why: "api", Commit: &commit, PullRequest: &pull, State: "failed",
		Words: &words, Stack: []api.CIStacked{{Pull: 12, Head: &head}, {Pull: 13, Head: &head}},
		Clash: &api.CIClash{Pull: 13, Head: head, Files: []string{"a.go", "b.go"}, With: &with}})
	h.wm("", "ci", "run", "acme/shop", "--stack", "12,13").must(t, 0)
	if r = h.wm("", "ci", "show", "cir_2").must(t, 0); !strings.Contains(r.stdout, "#13 with #12 in a.go, b.go") || !strings.Contains(r.stdout, words) {
		t.Fatalf("a clash, shown: %s", r.stdout)
	}

	for _, args := range [][]string{{"--stack", "12,12"}, {"--stack", "0"}, {"--stack", "x"}, {"--stack", "12@"},
		{"--stack", "12", "--machine", "m_01jbother00000000000000000"}} {
		if r = h.wm("", append([]string{"ci", "run", "acme/shop"}, args...)...).must(t, 2); !strings.Contains(r.stderr, "--stack") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if n := len(h.api.CIAsked()); n != 2 {
		t.Fatalf("%d runs asked for", n)
	}
}
