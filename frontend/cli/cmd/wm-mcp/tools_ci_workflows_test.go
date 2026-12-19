package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// CI's tools for GitHub workflow files ask the API what the hosted server asks, and answer as it answers: run_ci runs one workflow
// file alone, by hand where it is given inputs, each sent as it was given; watch_ci says a workflow's run's legs; read_ci_log
// reads a step's log, its errors first; list_ci_workflows lists the files as Wheelflow reads them; and rerun_ci runs a workflow's
// failed legs again.

// A run of a workflow file, as the API answers one asked for: its legs to come.
func ciWorkflowRun(n int, state string, jobs ...api.CIJob) api.CIRun {
	return api.CIRun{Object: "ci_run", ID: ciRunID(n), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: state, CreatedAt: ciSince,
		Stack: []api.CIStacked{}, Workflow: &api.CIRunWorkflow{Path: ".github/workflows/deploy.yml", Name: "Deploy"}, Jobs: jobs}
}

func TestRunCIRunsAWorkflowFileWithItsInputsAsGiven(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	queued := ciWorkflowRun(3, "queued")
	for i, c := range []struct {
		args map[string]any
		want api.CIRunCreate
	}{
		{map[string]any{"repo": "acme/shop", "branch": "main", "workflow": " deploy.yml "},
			api.CIRunCreate{CIRepo: ciShopID, Branch: "main", Workflow: "deploy.yml"}},
		// (each input as it was given - a boolean a boolean, a number a number - as the hosted server sends them on)
		{map[string]any{"repo": ciShopID, "commit": ciCommit, "workflow": "Deploy", "inputs": map[string]any{"environment": "staging", "dry": true, "replicas": 3}},
			api.CIRunCreate{CIRepo: ciShopID, Commit: ciCommit, Workflow: "Deploy", Inputs: map[string]any{"environment": "staging", "dry": true, "replicas": 3}}},
		// ({} runs it by hand, each input its default)
		{map[string]any{"repo": "acme/shop", "workflow": "deploy.yml", "inputs": map[string]any{}},
			api.CIRunCreate{CIRepo: ciShopID, Workflow: "deploy.yml", Inputs: map[string]any{}}},
	} {
		f.CISteps(queued)
		isErr, text := s.toolText(2+i, "run_ci", c.args)
		if isErr || text != compact(queued) {
			t.Fatalf("%v: %s", c.args, text)
		}
		if asked := f.CIAsked(); compact(asked[len(asked)-1]) != compact(c.want) {
			t.Fatalf("%v: asked %s, want %s", c.args, compact(asked[len(asked)-1]), compact(c.want))
		}
	}
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"repo": "acme/shop", "workflow": "ci.yml", "path": "work/shop"},
			"give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit"},
		{map[string]any{"repo": "acme/shop", "workflow": "ci.yml", "only_reached": true},
			"give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit"},
		{map[string]any{"repo": "acme/shop", "workflow": "ci.yml", "stack": []any{map[string]any{"pull": 1}}},
			"give workflow, or path, stack or only_reached: workflow runs every job of a workflow file at a pushed commit"},
		{map[string]any{"repo": "acme/shop", "inputs": map[string]any{"dry": true}}, "give inputs with workflow: they are a workflow file's"},
	} {
		if e := s.refused(20+i, "run_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
}

// watch_ci says a workflow's run's legs after the run, as the hosted server does: those that failed first, with their words, then
// those still going, and how many of the rest passed, were skipped, were canceled and do not run here - and how many a run of it
// again kept as they ended.
func TestWatchCISaysAWorkflowsRunsLegs(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	said := "Run make: make: *** [test] Error 1, at Makefile line 3"
	run := ciWorkflowRun(1, "running",
		api.CIJob{ID: "cij_1", Key: "lint", Name: "lint", State: "passed", ReusedFrom: api.Ptr(ciRunID(9))},
		api.CIJob{ID: "cij_2", Key: "test", Name: "test (18)", State: "failed", Words: &said},
		api.CIJob{ID: "cij_3", Key: "test", Name: "test (20)", State: "running"},
		api.CIJob{ID: "cij_4", Key: "docs", Name: "docs", State: "skipped"},
		api.CIJob{ID: "cij_5", Key: "mac", Name: "mac", State: "not_run"},
		api.CIJob{ID: "cij_6", Key: "e2e", Name: "e2e", State: "canceled"},
		api.CIJob{ID: "cij_7", Key: "pack", Name: "pack", State: "queued"})
	f.CIHeld(run)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "watch_ci", map[string]any{"run": ciRunID(1), "timeout_s": 0})
	legs := `{"failed":[{"id":"cij_2","name":"test (18)","words":"` + said + `"}],` +
		`"going":[{"id":"cij_3","name":"test (20)","state":"running"},{"id":"cij_7","name":"pack","state":"queued"}],` +
		`"passed":1,"skipped":1,"canceled":1,"not_run":1,"kept":1}`
	whole := compact(run)
	if want := whole[:len(whole)-1] + `,"legs":` + legs + `}`; isErr || text != want {
		t.Fatalf("%s\nwant %s", text, want)
	}
	if got := compact(ciLegsOf(nil)); got != `{"failed":[],"going":[],"passed":0,"skipped":0,"canceled":0,"not_run":0}` {
		t.Fatalf("%s", got)
	}
}

