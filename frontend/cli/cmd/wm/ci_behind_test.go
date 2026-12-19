package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci show says how far a repository's worker is behind its branch: how many commits, where its host counted them, the
// branch's newest commit, and since when; and nothing of it for a worker at its branch's newest push.
func TestCIShowSaysHowFarItsWorkerIsBehind(t *testing.T) {
	h := newHarness(t)
	three := 3
	since := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
	h.api.CIRepos(
		api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main",
			Worker: api.CIWorker{State: "ready", Behind: &api.CIWorkerBehind{Commit: "1a2b3c4d5e6f", Commits: &three, Since: since}}},
		api.CIRepo{Object: "ci_repo", ID: "ci_2", Repo: "acme/blog", Host: "gitlab.com", Branch: "main",
			Worker: api.CIWorker{State: "warming", Behind: &api.CIWorkerBehind{Commit: "9f8e7d6c5b4a", Since: since}}},
		api.CIRepo{Object: "ci_repo", ID: "ci_3", Repo: "acme/docs", Host: "github.com", Branch: "main", Worker: api.CIWorker{State: "ready"}})
	if r := h.wm("", "ci", "show", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "3 commits behind main (at 1a2b3c4), since 2026-12-08 14:05 UTC") {
		t.Fatalf("acme/shop: %s", r.stdout)
	}
	// (its host counted nothing: how far is not said)
	if r := h.wm("", "ci", "show", "acme/blog").must(t, 0); !strings.Contains(r.stdout, "behind main (at 9f8e7d6), since 2026-12-08 14:05 UTC") ||
		strings.Contains(r.stdout, "commits behind") {
		t.Fatalf("acme/blog: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "acme/docs").must(t, 0); strings.Contains(r.stdout, "behind main") {
		t.Fatalf("acme/docs: %s", r.stdout)
	}
}
