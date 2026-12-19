// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A first-time contributor's pull request from a fork waits for a person: wm ci watch says so, with how to start it, wm ci show
// says it runs sealed and how to start it, and wm ci runs says "sealed" beside why it ran. wm ci start starts it, and --watch
// follows it to its end; a run no longer waiting, or one the API does not know, is said so.
func TestCIStartStartsARunWaitingForAPerson(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	words, pull := "Waiting: a first-time contributor's pull request. Run it?", 7
	waiting := api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", Why: "pull_request", State: "waiting", Words: &words,
		PullRequest: &pull, Sealed: true}
	queued := waiting
	queued.State, queued.Words = "queued", nil
	queued.Steps.Total = 2
	ended := queued
	ended.State, ended.Steps.Passed = "passed", 2
	h.api.CIHeld(waiting, queued, ended)
	r := h.wm("", "ci", "watch", "cir_1").must(t, 1)
	if !strings.Contains(r.stdout, "cir_1 waits for a person") || !strings.Contains(r.stdout, "wm ci start cir_1 --watch") {
		t.Fatalf("watched while it waits: %s", r.stdout)
	}
	r = h.wm("", "ci", "show", "cir_1").must(t, 0)
	if !strings.Contains(r.stdout, "sealed") || !strings.Contains(r.stdout, words) || !strings.Contains(r.stdout, "wm ci start cir_1") {
		t.Fatalf("shown while it waits: %s", r.stdout)
	}
	if r = h.wm("", "ci", "runs").must(t, 0); !strings.Contains(r.stdout, "pull_request, sealed") || !strings.Contains(r.stdout, "waiting") {
		t.Fatalf("listed: %s", r.stdout)
	}
	if started := h.api.CIStarts(); len(started) != 0 {
		t.Fatalf("started by reading it: %v", started)
	}
	r = h.wm("", "ci", "start", "cir_1", "--watch").must(t, 0)
	if !strings.Contains(r.stdout, "cir_1 passed: 2 passed, 0 failed of 2") {
		t.Fatalf("started and followed: %s", r.stdout)
	}
	if started := h.api.CIStarts(); len(started) != 1 || started[0] != "cir_1" {
		t.Fatalf("asked: %v", started)
	}
	if r := h.wm("", "ci", "start", "cir_1").must(t, 1); !strings.Contains(r.stderr, "not waiting") {
		t.Fatalf("started again: %s", r.stderr)
	}
	if r := h.wm("", "ci", "start", "cir_9").must(t, 1); !strings.Contains(r.stderr, "no such CI run") {
		t.Fatalf("a run not known: %s", r.stderr)
	}
	if started := h.api.CIStarts(); len(started) != 1 {
		t.Fatalf("asked when refused: %v", started)
	}
}

// wm ci set --forks sealed|off and --first-timers ask|run ask for those settings alone, and each command that shows a repository
// says them; anything else is refused before the API is asked.
func TestCISetForksAndFirstTimers(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Forks: "sealed", FirstTimers: "ask",
		Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "set", "acme/shop", "--forks", "off", "--first-timers", "run").must(t, 0)
	if !strings.Contains(r.stdout, "a pull request from a fork runs nothing") || !strings.Contains(r.stdout, "runs at once, sealed") {
		t.Fatalf("forks off, first-timers run: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--forks", "Sealed", "--first-timers", "ask").must(t, 0)
	if !strings.Contains(r.stdout, "a pull request from a fork runs sealed") || !strings.Contains(r.stdout, "waits for a person: wm ci start") {
		t.Fatalf("forks sealed, first-timers ask: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 2 || len(p[0].Body) != 2 || p[0].Body["forks"] != "off" || p[0].Body["first_timers"] != "run" ||
		len(p[1].Body) != 2 || p[1].Body["forks"] != "sealed" || p[1].Body["first_timers"] != "ask" {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--forks", "open").must(t, 2); !strings.Contains(r.stderr, "--forks is sealed or off") {
		t.Fatalf("forks neither sealed nor off: %s", r.stderr)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--first-timers", "always").must(t, 2); !strings.Contains(r.stderr, "--first-timers is ask or run") {
		t.Fatalf("first-timers neither ask nor run: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked when refused: %+v", p)
	}
}
