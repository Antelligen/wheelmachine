package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci ls says, above its table, the repositories whose branch rules on GitHub ask for a change, in the API's words: those
// whose rules do not hold a pull request until its run has passed - as an API from before it said whether they ask is read too -
// and those whose rules wait for Wheelflow CI by its old name, with the page to add the Wheelflow CI app on; not those whose
// rules hold one and ask for nothing. wm ci set shows a repository's rules, and that page where they ask for it.
func TestCILsSaysWhereABranchsRulesAskForAChange(t *testing.T) {
	h := newHarness(t)
	read := time.Date(2026, 12, 8, 9, 30, 0, 0, time.UTC)
	none := "main's rules on GitHub wait for no check, so a pull request can merge before its run has passed: make them require " +
		"Wheelmachine CI."
	renamed := "main's rules on GitHub wait for Wheelmachine CI, which Wheelflow posts: a pull request merges once its run has " +
		"passed. Wheelmachine CI is the old name of Wheelflow CI, said for a while yet: add the Wheelflow CI app to the repository " +
		"on GitHub, and require Wheelflow CI in its place."
	held := "main's rules on GitHub wait for Wheelflow CI, which Wheelflow posts: a pull request merges once its run has passed."
	add := "https://github.com/apps/wheelflow-ci/installations/new"
	h.api.CIRepos(
		api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"},
			Rules: &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{}, Words: none, ReadAt: read}},
		api.CIRepo{Object: "ci_repo", ID: "ci_2", Repo: "acme/app", Host: "github.com", Worker: api.CIWorker{State: "ready"},
			Rules: &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{{Name: "Wheelmachine CI", Posted: true}}, Words: renamed,
				Asks: true, AddApp: &add, ReadAt: read}},
		api.CIRepo{Object: "ci_repo", ID: "ci_3", Repo: "acme/blog", Host: "github.com", Worker: api.CIWorker{State: "ready"},
			Rules: &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{{Name: "Wheelflow CI", Posted: true}}, Words: held,
				ReadAt: read}})
	r := h.wm("", "ci", "ls").must(t, 0)
	if !strings.Contains(r.stdout, "github.com/acme/shop: "+none+"\n") ||
		!strings.Contains(r.stdout, "github.com/acme/app: "+renamed+" Add the app at "+add+"\n") || strings.Contains(r.stdout, held) {
		t.Fatalf("wm ci ls said:\n%s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/app", "--cancel-older", "off").must(t, 0)
	if !strings.Contains(r.stdout, renamed) || !strings.Contains(r.stdout, add) {
		t.Fatalf("wm ci set said:\n%s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/blog", "--cancel-older", "off").must(t, 0)
	if !strings.Contains(r.stdout, held) || strings.Contains(r.stdout, "installations/new") {
		t.Fatalf("wm ci set said of acme/blog:\n%s", r.stdout)
	}
}