// read_ci_log reads the end of a step's log as the API keeps it, passed or failed: its lines that say an error first, by their
// numbers - what a terminal is told left out, and a line written over shown at its last - then its last lines; with no step, the
// run's first failure's, or with job that leg's first failed step's, by its number, said by its name.
func TestReadCILogReadsAFailedStepsLogItsErrorsFirst(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	f.CIHeld(ciFailedRun(1, ciShopID, "acme/shop"))
	f.CILog(ciRunID(1), "", "test", "\x1b[32mok  \tshop/a\x1b[0m\n=== RUN   TestCart\n--- FAIL: TestCart (0.01s)\n"+
		"    cart_test.go:41: expected 2\nloading 10%\rloading 100%\nFAIL\tshop\t0.2s\n")
	run := ciWorkflowRun(2, "failed",
		api.CIJob{ID: "cij_1", Key: "test", Name: "test (18)", State: "failed",
			Steps: []api.CIJobStep{{Number: 1, Name: "Set up job", State: "passed"}, {Number: 3, Name: "Run make", State: "failed"}}},
		api.CIJob{ID: "cij_2", Key: "test", Name: "test (20)", State: "passed"},
		api.CIJob{ID: "cij_3", Key: "lint", Name: "lint", State: "failed", Failures: []api.CIFailure{{Step: "Run eslint", Words: "2 problems"}}})
	f.CIHeld(run)
	f.CILog(ciRunID(2), "test (18)", "3", "##[error]make: *** [test] Error 1\n")
	f.CILog(ciRunID(2), "lint", "Run eslint", "  3:7  error  'x' is defined but never used  no-unused-vars\n")
	f.CILog(ciRunID(2), "test (20)", "2", "ok  \tshop/cart\t0.4s\nBenchmarkCart-2   500000   2400 ns/op\n")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	lines := []string{"ok  \tshop/a", "=== RUN   TestCart", "--- FAIL: TestCart (0.01s)", "    cart_test.go:41: expected 2", "loading 100%", "FAIL\tshop\t0.2s"}
	errs := []ciLogLine{{3, "--- FAIL: TestCart (0.01s)"}, {4, "cart_test.go:41: expected 2"}, {6, "FAIL\tshop\t0.2s"}}
	test18, test20, lint := "test (18)", "test (20)", "lint"
	for i, c := range []struct {
		args map[string]any
		want ciLog
	}{
		{map[string]any{"run": ciRunID(1)}, ciLog{Step: "test", Lines: 6, Errors: errs, FromLine: 1, Log: strings.Join(lines, "\n")}},
		{map[string]any{"run": ciRunID(1), "step": " test ", "max_lines": 2}, ciLog{Step: "test", Lines: 6, Errors: errs, FromLine: 5, Log: strings.Join(lines[4:], "\n")}},
		{map[string]any{"run": ciRunID(2), "job": test18}, ciLog{Step: "Run make", Job: &test18, Lines: 1,
			Errors: []ciLogLine{{1, "make: *** [test] Error 1"}}, FromLine: 1, Log: "##[error]make: *** [test] Error 1"}},
		// (a job by its key, where that job has one leg; its steps left out, its failures name its step)
		{map[string]any{"run": ciRunID(2), "job": "lint"}, ciLog{Step: "Run eslint", Job: &lint, Lines: 1,
			Errors: []ciLogLine{{1, "3:7  error  'x' is defined but never used  no-unused-vars"}}, FromLine: 1,
			Log: "  3:7  error  'x' is defined but never used  no-unused-vars"}},
		// (a step that passed, by its job and its number)
		{map[string]any{"run": ciRunID(2), "job": test20, "step": "2"}, ciLog{Step: "2", Job: &test20, Lines: 2, Errors: []ciLogLine{},
			FromLine: 1, Log: "ok  \tshop/cart\t0.4s\nBenchmarkCart-2   500000   2400 ns/op"}},
	} {
		if isErr, text := s.toolText(2+i, "read_ci_log", c.args); isErr || text != compact(c.want) {
			t.Fatalf("%v: %s\nwant %s", c.args, text, compact(c.want))
		}
	}
	for i, c := range []struct {
		args       map[string]any
		code, want string
	}{
		{map[string]any{"run": ciRunID(2), "job": "test"}, "not_found", "its job test has 2 legs: say which by its name, such as test (18)"},
		{map[string]any{"run": ciRunID(2), "job": "deploy"}, "not_found", "no such job in this run"},
		{map[string]any{"run": ciRunID(2), "job": "test (20)"}, "not_found", "no step of that job failed: say which step's log to read, by its number or its name"},
		{map[string]any{"run": ciRunID(1), "step": "lint"}, "not_found", "no log of it was kept"},
		{map[string]any{"run": ciRunID(1), "max_lines": 0}, "invalid_request", "max_lines is between 1 and 2000"},
		{map[string]any{"run": ciRunID(1), "job": strings.Repeat("j", 501)}, "invalid_request", "step is at most 1000 characters, and job 500"},
		{map[string]any{"run": "x"}, "invalid_request", "say which run: its id (cir_...)"},
	} {
		if e := s.refused(20+i, "read_ci_log", c.args); e["code"] != c.code || e["detail"] != c.want {
			t.Fatalf("%v: %v, want %s %q", c.args, e, c.code, c.want)
		}
	}
	passed := ciWorkflowRun(3, "passed")
	passed.Workflow = nil
	f.CIHeld(passed)
	if e := s.refused(40, "read_ci_log", map[string]any{"run": ciRunID(3)}); e["detail"] != "no step of this run failed: say which step's log to read" {
		t.Fatalf("%v", e)
	}
}

