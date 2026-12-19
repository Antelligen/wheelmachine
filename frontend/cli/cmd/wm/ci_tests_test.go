// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"fmt"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm ci tests lists a run's tests, those that failed first, each with its suite, state and time, and below them where each that
// failed did and what it said - nothing in those words that moves what follows; --failed lists those that failed alone, --name
// those with a part in their names; wm ci show says the run's counts.
func TestCITestsListsARunsTestsAndWhereTheyFailed(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	counts := api.CITestCounts{Passed: 2, Failed: 1, Skipped: 1, Flaky: 1}
	h.api.CISteps(api.CIRun{Object: "ci_run", ID: "cir_1", Repo: "acme/shop", State: "failed", Tests: &counts})
	h.wm("", "ci", "run", "acme/shop", "--commit", strings.Repeat("a", 40)).must(t, 0)
	file, line, words, step := "pay/pay_test.go", 41, "pay_test.go:41: got 402, want 200\n\x1b[31mred\x1b[0m", "go test ./..."
	flakyFile, flakyLine, flakyWords := "cart/cart_test.go", 12, "cart_test.go:12: timed out"
	h.api.CITests("cir_1", counts,
		api.CITest{Name: "TestPayDeclined", Suite: "example.com/shop/pay", State: "failed", MS: 120, Step: &step, File: &file, Line: &line, Words: &words},
		api.CITest{Name: "TestCartTimeout", Suite: "example.com/shop/cart", State: "flaky", MS: 2400, Step: &step, File: &flakyFile, Line: &flakyLine,
			Words: &flakyWords},
		api.CITest{Name: "TestCartAdd", Suite: "example.com/shop/cart", State: "passed", MS: 3, Step: &step},
		api.CITest{Name: "TestPayOK", Suite: "example.com/shop/pay", State: "passed", MS: 7, Step: &step},
		api.CITest{Name: "TestPayLater", Suite: "example.com/shop/pay", State: "skipped", Step: &step})

	r := h.wm("", "ci", "tests", "cir_1").must(t, 0)
	for _, want := range []string{"2 passed, 1 failed, 1 skipped, 1 flaky", "TestPayDeclined", "pay/pay_test.go:41", "120ms", "2.4s",
		"FAIL TestPayDeclined", "got 402, want 200", "FLAKY TestCartTimeout", "timed out", "TestPayLater"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("no %q in:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "\x1b") {
		t.Fatalf("a test's words moved what follows them:\n%q", r.stdout)
	}
	if strings.Index(r.stdout, "TestPayDeclined") > strings.Index(r.stdout, "TestCartAdd") {
		t.Fatalf("the test that failed is not first:\n%s", r.stdout)
	}

	r = h.wm("", "ci", "tests", "cir_1", "--failed", "--quiet").must(t, 0)
	if r.stdout != "TestPayDeclined\n" {
		t.Fatalf("%q", r.stdout)
	}
	r = h.wm("", "ci", "tests", "cir_1", "--name", "cart", "--quiet").must(t, 0)
	if r.stdout != "TestCartTimeout\nTestCartAdd\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "ci", "tests", "cir_1", "--failed", "--state", "passed").must(t, 2); !strings.Contains(r.stderr, "--failed") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "ci", "tests", "cir_9").must(t, 1); !strings.Contains(r.stderr, "no such CI run") {
		t.Fatalf("%s", r.stderr)
	}

	r = h.wm("", "ci", "show", "cir_1").must(t, 0)
	if !strings.Contains(r.stdout, "tests:") || !strings.Contains(r.stdout, "2 passed, 1 failed, 1 skipped, 1 flaky") {
		t.Fatalf("%s", r.stdout)
	}
}

// wm ci tests reads page after page up to --limit, and says where there are more than it listed.
func TestCITestsReadsPageAfterPageUpToItsLimit(t *testing.T) {
	h := newHarness(t)
	var tests []api.CITest
	for i := range 230 {
		tests = append(tests, api.CITest{Name: fmt.Sprintf("Test%03d", i), Suite: "example.com/shop", State: "passed", MS: 1})
	}
	h.api.CITests("cir_1", api.CITestCounts{Passed: 230}, tests...)
	r := h.wm("", "ci", "tests", "cir_1", "--limit", "300", "--quiet").must(t, 0)
	if got := lines(r.stdout); len(got) != 230 || got[0] != "Test000" || got[229] != "Test229" {
		t.Fatalf("%d: %v", len(got), got)
	}
	r = h.wm("", "ci", "tests", "cir_1", "--limit", "210").must(t, 0)
	if !strings.Contains(r.stdout, "Test209") || strings.Contains(r.stdout, "Test210") || !strings.Contains(r.stdout, "more than these 210") {
		t.Fatalf("%s", r.stdout)
	}
	r = h.wm("", "ci", "tests", "cir_1", "--limit", "2", "--json").must(t, 0)
	if !strings.Contains(r.stdout, `"counts"`) || !strings.Contains(r.stdout, `"Test001"`) || strings.Contains(r.stdout, `"Test002"`) {
		t.Fatalf("%s", r.stdout)
	}
}
