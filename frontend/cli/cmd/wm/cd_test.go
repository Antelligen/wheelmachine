package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

func cdFixture(h *harness) {
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	commit := "0123456789abcdef0123456789abcdef01234567"
	live := api.CDRelease{ID: "cdr_1", EnvironmentName: "staging", Commit: &commit, State: "live", LiveAt: &time.Time{}}
	h.api.CDEnvironments(
		api.CDEnvironment{ID: "cde_1", CIRepo: "ci_1", Repo: "acme/shop", Name: "staging", Live: &live, Kept: []api.CDRelease{{ID: "cdr_0"}}},
		api.CDEnvironment{ID: "cde_2", CIRepo: "ci_1", Repo: "acme/shop", Name: "production", Approval: true},
	)
}

// wm cd ls says what is live where; a promotion to production, which waits, says so and where the person answers, and what
// was asked reaches the API as it was said, the environment found by its name in the repository named by its path.
func TestCDPromoteWaitsForAPersonAndLsListsEnvironments(t *testing.T) {
	h := newHarness(t)
	cdFixture(h)
	r := h.wm("", "cd", "ls").must(t, 0)
	if !strings.Contains(r.stdout, "staging") || !strings.Contains(r.stdout, "01234567") || !strings.Contains(r.stdout, "production") {
		t.Fatalf("%s", r.stdout)
	}
	commit := "0123456789abcdef0123456789abcdef01234567"
	h.api.CDRelease(api.CDRelease{ID: "cdr_9", EnvironmentName: "production", Commit: &commit, From: "staging", State: "waiting"})
	r = h.wm("", "cd", "promote", "acme/shop", "production", "--from", "staging", "--why", "the fix").must(t, 0)
	if !strings.Contains(r.stdout, "waiting") || !strings.Contains(r.stdout, "wm cd approve cdr_9") {
		t.Fatalf("%s", r.stdout)
	}
	if asked := h.api.CDAsked(); len(asked) != 1 || asked[0].From != "staging" || asked[0].Why != "the fix" {
		t.Fatalf("asked: %+v", asked)
	}
	if r := h.wm("", "cd", "promote", "acme/shop", "nowhere").must(t, 2); !strings.Contains(r.stderr, "no environment nowhere") {
		t.Fatalf("%s", r.stderr)
	}
}

// A key never approves: the API's refusal is said as it is, and the command fails.
func TestCDApproveByAKeyIsRefused(t *testing.T) {
	h := newHarness(t)
	cdFixture(h)
	r := h.wm("", "cd", "approve", "cdr_9").must(t, 1)
	if !strings.Contains(r.stderr, "a key cannot approve") {
		t.Fatalf("%s", r.stderr)
	}
}

func TestCDRollbackAndPreviews(t *testing.T) {
	h := newHarness(t)
	cdFixture(h)
	commit, s := "fedcba9876543210fedcba9876543210fedcba98", 1.5
	h.api.CDRelease(api.CDRelease{ID: "cdr_0", EnvironmentName: "staging", Commit: &commit, State: "live", ReadyS: &s})
	r := h.wm("", "cd", "rollback", "acme/shop", "staging").must(t, 0)
	if !strings.Contains(r.stdout, "fedcba98") || !strings.Contains(r.stdout, "1.5s") {
		t.Fatalf("%s", r.stdout)
	}
	url := "https://m.example/app"
	h.api.CDPreviews(api.CDPreview{ID: "cdp_1", Repo: "acme/shop", PullRequest: 7, Commit: &commit, State: "live", URL: &url})
	if r := h.wm("", "cd", "preview", "acme/shop", "7").must(t, 0); !strings.Contains(r.stdout, url) || !strings.Contains(r.stdout, "#7") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "cd", "previews", "acme/shop", "--pull", "7").must(t, 0); !strings.Contains(r.stdout, "cdp_1") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "cd", "env-rm", "acme/shop", "staging").must(t, 2); !strings.Contains(r.stderr, "--yes") {
		t.Fatalf("%s", r.stderr)
	}
}