// The end of a log longer than 64 KB is given from a line's start, its line numbers kept; and past 20 lines that say an error,
// how many more there were.
func TestReadCILogKeepsItsAnswerShort(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		b.WriteString("--- FAIL: TestMany" + strings.Repeat("x", i) + "\n")
	}
	for range 2000 {
		b.WriteString(strings.Repeat("y", 99) + "\n")
	}
	out := ciLogOf([]byte(b.String()), 2000)
	if out.Lines != 2030 || len(out.Errors) != 20 || out.ErrorsLeftOut != 10 || out.Errors[19].Line != 20 {
		t.Fatalf("%d lines, %d errors, %d left out", out.Lines, len(out.Errors), out.ErrorsLeftOut)
	}
	if len(out.Log) > 64<<10 || !strings.HasPrefix(out.Log, strings.Repeat("y", 99)) || out.FromLine != 2030-strings.Count(out.Log, "\n") {
		t.Fatalf("from line %d, %d bytes", out.FromLine, len(out.Log))
	}
	if long := ciLogOf([]byte("error: "+strings.Repeat("é", 400)), 10); len(long.Errors[0].Words) > 500 || !strings.HasSuffix(long.Errors[0].Words, "é") {
		t.Fatalf("%q", long.Errors[0].Words)
	}
}

// list_ci_workflows lists a repository's workflow files as the API reads them, by its path or its id, at a commit asked for.
func TestListCIWorkflowsReadsThemAsTheAPIDoes(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	one := 1
	list := api.CIWorkflows{Object: "ci_workflows", CIRepo: ciShopID, Words: "Wheelflow runs these files here.",
		Workflows: []api.CIWorkflow{{Path: ".github/workflows/ci.yml", Name: "CI", Valid: true, Problems: []api.CIWorkflowProblem{},
			Triggers: []api.CIWorkflowTrigger{{Event: "push", Heard: true}},
			Jobs:     []api.CIWorkflowJob{{Key: "test", Name: "test", Legs: &one, RunsHere: true, Checks: []api.CIWorkflowCheck{{Name: "test", RunsHere: true}}}}}}}
	f.CIWorkflows(ciShopID, list)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	if isErr, text := s.toolText(2, "list_ci_workflows", map[string]any{"repo": "acme/shop"}); isErr || text != compact(list) {
		t.Fatalf("%s", text)
	}
	at := list
	at.Commit = ciCommit
	if isErr, text := s.toolText(3, "list_ci_workflows", map[string]any{"repo": ciShopID, "commit": strings.ToUpper(ciCommit)}); isErr || text != compact(at) {
		t.Fatalf("%s", text)
	}
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"commit": ciCommit}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": "acme/shop", "commit": "abc"}, "commit is a commit's full hash, 40 hexadecimal characters"},
		{map[string]any{"repo": "acme/none"}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(20+i, "list_ci_workflows", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
}

// rerun_ci runs a workflow's run's failed legs again, as its next attempt - not with job, which is one leg.
func TestRerunCIRunsAWorkflowsFailedLegsAgain(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	f.CIHeld(ciWorkflowRun(1, "failed"))
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	again := ciWorkflowRun(2, "queued")
	again.RerunOf = api.Ptr(ciRunID(1))
	f.CISteps(again)
	if isErr, text := s.toolText(2, "rerun_ci", map[string]any{"run": ciRunID(1), "failed": true}); isErr || text != compact(again) {
		t.Fatalf("%s", text)
	}
	if reruns := f.CIReruns(); len(reruns) != 1 || reruns[0] != (fakeapi.CIRerun{Run: ciRunID(1), Failed: true}) {
		t.Fatalf("%v", reruns)
	}
	if e := s.refused(3, "rerun_ci", map[string]any{"run": ciRunID(1), "job": "test (18)", "failed": true}); e["detail"] != "give job or failed, not both" {
		t.Fatalf("%v", e)
	}
}
