package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// CI's tools and CD's (tools_ci.go), against the stand-in API. Each is the hosted server's tool of its name, and is held here to
// what that one does: it asks the API what the hosted one asks, answers the API's JSON as it was answered - its keys in the API's
// order, its characters as they are - and refuses alike, in the same words.

var (
	ciShopID = fmt.Sprintf("ci_%026d", 1)
	ciBlogID = fmt.Sprintf("ci_%026d", 2)
	ciSince  = time.Date(2026, 10, 23, 11, 0, 0, 0, time.UTC)
)

const ciCommit = "0123456789abcdef0123456789abcdef01234567"

func ciRunID(n int) string     { return fmt.Sprintf("cir_%026d", n) }
func cdEnvID(n int) string     { return fmt.Sprintf("cde_%026d", n) }
func cdReleaseID(n int) string { return fmt.Sprintf("cdr_%026d", n) }

// Two repositories set up for CI: acme/shop, whose agents may re-run its runs and open the failed ones; and acme/blog, on GitLab,
// whose agents may not, and whose runs can't start - its alerts saying to tell it.
func ciFixture(f *fakeapi.Server) []api.CIRepo {
	repos := []api.CIRepo{
		{Object: "ci_repo", ID: ciShopID, Repo: "acme/shop", Host: "github.com", Provider: "github", Branch: "main", CPUs: 2,
			Secrets: []string{}, Timeout: "30m", Keep: "30d", AgentsRerun: api.Ptr(true), Worker: api.CIWorker{State: "ready"}, CreatedAt: ciSince},
		{Object: "ci_repo", ID: ciBlogID, Repo: "acme/blog", Host: "gitlab.com", Provider: "gitlab", Branch: "main", CPUs: 2,
			Secrets: []string{}, Timeout: "30m", Keep: "30d", AgentsRerun: api.Ptr(false),
			Alarm:  &api.CIAlarm{Since: ciSince, Words: "its warm copy can't be made ready: its install step failed", Run: api.Ptr(ciRunID(9))},
			Alerts: &api.CIAlerts{CantStart: true, To: "pusher", Failed: true, Fixed: true, Slow: true, Email: true, Folded: true},
			Worker: api.CIWorker{State: "failed"}, CreatedAt: ciSince},
	}
	f.CIRepos(repos...)
	return repos
}

// A run that failed, its copy kept: its first failure's words its failing line's, long, and its second's the end of what its step
// said, longer.
func ciFailedRun(n int, repo, name string) api.CIRun {
	file, line, logPath := "shop/cart_test.go", 41, "logs/test.txt"
	kept, ended := ciSince.Add(90*time.Minute), ciSince.Add(time.Hour)
	r := api.CIRun{Object: "ci_run", ID: ciRunID(n), CIRepo: repo, Repo: name, Why: "push", Branch: api.Ptr("main"), Commit: api.Ptr(ciCommit),
		State: "failed", Machine: api.Ptr(fmt.Sprintf("m_%026d", 70+n)), KeptUntil: &kept, CreatedAt: ciSince, EndedAt: &ended,
		Stack: []api.CIStacked{},
		Failures: []api.CIFailure{
			{Step: "test", File: &file, Line: &line, Words: strings.Repeat("expected <b> to equal 2; ", 20), Log: &logPath},
			{Step: "lint", Words: strings.Repeat("a line of what it said\n", 30) + "FAIL shop"},
		}}
	r.Steps.Total, r.Steps.Passed, r.Steps.Failed = 3, 1, 2
	return r
}

// A list as the API answers it: its first page, the whole of it.
func ciList(data any) string {
	return compact(map[string]any{"object": "list", "data": data, "next": nil})
}

// The repositories as list_ci gives them unless it is asked for their settings: which each is, whether its runs are held, why
// they can't start and its worker, in the API's order.
func ciShortRepos(repos []api.CIRepo) any {
	type short struct {
		ID     string       `json:"id"`
		Repo   string       `json:"repo"`
		Host   string       `json:"host"`
		Branch string       `json:"branch"`
		Paused bool         `json:"paused"`
		Alarm  *api.CIAlarm `json:"alarm,omitempty"`
		Worker api.CIWorker `json:"worker"`
	}
	out := []short{}
	for _, r := range repos {
		out = append(out, short{r.ID, r.Repo, r.Host, r.Branch, r.Paused, r.Alarm, r.Worker})
	}
	return out
}

// startAskingCI is a session of a server that asked the API as it started whether CI is open to its key, as main has it ask.
func startAskingCI(t *testing.T, connect func() (*api.Client, error)) *session {
	t.Helper()
	return start(t, connect, func(srv *server) { srv.askCI(context.Background()) })
}

// toolText calls a tool and reads its text as it was written, and whether it is an error.
func (s *session) toolText(id int, name string, args any) (bool, string) {
	s.t.Helper()
	res := ok(s.t, s.request(id, "tools/call", map[string]any{"name": name, "arguments": args}))
	blocks, _ := res["content"].([]any)
	if len(blocks) != 1 {
		s.t.Fatalf("content %v", res)
	}
	text, _ := blocks[0].(map[string]any)["text"].(string)
	return res["isError"].(bool), text
}

// refused calls a tool that fails, and gives its failure.
func (s *session) refused(id int, name string, args any) map[string]any {
	s.t.Helper()
	isErr, body := s.tool(id, name, args)
	return toolFailed(s.t, isErr, body)
}

func (s *session) listedNames(id int) []string {
	s.t.Helper()
	var out []string
	for _, tl := range ok(s.t, s.request(id, "tools/list", nil))["tools"].([]any) {
		out = append(out, tl.(map[string]any)["name"].(string))
	}
	return out
}

// The calls the stand-in was asked of CI's routes and CD's, in order: each "METHOD path?query".
func ciCalls(f *fakeapi.Server) []string {
	var out []string
	for _, r := range f.Requests() {
		if strings.HasPrefix(r.Path, "/v1/ci/") || strings.HasPrefix(r.Path, "/v1/cd/") {
			call := r.Method + " " + r.Path
			if q := r.Query.Encode(); q != "" {
				call += "?" + q
			}
			out = append(out, call)
		}
	}
	return out
}

// Every call of CI's routes and CD's marked as an agent's, as wm-mcp marks each of its calls: the API's rules for agents meet them
// as they meet the hosted server's - a promotion waits for a person, and agents_rerun is kept.
func ciAllAgents(t *testing.T, f *fakeapi.Server) {
	t.Helper()
	for _, r := range f.Requests() {
		if (strings.HasPrefix(r.Path, "/v1/ci/") || strings.HasPrefix(r.Path, "/v1/cd/")) && r.Header.Get(api.HeaderAgent) != "wm-mcp" {
			t.Fatalf("%s %s is not marked as an agent's", r.Method, r.Path)
		}
	}
}

// CI not open to the key: every route of CI's and CD's answers so, as the API does while CI is off.
func ciNotOpen(r *http.Request) *fakeapi.Refusal {
	if strings.HasPrefix(r.URL.Path, "/v1/ci/") || strings.HasPrefix(r.URL.Path, "/v1/cd/") {
		return &fakeapi.Refusal{Status: 501, Code: "not_open", Detail: "CI is not open yet"}
	}
	return nil
}

// wm-mcp lists CI's tools and CD's where the hosted server lists them - while CI is open to the key it runs with - as the API says
// once, as wm-mcp starts, and never by a constant of its own: who may use CI is the server's to say and the owner's to open, and
// api.CIOpen is wm's help text's alone. The one call - GET /v1/ci/runs for the newest run alone, marked as an agent's - answers
// 501 not_open where CI is not open: the 29 tools are then not listed, and a call of one is an unknown tool, as the hosted server
// knows none of them while CI is off there. Any other answer lists them, a refusal of the key among them; and so does a call that
// can't be made at all - offline, or with no key - after which a call of one says what is wrong.
func TestCIToolsAreListedWhileTheAPISaysCIIsOpen(t *testing.T) {
	ci := names(ciTools())
	if len(ci) != 29 {
		t.Fatalf("%d of CI's and CD's tools: %v", len(ci), ci)
	}
	listsCI := func(t *testing.T, s *session, want bool) []string {
		t.Helper()
		got := s.listedNames(2)
		for _, name := range ci {
			if slices.Contains(got, name) != want {
				t.Fatalf("%s is listed: %v, want %v", name, !want, want)
			}
		}
		if !slices.Contains(got, "run_command") || !slices.Contains(got, "create_sandbox") || !slices.Contains(got, "run_code") {
			t.Fatalf("the other tools are listed whatever CI is: %v", got)
		}
		return got
	}

	t.Run("open", func(t *testing.T) {
		f := fakeapi.New(t)
		s := startAskingCI(t, connectTo(f))
		s.initialize("2025-11-25")
		// (after the others, in the order the hosted server lists them)
		if listed := listsCI(t, s, true); !slices.Equal(listed[len(listed)-len(ci):], ci) {
			t.Fatalf("%v", listed)
		}
		if asked := ciCalls(f); !slices.Equal(asked, []string{"GET /v1/ci/runs?limit=1"}) {
			t.Fatalf("asked %v", asked)
		}
		ciAllAgents(t, f)
		// (asked once: the list is the same at each look, nothing asked again)
		listsCI(t, s, true)
		if asked := ciCalls(f); len(asked) != 1 {
			t.Fatalf("asked %v", asked)
		}
		if isErr, body := s.tool(3, "list_ci", map[string]any{}); isErr {
			t.Fatalf("%v", body)
		}
	})

	t.Run("not open", func(t *testing.T) {
		f := fakeapi.New(t)
		f.Refuse = ciNotOpen
		s := startAskingCI(t, connectTo(f))
		s.initialize("2025-11-25")
		listsCI(t, s, false)
		for i, name := range ci {
			e := rpcErr(t, s.request(10+i, "tools/call", map[string]any{"name": name, "arguments": map[string]any{}}), codeInvalidParams)
			if e["message"] != "Unknown tool: "+name {
				t.Fatalf("%v", e)
			}
		}
		if asked := ciCalls(f); !slices.Equal(asked, []string{"GET /v1/ci/runs?limit=1"}) {
			t.Fatalf("asked %v", asked)
		}
	})

	t.Run("a key refused", func(t *testing.T) {
		f := fakeapi.New(t)
		f.Refuse = func(r *http.Request) *fakeapi.Refusal {
			if strings.HasPrefix(r.URL.Path, "/v1/ci/") {
				return &fakeapi.Refusal{Status: 403, Code: "forbidden", Detail: "this key may not use CI"}
			}
			return nil
		}
		s := startAskingCI(t, connectTo(f))
		s.initialize("2025-11-25")
		listsCI(t, s, true)
		if e := s.refused(3, "list_ci", map[string]any{}); e["code"] != "forbidden" || e["status"] != 403.0 || e["detail"] != "this key may not use CI" {
			t.Fatalf("%v", e)
		}
	})

	t.Run("offline", func(t *testing.T) {
		gone := httptest.NewServer(http.NotFoundHandler())
		gone.Close()
		f := fakeapi.New(t)
		s := startAskingCI(t, func() (*api.Client, error) {
			return api.New(append([]api.Option{api.WithBaseURL(gone.URL), api.WithKey(f.Key),
				api.WithRetryPolicy(api.RetryPolicy{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})}, clientOptions()...)...)
		})
		s.initialize("2025-11-25")
		listsCI(t, s, true)
		if e := s.refused(3, "list_ci", map[string]any{}); e["code"] != "unavailable" {
			t.Fatalf("%v", e)
		}
	})

	t.Run("no key", func(t *testing.T) {
		s := startAskingCI(t, func() (*api.Client, error) { return nil, api.ErrNoKey })
		s.initialize("2025-11-25")
		listsCI(t, s, true)
		if e := s.refused(3, "list_ci", map[string]any{}); e["code"] != "unauthorized" || !strings.Contains(e["detail"].(string), "wm login") {
			t.Fatalf("%v", e)
		}
	})
}

// list_ci says, beside its lists, the repositories whose branch rules on GitHub ask for a change, and what to change: those whose
// rules do not hold a pull request until its run has passed - as an API from before it said whether they ask is read too - and
// those whose rules wait for Wheelflow CI by its old name, with where to add the Wheelflow CI app; not those whose rules hold one
// and ask for nothing, nor those whose rules were not read.
func TestListCISaysWhereABranchsRulesAskForAChange(t *testing.T) {
	f := fakeapi.New(t)
	read := ciSince.Add(time.Minute)
	none := "main's rules on GitHub wait for no check, so a pull request can merge before its run has passed: make them require Wheelmachine CI."
	renamed := "main's rules on GitHub wait for Wheelmachine CI, which Wheelflow posts: a pull request merges once its run has passed. " +
		"Wheelmachine CI is the old name of Wheelflow CI, said for a while yet: add the Wheelflow CI app to the repository on GitHub, " +
		"and require Wheelflow CI in its place."
	add := "https://github.com/apps/wheelflow-ci/installations/new"
	appID := fmt.Sprintf("ci_%026d", 4)
	repo := func(id, name string, rules *api.CIRules) api.CIRepo {
		return api.CIRepo{Object: "ci_repo", ID: id, Repo: name, Host: "github.com", Provider: "github", Branch: "main", CPUs: 2,
			Secrets: []string{}, Timeout: "30m", Keep: "30d", AgentsRerun: api.Ptr(true), Worker: api.CIWorker{State: "ready"},
			CreatedAt: ciSince, Rules: rules}
	}
	f.CIRepos(
		// (an API from before asks: rules that do not hold)
		repo(ciShopID, "acme/shop", &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{}, Words: none, ReadAt: read}),
		repo(appID, "acme/app", &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{{Name: "Wheelmachine CI", Posted: true}},
			Words: renamed, Asks: true, AddApp: &add, ReadAt: read}),
		repo(ciBlogID, "acme/blog", &api.CIRules{Branch: "main", Checks: []api.CIRuleCheck{{Name: "Wheelflow CI", Posted: true}},
			Words:  "main's rules on GitHub wait for Wheelflow CI, which Wheelflow posts: a pull request merges once its run has passed.",
			ReadAt: read}),
		repo(fmt.Sprintf("ci_%026d", 3), "acme/docs", nil))
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "list_ci", map[string]any{})
	var got map[string]json.RawMessage
	want := `[{"repo":"acme/shop","ci_repo":"` + ciShopID + `","branch":"main","words":` + compact(none) + `},` +
		`{"repo":"acme/app","ci_repo":"` + appID + `","branch":"main","words":` + compact(renamed) + `,"add_app":"` + add + `"}]`
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || string(got["rules"]) != want {
		t.Fatalf("list_ci answered\n%s\nits rules want\n%s", text, want)
	}
	isErr, text = s.toolText(3, "list_ci", map[string]any{"repo": "acme/blog"})
	got = nil
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || got["rules"] != nil {
		t.Fatalf("asked of acme/blog: %s", text)
	}
}

// Each of CI's and CD's tools says what it does as the hosted server's says it: those that only read, read only.
func TestCIToolsSayWhatTheyDo(t *testing.T) {
	for _, tl := range ciTools() {
		reads := slices.Contains([]string{"list_ci", "watch_ci", "read_ci_log", "list_ci_workflows", "list_ci_tests", "list_ci_files", "read_ci_file",
			"list_ci_queue", "list_ci_fixes", "list_ci_days", "list_ci_runners", "list_cd_environments", "get_preview"}, tl.Name)
		if tl.Annotations.ReadOnlyHint != reads || tl.Annotations.DestructiveHint || tl.Annotations.OpenWorldHint {
			t.Errorf("%s: %+v", tl.Name, tl.Annotations)
		}
		if idem := reads || slices.Contains([]string{"set_ci", "remove_from_ci_queue", "undo_ci_fix"}, tl.Name); tl.Annotations.IdempotentHint != idem {
			t.Errorf("%s: %+v", tl.Name, tl.Annotations)
		}
	}
}

// list_ci answers the API's lists of repositories and runs, short - each repository which it is, whether its runs are held, why
// they can't start and its worker, its settings only where they are asked for, and each run's failures' words cut, the failing
// line's from its start, the end of what a step said from where a line begins - and first, the repositories whose runs can't
// start.
func TestListCIAnswersTheAPIsListsShort(t *testing.T) {
	f := fakeapi.New(t)
	repos := ciFixture(f)
	shop, blog := ciFailedRun(1, ciShopID, "acme/shop"), ciFailedRun(2, ciBlogID, "acme/blog")
	f.CIHeld(shop)
	f.CIHeld(blog)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "list_ci", map[string]any{})
	short := func(r api.CIRun) api.CIRun {
		r.Failures = append([]api.CIFailure{}, r.Failures...)
		r.Failures[0].Words = strings.TrimSpace(strings.Repeat("expected <b> to equal 2; ", 12)) + "…"
		r.Failures[1].Words = "…" + strings.Repeat("a line of what it said\n", 12) + "FAIL shop"
		return r
	}
	want := `{"alarms":[{"repo":"acme/blog","ci_repo":"` + ciBlogID + `","since":"2026-10-23T11:00:00Z",` +
		`"words":"its warm copy can't be made ready: its install step failed","run":"` + ciRunID(9) + `"}],` +
		`"repositories":` + ciList(ciShortRepos(repos)) + `,"runs":` + ciList([]api.CIRun{short(blog), short(shop)}) + `}`
	if isErr || text != want {
		t.Fatalf("list_ci answered\n%s\nwant\n%s", text, want)
	}
	if asked := ciCalls(f); !slices.Equal(asked, []string{"GET /v1/ci/repos", "GET /v1/ci/runs?limit=10"}) {
		t.Fatalf("asked %v", asked)
	}

	// one repository, by its path on its host: it alone, and its runs
	isErr, text = s.toolText(3, "list_ci", map[string]any{"repo": "github.com/acme/shop.git", "limit": 5})
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || string(got["repositories"]) != ciList(ciShortRepos(repos[:1])) ||
		got["alarms"] != nil {
		t.Fatalf("%s", text)
	}
	if asked := ciCalls(f)[2:]; !slices.Equal(asked, []string{"GET /v1/ci/repos", "GET /v1/ci/repos", "GET /v1/ci/runs?ci_repo=" + ciShopID + "&limit=5"}) {
		t.Fatalf("asked %v", asked)
	}

	if e := s.refused(4, "list_ci", map[string]any{"repo": "acme/none"}); e["code"] != "not_found" ||
		e["detail"] != "no repository acme/none is set up for CI: list_ci lists them" || e["status"] != nil {
		t.Fatalf("%v", e)
	}
	if e := s.refused(5, "list_ci", map[string]any{"limit": 51}); e["detail"] != "limit is between 1 and 50" {
		t.Fatalf("%v", e)
	}

	// asked for their settings: each repository whole, as the API gives it
	isErr, text = s.toolText(6, "list_ci", map[string]any{"settings": true})
	got = nil
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || string(got["repositories"]) != ciList(repos) {
		t.Fatalf("with settings: %s", text)
	}
	isErr, text = s.toolText(7, "list_ci", map[string]any{"repo": "acme/blog", "settings": true})
	got = nil
	if err := json.Unmarshal([]byte(text), &got); isErr || err != nil || string(got["repositories"]) != ciList(repos[1:]) {
		t.Fatalf("acme/blog with settings: %s", text)
	}
	ciAllAgents(t, f)
}

// setup_ci sets a repository up as it was asked; refresh_ci brings the worker of one, named by its path, up to its branch.
func TestSetupCIAndRefreshCI(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "setup_ci", map[string]any{"repo": " acme/api ", "host": "github.com", "branch": "dev", "cpus": 2})
	var made api.CIRepo
	if err := json.Unmarshal([]byte(text), &made); isErr || err != nil || text != compact(made) || made.ID != fmt.Sprintf("ci_%026d", 3) ||
		made.Worker.State != "making" || made.CPUs != 2 || made.MemoryGB != 8 {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("POST", "/v1/ci/repos"); string(r.Body) != `{"repo":"acme/api","host":"github.com","branch":"dev","cpus":2}` {
		t.Fatalf("asked %s", r.Body)
	}
	// (one set up already: the API's refusal, as it gave it)
	if e := s.refused(3, "setup_ci", map[string]any{"repo": "acme/shop"}); e["code"] != "conflict" || e["status"] != 409.0 {
		t.Fatalf("%v", e)
	}

	// (and what to do next: wait for it with watch_ci - of a worker never ready, until it is)
	isErr, text = s.toolText(4, "refresh_ci", map[string]any{"repo": "acme/shop"})
	var warming api.CIRepo
	next := `,"next":"watch_ci with repo ` + ciShopID + ` waits until its worker is ready"}`
	if err := json.Unmarshal([]byte(text), &warming); isErr || err != nil || !strings.HasSuffix(text, next) ||
		strings.TrimSuffix(text, next)+"}" != compact(warming) || warming.ID != ciShopID || warming.Worker.State != "warming" {
		t.Fatalf("%s", text)
	}
	if _, asked := f.Last("POST", "/v1/ci/repos/"+ciShopID+"/refresh"); !asked {
		t.Fatal("not asked")
	}
	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"setup_ci", map[string]any{"repo": " "}, "say which repository: its path on its host, such as owner/name"},
		{"setup_ci", map[string]any{"repo": "acme/api", "cpus": -2}, "cpus is a number of CPUs, such as 2"},
		{"refresh_ci", map[string]any{}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{"refresh_ci", map[string]any{"repo": "acme/none"}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(10+i, c.tool, c.args); e["detail"] != c.want {
			t.Fatalf("%s %v: %v, want %q", c.tool, c.args, e, c.want)
		}
	}
	ciAllAgents(t, f)
}

// run_ci asks for the run it was told: of a commit or a branch, with a stack merged on it, or of the changes in a checkout - in the
// caller's sandbox, which the API finds, or in a machine named - and answers the run as the API began it.
func TestRunCIAsksForTheRunItWasTold(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	dev := f.AddMachine("dev", api.StateRunning)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	queued := api.CIRun{Object: "ci_run", ID: ciRunID(3), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "queued", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	for i, c := range []struct {
		args map[string]any
		want api.CIRunCreate
	}{
		{map[string]any{"repo": "acme/shop", "commit": ciCommit, "only_reached": true}, api.CIRunCreate{CIRepo: ciShopID, Commit: ciCommit, OnlyReached: true}},
		{map[string]any{"repo": ciShopID, "branch": "main", "stack": []any{map[string]any{"pull": 4}, map[string]any{"pull": 5, "head": ciCommit}}},
			api.CIRunCreate{CIRepo: ciShopID, Branch: "main", Stack: []api.CIStacked{{Pull: 4}, {Pull: 5, Head: api.Ptr(ciCommit)}}}},
		{map[string]any{"repo": "acme/shop", "path": "work/shop", "machine": "dev"}, api.CIRunCreate{CIRepo: ciShopID, Machine: dev.ID, Folder: "work/shop"}},
		{map[string]any{"repo": "acme/shop", "folder": "home/shop"}, api.CIRunCreate{CIRepo: ciShopID, Folder: "home/shop"}},
		// ("." finds the checkout by itself: in the caller's one sandbox, or in the machine named)
		{map[string]any{"repo": "acme/shop", "path": "."}, api.CIRunCreate{CIRepo: ciShopID, Folder: "."}},
		{map[string]any{"repo": "acme/shop", "path": ".", "machine": dev.ID}, api.CIRunCreate{CIRepo: ciShopID, Machine: dev.ID}},
		// (a checkout kept checking: run again each time the machine settles with a newer change)
		{map[string]any{"repo": "acme/shop", "path": "work/shop", "machine": "dev", "keep_checking": true},
			api.CIRunCreate{CIRepo: ciShopID, Machine: dev.ID, Folder: "work/shop", KeepChecking: true}},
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
		{map[string]any{"path": "work/shop"}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": "acme/shop", "path": "work/a", "folder": "work/b"}, "give path alone: folder is the same"},
		{map[string]any{"repo": "acme/shop", "path": "work/a", "commit": ciCommit}, "give path, or commit or branch: the changes in a checkout are checked on the commit they grew from"},
		{map[string]any{"repo": "acme/shop", "machine": "dev", "branch": "main"}, "give path, or commit or branch: the changes in a checkout are checked on the commit they grew from"},
		{map[string]any{"repo": "acme/shop", "path": "work/a", "stack": []any{map[string]any{"pull": 1}}}, "give path, or stack: a stack's pull requests are merged on a pushed commit"},
		{map[string]any{"repo": "acme/shop", "path": "work/a", "machine": "nobody"},
			`no machine has the id or name "nobody" in Test Person; a machine of another workspace needs a key, or a sign-in, made there`},
		{map[string]any{"repo": "acme/none", "commit": ciCommit}, "no repository acme/none is set up for CI: list_ci lists them"},
		{map[string]any{"repo": "acme/shop", "commit": ciCommit, "keep_checking": true}, "give keep_checking with path: it keeps checking the changes in a checkout"},
		{map[string]any{"repo": "acme/shop", "path": "~/code/shop", "keep_checking": true},
			"keep_checking keeps checking a checkout in your sandbox or a machine: a folder of this computer is sent once, so run run_ci again after a change"},
	} {
		if e := s.refused(20+i, "run_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	ciAllAgents(t, f)
}

// watch_ci waits for a run as the hosted server waits - asked at once, then again once it differs from what was seen - and answers
// it as the API answered it, saying first where its repository's runs can't start.
func TestWatchCIFollowsARunToItsEnd(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	going := api.CIRun{Object: "ci_run", ID: ciRunID(1), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "running", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	going.Steps.Total, going.Steps.Passed = 3, 1
	ended := ciFailedRun(1, ciShopID, "acme/shop")
	f.CIHeld(going, ended)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "watch_ci", map[string]any{"run": ciRunID(1), "timeout_s": 30})
	if isErr || text != compact(ended) || !strings.Contains(text, "expected <b> to equal 2") {
		t.Fatalf("%s", text)
	}
	var waits []url.Values
	for _, r := range f.Requests() {
		if r.Path == "/v1/ci/runs/"+ciRunID(1)+"/wait" {
			waits = append(waits, r.Query)
		}
	}
	if len(waits) != 2 || waits[0].Encode() != "timeout_s=30" || waits[1].Get("since") != "1" || waits[1].Get("state") != "running" {
		t.Fatalf("waited %v", waits)
	}

	blog := ciFailedRun(2, ciBlogID, "acme/blog")
	f.CIHeld(blog)
	isErr, text = s.toolText(3, "watch_ci", map[string]any{"run": ciRunID(2), "timeout_s": 0})
	want := `{"alarm":{"repo":"acme/blog","ci_repo":"` + ciBlogID + `","since":"2026-10-23T11:00:00Z",` +
		`"words":"its warm copy can't be made ready: its install step failed","run":"` + ciRunID(9) + `"},` + compact(blog)[1:]
	if isErr || text != want {
		t.Fatalf("%s\nwant\n%s", text, want)
	}
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"run": "cir_1"}, "say which run: its id (cir_...)"},
		{map[string]any{"run": ciRunID(1), "timeout_s": 111}, "timeout_s is between 0 and 110"},
		{map[string]any{"run": ciRunID(1), "timeout_s": -1}, "timeout_s is between 0 and 110"},
		{map[string]any{"run": ciRunID(8)}, "no such CI run"},
	} {
		if e := s.refused(10+i, "watch_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	ciAllAgents(t, f)
}

// watch_ci with until "failure" answers at the run's first failure, said the moment its step fails, while its other steps still
// run - as the hosted server's does - and with no until goes on to the run's end; until is "end" or "failure".
func TestWatchCIUntilFailureAnswersAtTheFirstFailure(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	going := api.CIRun{Object: "ci_run", ID: ciRunID(1), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "running", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	going.Steps.Total, going.Steps.Passed = 3, 1
	failing := ciFailedRun(1, ciShopID, "acme/shop")
	failing.State, failing.EndedAt, failing.Machine, failing.KeptUntil = "running", nil, nil, nil
	failing.Steps.Total, failing.Steps.Passed, failing.Steps.Failed = 3, 1, 1
	ended := ciFailedRun(1, ciShopID, "acme/shop")
	f.CIHeld(going, failing, ended)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "watch_ci", map[string]any{"run": ciRunID(1), "until": "failure", "timeout_s": 30})
	if isErr || text != compact(failing) || !strings.Contains(text, `"state":"running"`) {
		t.Fatalf("until its first failure: %s", text)
	}
	if isErr, text = s.toolText(3, "watch_ci", map[string]any{"run": ciRunID(1), "until": "end", "timeout_s": 30}); isErr || text != compact(ended) {
		t.Fatalf("to its end: %s", text)
	}
	if e := s.refused(4, "watch_ci", map[string]any{"run": ciRunID(1), "until": "never"}); e["detail"] != `until is "end" or "failure"` {
		t.Fatalf("until never: %v", e)
	}
	ciAllAgents(t, f)
}

// A failure said early - a Go test a change breaks, said while its step still runs - fails no step, and its step may take it back:
// watch_ci until "failure" answers at a step's own failure, never at one said early, as the hosted one does, each wait after the
// first saying how many failures were seen; and where the step takes it back and the run passes, at the run's end.
func TestWatchCIUntilFailureAnswersAtAStepsFailureNeverAtOneSaidEarly(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	going := api.CIRun{Object: "ci_run", ID: ciRunID(1), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "running", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	going.Steps.Total, going.Steps.Passed = 3, 1
	file, line, logPath := "calc/add_test.go", 12, "logs/go-test.log"
	early := going
	early.Failures = []api.CIFailure{{Step: "go-test", File: &file, Line: &line, Words: "add_test.go:12: got 3, want 4", Early: true,
		Test: "TestAdd"}}
	failing := going
	failing.Steps.Failed = 1
	failing.Failures = []api.CIFailure{{Step: "go-test", File: &file, Line: &line, Words: "--- FAIL: TestAdd", Log: &logPath}}
	f.CIHeld(going, early, failing, ciFailedRun(1, ciShopID, "acme/shop"))
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "watch_ci", map[string]any{"run": ciRunID(1), "until": "failure", "timeout_s": 30})
	if isErr || text != compact(failing) || strings.Contains(text, `"early":true`) {
		t.Fatalf("until a step's failure, past one said early: %s", text)
	}
	if waits := f.CIWaits(); len(waits) != 3 || strings.Contains(waits[0], "failures=") || !strings.Contains(waits[1], "failures=0") ||
		!strings.Contains(waits[2], "failures=1") {
		t.Fatalf("its waits: %v", waits)
	}
	// (a failure said early that its step takes back, as it passes: answered at the run's end, which passed)
	passing := going
	passing.Steps.Passed = 2
	passed := going
	passed.State, passed.Steps.Passed = "passed", 3
	f.CIHeld(going, early, passing, passed)
	if isErr, text = s.toolText(3, "watch_ci", map[string]any{"run": ciRunID(1), "until": "failure", "timeout_s": 30}); isErr ||
		text != compact(passed) {
		t.Fatalf("until a failure, past one said early that its step took back: %s", text)
	}
	ciAllAgents(t, f)
}

// open_ci_machine gives a failed run's copy - where its repository is in it, its failures, and how a step is run again there, in
// words that name no path of the server's own - kept longer where asked; refused where the repository keeps its runs from agents.
func TestOpenCIMachineGivesAFailedRunsCopy(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	run := ciFailedRun(1, ciShopID, "acme/shop")
	f.CIHeld(run)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	next := `run_command in that copy (machine, its id) with shell "cd $HOME/ci/repo && <a failing step's command>" runs that step again; ` +
		`read_file reads its files, under repository_folder`
	isErr, text := s.toolText(2, "open_ci_machine", map[string]any{"run": ciRunID(1)})
	want := compact(map[string]any{"machine": *run.Machine, "kept_until": run.KeptUntil, "repository_folder": "home/ci/repo",
		"failures": run.Failures, "commit": run.Commit, "next": next})
	if isErr || text != want || strings.Contains(text, `cd /`) {
		t.Fatalf("%s\nwant\n%s", text, want)
	}

	isErr, body := s.tool(3, "open_ci_machine", map[string]any{"run": ciRunID(1), "keep_minutes": 120})
	if r, _ := f.Last("POST", "/v1/ci/runs/"+ciRunID(1)+"/keep"); isErr || string(r.Body) != `{"minutes":120}` || body["kept_until"] != "2026-10-23T14:00:00Z" {
		t.Fatalf("%v, asked %s", body, r.Body)
	}

	f.CIHeld(ciFailedRun(2, ciBlogID, "acme/blog"))
	if e := s.refused(4, "open_ci_machine", map[string]any{"run": ciRunID(2), "keep_minutes": 60}); e["code"] != "forbidden" || e["status"] != nil ||
		e["detail"] != "acme/blog's setting agents_rerun is off: agents may not re-run its runs or open the failed ones - a person may, or may turn it on" {
		t.Fatalf("%v", e)
	}
	if _, kept := f.Last("POST", "/v1/ci/runs/"+ciRunID(2)+"/keep"); kept {
		t.Fatal("kept for an agent its repository keeps its runs from")
	}

	passed := api.CIRun{Object: "ci_run", ID: ciRunID(3), CIRepo: ciShopID, Repo: "acme/shop", Why: "push", State: "passed", CreatedAt: ciSince,
		Stack: []api.CIStacked{}}
	f.CIHeld(passed)
	if e := s.refused(5, "open_ci_machine", map[string]any{"run": ciRunID(3)}); e["code"] != "not_found" ||
		e["detail"] != "this run keeps no copy: only a failed run's is kept, for 30 minutes after it ends" {
		t.Fatalf("%v", e)
	}
	if e := s.refused(6, "open_ci_machine", map[string]any{"run": "m_1"}); e["detail"] != "say which run: its id (cir_...)" {
		t.Fatalf("%v", e)
	}
	ciAllAgents(t, f)
}

// rerun_ci runs a run again - all of it, or one job alone - and start_ci starts a run that waits for a person; each answers the run
// as the API answered it.
func TestRerunCIAndStartCI(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	f.CIHeld(ciFailedRun(1, ciShopID, "acme/shop"))
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	again := api.CIRun{Object: "ci_run", ID: ciRunID(4), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "queued", CreatedAt: ciSince,
		RerunOf: api.Ptr(ciRunID(1)), Job: api.Ptr("test"), Stack: []api.CIStacked{}}
	f.CISteps(again)
	if isErr, text := s.toolText(2, "rerun_ci", map[string]any{"run": ciRunID(1), "job": "test"}); isErr || text != compact(again) {
		t.Fatalf("%s", text)
	}
	whole := again
	whole.ID, whole.Job = ciRunID(5), nil
	f.CISteps(whole)
	if isErr, text := s.toolText(3, "rerun_ci", map[string]any{"run": ciRunID(1), "job": " "}); isErr || text != compact(whole) {
		t.Fatalf("%s", text)
	}
	if reruns := f.CIReruns(); len(reruns) != 2 || reruns[0] != (fakeapi.CIRerun{Run: ciRunID(1), Job: "test"}) ||
		reruns[1] != (fakeapi.CIRerun{Run: ciRunID(1)}) {
		t.Fatalf("%v", reruns)
	}

	waiting := api.CIRun{Object: "ci_run", ID: ciRunID(6), CIRepo: ciShopID, Repo: "acme/shop", Why: "pull_request", State: "waiting",
		PullRequest: api.Ptr(12), CreatedAt: ciSince, Stack: []api.CIStacked{}}
	started := waiting
	started.State = "queued"
	f.CIHeld(waiting, started)
	if isErr, text := s.toolText(4, "start_ci", map[string]any{"run": ciRunID(6)}); isErr || text != compact(started) {
		t.Fatalf("%s", text)
	}
	if e := s.refused(5, "start_ci", map[string]any{"run": ciRunID(6)}); e["code"] != "conflict" || e["status"] != 409.0 {
		t.Fatalf("%v", e)
	}
	if starts := f.CIStarts(); !slices.Equal(starts, []string{ciRunID(6)}) {
		t.Fatalf("%v", starts)
	}
	for i, c := range []struct {
		tool string
		args map[string]any
	}{{"rerun_ci", map[string]any{"run": "x"}}, {"start_ci", map[string]any{}}} {
		if e := s.refused(10+i, c.tool, c.args); e["detail"] != "say which run: its id (cir_...)" {
			t.Fatalf("%v", e)
		}
	}
	ciAllAgents(t, f)
}

// set_ci changes the settings given, and only them, as the hosted server asks the API to change them.
func TestSetCIChangesTheSettingsGiven(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, body := s.tool(2, "set_ci", map[string]any{"repo": "acme/shop", "timeout": "1h", "paused": false, "cpus": 2, "forks": "sealed",
		"oidc": false, "new_badge": false, "alerts": map[string]any{"failed": false, "email": true}})
	if isErr || body["timeout"] != "1h" || body["cpus"] != 2.0 || body["id"] != ciShopID {
		t.Fatalf("%v", body)
	}
	patches := f.CIPatches()
	if len(patches) != 1 || patches[0].ID != ciShopID ||
		compact(patches[0].Body) != `{"alerts":{"email":true,"failed":false},"cpus":2,"forks":"sealed","oidc":false,"paused":false,"timeout":"1h"}` {
		t.Fatalf("asked %+v", patches)
	}
	nothing := "say a setting to change: timeout, keep, new_badge, paused, skip_marked, cancel_older, cpus, webhook, webhook_on, alerts, forks, " +
		"first_timers, oidc, queue, queue_branches, queue_depth, queue_method, queue_retry_off, fix_clashes, fix_scope, fix_failures, fix_model, fix_cap_usd, " +
		"fix_month_usd or revert_breaks"
	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"repo": "acme/shop"}, nothing},
		{map[string]any{"repo": "acme/shop", "new_badge": false}, nothing},
		{map[string]any{"repo": "acme/shop", "alerts": map[string]any{}}, nothing},
		{map[string]any{"timeout": "1h"}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": "acme/shop", "colour": "red"}, `no argument "colour" here`},
		{map[string]any{"repo": "acme/none", "paused": true}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(10+i, "set_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	if len(f.CIPatches()) != 1 {
		t.Fatal("a refused call changed something")
	}
	ciAllAgents(t, f)
}

// The merge queue's tools ask the API what the hosted server asks, and answer as it answered: add_to_ci_queue adds a pull request
// - first, with jump, saying how many tests started again - list_ci_queue reads a branch's line or one pull request's entry,
// remove_from_ci_queue takes one out, and set_ci changes the queue's settings and the clash fixer's.
func TestCIQueueToolsAskWhatTheHostedServerAsks(t *testing.T) {
	f := fakeapi.New(t)
	repos := ciFixture(f)
	repos[0].Queue = "on"
	f.CIRepos(repos...)
	tested := api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: ciShopID, Repo: "acme/shop", Pull: 131, Title: "Pull request #131",
		Branch: "main", State: "testing", Words: "Testing", Ahead: []int{}, AddedAt: ciSince}
	f.CIQueueEntries(ciShopID, tested)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	one, two := 1, 2
	added := api.CIQueueEntry{Object: "ci_queue_entry", CIRepo: ciShopID, Repo: "acme/shop", Pull: 132, Title: "Pull request #132",
		Branch: "main", Place: &one, State: "waiting", Words: "Waiting to be tested", Ahead: []int{}, Jumped: true}
	answer := added
	answer.Restarted = &one
	if isErr, text := s.toolText(2, "add_to_ci_queue", map[string]any{"repo": "acme/shop", "pull": 132, "jump": true}); isErr || text != compact(answer) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("POST", "/v1/ci/repos/"+ciShopID+"/queue"); string(r.Body) != `{"jump":true,"pull":132}` {
		t.Fatalf("asked %s", r.Body)
	}
	tested.Place = &two
	line := api.CIQueue{Object: "ci_queue", CIRepo: ciShopID, Repo: "acme/shop", Branch: "main", By: "wheelflow", On: true, Depth: 5,
		Method: "merge", Testing: 1, Waiting: 1, Entries: []api.CIQueueEntry{added, tested}}
	if isErr, text := s.toolText(3, "list_ci_queue", map[string]any{"repo": "acme/shop"}); isErr || text != compact(line) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/ci/repos/"+ciShopID+"/queue"); r.Query.Encode() != "" {
		t.Fatalf("asked %s", r.Query.Encode())
	}
	if isErr, text := s.toolText(4, "list_ci_queue", map[string]any{"repo": ciShopID, "branch": " main "}); isErr || text != compact(line) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/ci/repos/"+ciShopID+"/queue"); r.Query.Encode() != "branch=main" {
		t.Fatalf("asked %s", r.Query.Encode())
	}
	if isErr, text := s.toolText(5, "list_ci_queue", map[string]any{"repo": "acme/shop", "pull": 131}); isErr || text != compact(tested) {
		t.Fatalf("%s", text)
	}
	left, why := tested, "removed"
	left.Place, left.State, left.Why, left.Words = nil, "left", &why, "Taken out of the line by a person"
	if isErr, text := s.toolText(6, "remove_from_ci_queue", map[string]any{"repo": "acme/shop", "pull": 131}); isErr || text != compact(left) {
		t.Fatalf("%s", text)
	}
	if asked := f.CIQueueAsked(); len(asked) != 2 || asked[0] != (fakeapi.CIQueueAsk{Repo: ciShopID, Act: "add", Pull: 132, Jump: true}) ||
		asked[1] != (fakeapi.CIQueueAsk{Repo: ciShopID, Act: "remove", Pull: 131}) {
		t.Fatalf("%+v", asked)
	}
	if e := s.refused(7, "remove_from_ci_queue", map[string]any{"repo": "acme/shop", "pull": 99}); e["code"] != "not_found" || e["status"] != 404.0 {
		t.Fatalf("%v", e)
	}
	if e := s.refused(8, "add_to_ci_queue", map[string]any{"repo": "acme/blog", "pull": 4}); e["code"] != "conflict" || e["status"] != 409.0 {
		t.Fatalf("%v", e)
	}

	isErr, body := s.tool(9, "set_ci", map[string]any{"repo": "acme/shop", "queue": "on", "queue_branches": []string{"main", "release"},
		"queue_depth": 3, "queue_method": "rebase", "queue_retry_off": true, "fix_clashes": "off", "fix_scope": "clashes", "fix_cap_usd": 1.5,
		"fix_month_usd": 20, "fix_failures": "off", "revert_breaks": "off"})
	if isErr || body["queue_depth"] != 3.0 || body["queue_method"] != "rebase" || body["fix_cap_usd"] != 1.5 {
		t.Fatalf("%v", body)
	}
	patches := f.CIPatches()
	if len(patches) != 1 || patches[0].ID != ciShopID || compact(patches[0].Body) != `{"fix_cap_usd":1.5,"fix_clashes":"off","fix_failures":"off","fix_month_usd":20,`+
		`"fix_scope":"clashes","queue":"on","queue_branches":["main","release"],"queue_depth":3,"queue_method":"rebase","queue_retry_off":true,"revert_breaks":"off"}` {
		t.Fatalf("asked %+v", patches)
	}

	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_ci_queue", map[string]any{"branch": "main"}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{"list_ci_queue", map[string]any{"repo": "acme/shop", "pull": 131, "branch": "main"}, "say branch or pull, not both: a pull request's entry says its branch"},
		{"add_to_ci_queue", map[string]any{"repo": "acme/shop"}, "say which pull request: its number, such as 12"},
		{"add_to_ci_queue", map[string]any{"pull": 3}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{"remove_from_ci_queue", map[string]any{"repo": "acme/shop", "pull": 0}, "say which pull request: its number, such as 12"},
		{"add_to_ci_queue", map[string]any{"repo": "acme/shop", "pull": 3, "first": true}, `no argument "first" here`},
	} {
		if e := s.refused(20+i, c.tool, c.args); e["detail"] != c.want {
			t.Fatalf("%s %v: %v, want %q", c.tool, c.args, e, c.want)
		}
	}
	if len(f.CIQueueAsked()) != 2 {
		t.Fatal("a refused call asked the API")
	}
	ciAllAgents(t, f)
}

// The clash fixer's tools ask the API what the hosted server asks, and answer as it answered: fix_ci_clash asks for a fix - here
// failing at once, as one that can't begin does - list_ci_fixes reads fixes as asked, or one alone with its log after its own
// fields, and undo_ci_fix undoes one that pushed, refused one that did not.
func TestCIFixToolsAskWhatTheHostedServerAsks(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	after, undoUntil := strings.Repeat("b", 40), ciSince.Add(25*time.Hour)
	pushed := api.CIFix{Object: "ci_fix", ID: fmt.Sprintf("cfx_%026d", 90), CIRepo: ciShopID, Repo: "acme/shop", Pull: 7, PullBranch: "pr-7",
		Branch: "main", State: "pushed", Words: "Kept both sides of the cart's total.", HeadBefore: strings.Repeat("a", 40), HeadAfter: &after,
		Files: []api.CIFixFile{{Path: "shop/cart.go", Clashes: 1, Lines: 4, Chose: "both sides"}}, Turns: 3, TookMS: 41000,
		StartedBy: api.CIFixStarter{By: "person"}, CreatedAt: ciSince, UndoUntil: &undoUntil}
	f.CIFixesHeld(pushed)
	code := 0
	log := api.CIFixLog{Object: "ci_fix_log", CIFix: pushed.ID, Steps: []api.CIFixStep{
		{At: ciSince, Kind: "merge", What: "git merge origin/main", Code: &code, TookMS: 300, Output: "CONFLICT (content): shop/cart.go"},
		{At: ciSince.Add(time.Minute), Kind: "push", What: "pushed to pr-7", TookMS: 900}}}
	f.CIFixLogHeld(pushed.ID, log)
	noKey := "no_key"
	f.CIFixWillEnd(api.CIFix{State: "failed", Why: &noKey, Words: "The account keeps no Anthropic key.", Files: []api.CIFixFile{}, CreatedAt: ciSince})
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	failed := api.CIFix{Object: "ci_fix", ID: fmt.Sprintf("cfx_%026d", 1), CIRepo: ciShopID, Repo: "acme/shop", Pull: 12, PullBranch: "pr-12",
		Branch: "main", State: "failed", Why: &noKey, Words: "The account keeps no Anthropic key.", Files: []api.CIFixFile{},
		HeadBefore: strings.Repeat("a", 40), StartedBy: api.CIFixStarter{By: "person"}, CreatedAt: ciSince}
	if isErr, text := s.toolText(2, "fix_ci_clash", map[string]any{"repo": "acme/shop", "pull": 12}); isErr || text != compact(failed) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("POST", "/v1/ci/fixes"); string(r.Body) != `{"ci_repo":"`+ciShopID+`","pull":12}` {
		t.Fatalf("asked %s", r.Body)
	}
	if isErr, text := s.toolText(3, "list_ci_fixes", map[string]any{"repo": "acme/shop", "pull": 7, "state": "pushed", "limit": 5}); isErr ||
		text != ciList([]api.CIFix{pushed}) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/ci/fixes"); r.Query.Encode() != "ci_repo="+ciShopID+"&limit=5&pull=7&state=pushed" {
		t.Fatalf("asked %s", r.Query.Encode())
	}
	if isErr, text := s.toolText(4, "list_ci_fixes", map[string]any{}); isErr || text != ciList([]api.CIFix{failed, pushed}) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/ci/fixes"); r.Query.Encode() != "" {
		t.Fatalf("asked %s", r.Query.Encode())
	}
	if isErr, text := s.toolText(5, "list_ci_fixes", map[string]any{"fix": pushed.ID}); isErr || text != compact(pushed) {
		t.Fatalf("%s", text)
	}
	whole := strings.TrimSuffix(compact(pushed), "}") + `,"log":` + compact(log) + `}`
	if isErr, text := s.toolText(6, "list_ci_fixes", map[string]any{"fix": " " + pushed.ID + " ", "log": true}); isErr || text != whole {
		t.Fatalf("%s", text)
	}

	undone := pushed
	undone.State, undone.UndoUntil, undone.Words = "undone", nil, "Undone by a person: pr-7 set back to aaaaaaaa."
	if isErr, text := s.toolText(7, "undo_ci_fix", map[string]any{"fix": pushed.ID}); isErr || text != compact(undone) {
		t.Fatalf("%s", text)
	}
	if e := s.refused(8, "undo_ci_fix", map[string]any{"fix": failed.ID}); e["code"] != "conflict" || e["status"] != 409.0 ||
		!strings.Contains(e["detail"].(string), "only a fix that pushed is undone") {
		t.Fatalf("%v", e)
	}
	if e := s.refused(9, "list_ci_fixes", map[string]any{"fix": fmt.Sprintf("cfx_%026d", 404)}); e["code"] != "not_found" {
		t.Fatalf("%v", e)
	}
	if asked := f.CIFixAsked(); len(asked) != 2 || asked[0] != (fakeapi.CIFixAsk{Repo: ciShopID, Act: "fix", Pull: 12}) ||
		asked[1] != (fakeapi.CIFixAsk{Repo: ciShopID, Act: "undo", Pull: 7, Fix: pushed.ID}) {
		t.Fatalf("%+v", asked)
	}

	calls := len(ciCalls(f))
	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"fix_ci_clash", map[string]any{"repo": "acme/shop"}, "say which pull request: its number, such as 12"},
		{"fix_ci_clash", map[string]any{"pull": 12}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{"list_ci_fixes", map[string]any{"pull": 7}, "pull goes with repo: a pull request's number is its repository's"},
		{"list_ci_fixes", map[string]any{"log": true}, "log goes with fix: one fix's steps"},
		{"list_ci_fixes", map[string]any{"fix": pushed.ID, "repo": "acme/shop"}, "say fix alone, or repo, pull, state and limit: a fix's id names it"},
		{"undo_ci_fix", map[string]any{"fix": " "}, "say which fix: its id (cfx_...), as fix_ci_clash and list_ci_fixes say it"},
		{"undo_ci_fix", map[string]any{"fix": "cfx/1"}, `"cfx/1" is not a clash fix id`},
	} {
		if e := s.refused(20+i, c.tool, c.args); e["detail"] != c.want {
			t.Fatalf("%s %v: %v, want %q", c.tool, c.args, e, c.want)
		}
	}
	if len(ciCalls(f)) != calls {
		t.Fatalf("a refused call asked the API: %v", ciCalls(f)[calls:])
	}
	ciAllAgents(t, f)
}

// A run's tests and files are the API's pages as it answered them; a file is read as read_file reads a machine's.
func TestCITestsAndFilesAreTheAPIsPages(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	run := ciRunID(1)
	f.CIHeld(ciFailedRun(1, ciShopID, "acme/shop"))
	step, file, line, words := "test", "shop/cart_test.go", 41, "expected <b> to equal 2"
	counts := api.CITestCounts{Passed: 2, Failed: 1}
	failed := api.CITest{Name: "TestCart", Suite: "acme/shop", State: "failed", MS: 12, Step: &step, File: &file, Line: &line, Words: &words}
	a, b := api.CITest{Name: "TestA", Suite: "acme/shop", State: "passed", MS: 3}, api.CITest{Name: "TestB", Suite: "acme/shop", State: "passed", MS: 4}
	f.CITests(run, counts, failed, a, b)
	f.CIFiles(run, map[string]string{"dist/app.js": "console.log(1)", "coverage/lcov.info": "TN:\n", "dist/logo.png": "\x89PNG\r\n\x1a\n\x00\x00"}, 2,
		"2 files were left out: past 25 MB packed")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	page := func(data any, next *string) map[string]any {
		return map[string]any{"object": "list", "data": data, "next": next, "counts": counts, "left_out": 0}
	}
	isErr, text := s.toolText(2, "list_ci_tests", map[string]any{"run": run, "state": "passed", "q": " Test ", "limit": 1})
	if isErr || text != compact(page([]api.CITest{a}, api.Ptr("2"))) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/ci/runs/"+run+"/tests"); r.Query.Encode() != "limit=1&q=Test&state=passed" {
		t.Fatalf("asked %v", r.Query)
	}
	isErr, text = s.toolText(3, "list_ci_tests", map[string]any{"run": run, "state": "passed", "after": "2"})
	if isErr || text != compact(page([]api.CITest{b}, nil)) {
		t.Fatalf("%s", text)
	}
	if isErr, text = s.toolText(4, "list_ci_tests", map[string]any{"run": run}); isErr || text != compact(page([]api.CITest{failed, a, b}, nil)) {
		t.Fatalf("%s", text)
	}

	isErr, text = s.toolText(5, "list_ci_files", map[string]any{"run": run, "limit": 2})
	want := compact(map[string]any{"object": "list", "data": []api.CIFile{{Name: "coverage/lcov.info", Size: 4}, {Name: "dist/app.js", Size: 14}},
		"next": "2", "left_out": 2, "words": "2 files were left out: past 25 MB packed"})
	if isErr || text != want {
		t.Fatalf("%s", text)
	}

	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"run": run, "path": "dist/app.js"}, `{"path":"dist/app.js","size":14,"encoding":"text","content":"console.log(1)","truncated":false}`},
		{map[string]any{"run": run, "path": "dist/app.js", "max_bytes": 7}, `{"path":"dist/app.js","size":14,"encoding":"text","content":"console","truncated":true}`},
		{map[string]any{"run": run, "path": "dist/logo.png"}, `{"path":"dist/logo.png","size":10,"encoding":"base64","content":"iVBORw0KGgoAAA==","truncated":false}`},
	} {
		if isErr, text := s.toolText(10+i, "read_ci_file", c.args); isErr || text != c.want {
			t.Fatalf("%v: %s, want %s", c.args, text, c.want)
		}
	}
	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"read_ci_file", map[string]any{"run": run, "path": "../etc/passwd"}, "path is a file's name as list_ci_files says it, such as dist/app.js"},
		{"read_ci_file", map[string]any{"run": run, "path": "dist/"}, "path is a file's name as list_ci_files says it, such as dist/app.js"},
		{"read_ci_file", map[string]any{"run": run, "path": "dist/app.js", "max_bytes": 0}, "max_bytes is between 1 and 8388608"},
		{"read_ci_file", map[string]any{"run": run, "path": "dist/none.js"}, "this run saved no file of that name"},
		{"list_ci_tests", map[string]any{"run": run, "state": "broken"}, "state is passed, failed, skipped or flaky"},
		{"list_ci_tests", map[string]any{"run": run, "limit": 201}, "limit is between 1 and 200"},
		{"list_ci_files", map[string]any{"run": run, "limit": -1}, "limit is between 1 and 200"},
		{"list_ci_files", map[string]any{"run": "cir_"}, "say which run: its id (cir_...)"},
	} {
		if e := s.refused(20+i, c.tool, c.args); e["detail"] != c.want {
			t.Fatalf("%s %v: %v, want %q", c.tool, c.args, e, c.want)
		}
	}
	ciAllAgents(t, f)
}

// CD's tools find an environment by its name in the repository named, ask the API what the hosted server asks, and answer what it
// answered. An agent's promotion waits for a person, as every call of wm-mcp's is marked as an agent's.
func TestCDToolsAskWhatTheHostedServerAsks(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	live := api.CDRelease{Object: "cd_release", ID: cdReleaseID(1), Environment: cdEnvID(1), EnvironmentName: "staging", CIRepo: ciShopID,
		Repo: "acme/shop", Commit: api.Ptr(ciCommit), State: "live", MadeAt: ciSince, LiveAt: &ciSince}
	envs := []api.CDEnvironment{
		{Object: "cd_environment", ID: cdEnvID(1), CIRepo: ciShopID, Repo: "acme/shop", Name: "staging", URL: "https://staging.example.com",
			Live: &live, Kept: []api.CDRelease{}, Waiting: []api.CDRelease{}, CreatedAt: ciSince},
		{Object: "cd_environment", ID: cdEnvID(2), CIRepo: ciShopID, Repo: "acme/shop", Name: "production", URL: "https://shop.example.com",
			Approval: true, WaitS: 3600, Kept: []api.CDRelease{}, Waiting: []api.CDRelease{}, CreatedAt: ciSince},
	}
	f.CDEnvironments(envs...)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	if isErr, text := s.toolText(2, "list_cd_environments", map[string]any{}); isErr || text != `{"environments":`+ciList(envs)+`}` {
		t.Fatalf("%s", text)
	}
	if isErr, text := s.toolText(3, "list_cd_environments", map[string]any{"repo": "acme/shop"}); isErr || text != `{"environments":`+ciList(envs)+`}` {
		t.Fatalf("%s", text)
	}
	if asked := ciCalls(f); !slices.Equal(asked, []string{"GET /v1/cd/environments", "GET /v1/ci/repos", "GET /v1/cd/environments?ci_repo=" + ciShopID}) {
		t.Fatalf("asked %v", asked)
	}

	preview := api.CDPreview{Object: "cd_preview", ID: fmt.Sprintf("cdp_%026d", 1), CIRepo: ciShopID, Repo: "acme/shop", PullRequest: 7,
		Branch: api.Ptr("fix-cart"), Commit: api.Ptr(ciCommit), State: "live", URL: api.Ptr("https://pr-7.shop.example.com"), CreatedAt: ciSince}
	f.CDPreviews(preview)
	if isErr, text := s.toolText(4, "get_preview", map[string]any{"repo": "acme/shop", "pull_request": 7}); isErr || text != compact(preview) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("GET", "/v1/cd/previews"); r.Query.Encode() != "ci_repo="+ciShopID+"&pull_request=7" {
		t.Fatalf("asked %v", r.Query)
	}
	f.CDPreviews()
	if e := s.refused(5, "get_preview", map[string]any{"repo": "acme/shop", "pull_request": 8}); e["code"] != "not_found" ||
		e["detail"] != "that pull request has no preview: one is made as it is opened or pushed to" {
		t.Fatalf("%v", e)
	}

	waiting := api.CDRelease{Object: "cd_release", ID: cdReleaseID(9), Environment: cdEnvID(2), EnvironmentName: "production", CIRepo: ciShopID,
		Repo: "acme/shop", Commit: api.Ptr(ciCommit), From: "staging", State: "waiting", Why: api.Ptr("the fix"), MadeAt: ciSince}
	waiting.By.Person, waiting.By.Agent = "acc_test", api.Ptr("wm-mcp")
	f.CDRelease(waiting)
	if isErr, text := s.toolText(6, "promote", map[string]any{"repo": "acme/shop", "environment": "Production", "from": "staging", "why": "the fix"}); isErr ||
		text != compact(waiting) {
		t.Fatalf("%s", text)
	}
	if isErr, text := s.toolText(7, "request_approval", map[string]any{"repo": "acme/shop", "environment": cdEnvID(2), "commit": ciCommit, "why": "ship the fix"}); isErr ||
		text != compact(waiting) {
		t.Fatalf("%s", text)
	}
	if asked := f.CDAsked(); len(asked) != 2 || asked[0] != (api.CDPromote{From: "staging", Why: "the fix"}) ||
		asked[1] != (api.CDPromote{Commit: ciCommit, Why: "ship the fix", Ask: true}) {
		t.Fatalf("asked %+v", asked)
	}
	// (the second named its environment by its id: nothing listed to find it)
	if asked := ciCalls(f); !slices.Equal(asked[len(asked)-4:], []string{"GET /v1/ci/repos", "GET /v1/cd/environments?ci_repo=" + ciShopID,
		"POST /v1/cd/environments/" + cdEnvID(2) + "/promote", "POST /v1/cd/environments/" + cdEnvID(2) + "/promote"}) {
		t.Fatalf("asked %v", asked)
	}

	back := live
	back.ID = cdReleaseID(0)
	f.CDRelease(back)
	if isErr, text := s.toolText(8, "rollback", map[string]any{"repo": "acme/shop", "environment": "staging", "release": cdReleaseID(0)}); isErr || text != compact(back) {
		t.Fatalf("%s", text)
	}
	if r, _ := f.Last("POST", "/v1/cd/environments/"+cdEnvID(1)+"/rollback"); string(r.Body) != `{"release":"`+cdReleaseID(0)+`"}` {
		t.Fatalf("asked %s", r.Body)
	}
	if isErr, _ := s.toolText(9, "rollback", map[string]any{"repo": "acme/shop", "environment": "staging"}); isErr {
		t.Fatal("rollback failed")
	}
	if r, _ := f.Last("POST", "/v1/cd/environments/"+cdEnvID(1)+"/rollback"); string(r.Body) != `{}` {
		t.Fatalf("asked %s", r.Body)
	}
	for i, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_preview", map[string]any{"repo": "acme/shop"}, "say which repository and which pull request's number"},
		{"promote", map[string]any{"repo": "acme/shop"}, "say which repository and which environment"},
		{"promote", map[string]any{"repo": "acme/shop", "environment": "nowhere"}, "the repository has no environment nowhere: list_cd_environments lists them"},
		{"request_approval", map[string]any{"repo": "acme/shop", "environment": "production"}, "say why, for the person who answers"},
		{"rollback", map[string]any{"repo": "acme/shop", "environment": "staging", "release": "cdr_1"}, "release is a release's id (cdr_...)"},
		{"list_cd_environments", map[string]any{"repo": "acme/none"}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(20+i, c.tool, c.args); e["detail"] != c.want {
			t.Fatalf("%s %v: %v, want %q", c.tool, c.args, e, c.want)
		}
	}
	if len(f.CDAsked()) != 2 {
		t.Fatal("a refused call asked for a promotion")
	}
	ciAllAgents(t, f)
}

// plain gives an answer of the API's as the hosted server gives it on: compact, its keys in the API's order, its characters and
// numbers as they were written, and with listed, a list whose data is null as an empty one - the top level's alone.
func TestPlainKeepsTheAPIsAnswerAsItIs(t *testing.T) {
	for _, c := range []struct {
		in     string
		listed bool
		want   string
	}{
		{"{\"z\": 1.50, \"a\": \"\\u003cb\\u003e & é\",\n \"m\": [true, null, {\"y\": 2, \"b\": []}]}\n", false, `{"z":1.50,"a":"<b> & é","m":[true,null,{"y":2,"b":[]}]}`},
		{`{"data": null, "next": null, "inner": {"data": null}}`, true, `{"data":[],"next":null,"inner":{"data":null}}`},
		{`{"data": null}`, false, `{"data":null}`},
		{`[1, 2]`, true, `[1,2]`},
	} {
		got, err := plain([]byte(c.in), c.listed)
		if err != nil || string(got) != c.want {
			t.Fatalf("%q: %s, %v; want %s", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{``, `{"a":1} {"b":2}`, `{"a":`, `[1,`} {
		if _, err := plain([]byte(bad), false); err == nil || !strings.HasPrefix(err.Error(), "the API's answer could not be read") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

// list_ci_days asks the API what the hosted server asks - a repository's runs by day, as many days as it says - and answers as it
// answered; days outside 1 to 31, or no repository, is refused before anything is asked.
func TestListCIDaysAsksWhatTheHostedServerAsks(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	none := map[string]int{}
	days := api.CIDays{Object: "ci_days", CIRepo: ciShopID, Repo: "acme/shop", Since: "2026-12-09", Until: "2026-12-10",
		CIDayCounts: api.CIDayCounts{Runs: 3, Passed: 1, Failed: 1, Errors: 1, ErrorCauses: map[string]int{"copy": 1}, StartedAgain: 2,
			StartedAgainCauses: map[string]int{"copy": 2}},
		Days: []api.CIDay{
			{Day: "2026-12-10", CIDayCounts: api.CIDayCounts{Runs: 3, Passed: 1, Failed: 1, Errors: 1, ErrorCauses: map[string]int{"copy": 1},
				StartedAgain: 2, StartedAgainCauses: map[string]int{"copy": 2}}},
			{Day: "2026-12-09", CIDayCounts: api.CIDayCounts{ErrorCauses: none, StartedAgainCauses: none}},
		}}
	f.CIDaysHeld(ciShopID, days)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, text := s.toolText(2, "list_ci_days", map[string]any{"repo": "acme/shop"}); isErr || text != compact(days) {
		t.Fatalf("%s", text)
	}
	if isErr, text := s.toolText(3, "list_ci_days", map[string]any{"repo": ciShopID, "days": 2}); isErr || text != compact(days) {
		t.Fatalf("%s", text)
	}
	if asked := f.CIDaysAsked(); len(asked) != 2 || asked[0] != "" || asked[1] != "days=2" {
		t.Fatalf("asked %q", asked)
	}
	if e := s.refused(4, "list_ci_days", map[string]any{"repo": "acme/shop", "days": 40}); e["detail"] != "days is between 1 and 31" {
		t.Fatalf("%v", e)
	}
	if e := s.refused(5, "list_ci_days", map[string]any{"days": 7}); e["detail"] != "say which repository: its CI id (ci_...) or its path, such as owner/name" {
		t.Fatalf("%v", e)
	}
	if len(f.CIDaysAsked()) != 2 {
		t.Fatal("a refused call asked the API")
	}
}

// list_ci_runners asks the API what the hosted server asks - a repository's runners, the repository named by its path or its id -
// and answers as it answered: each runner, how many of its computers are linked and how many of those are busy, and each computer
// as it said itself, with the run it works on; no token, as the API lists none. No repository, one not set up for CI and one the
// API does not know are refused in the words the other tools of a repository use, and nothing is asked of runners for them.
func TestListCIRunnersAsksWhatTheHostedServerAsks(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	run, seen := ciRunID(5), ciSince.Add(2*time.Hour)
	runners := []api.CIRunner{
		{Object: "ci_runner", ID: fmt.Sprintf("crn_%026d", 1), CIRepo: ciShopID, Name: "laptops", Linked: 2, Busy: 1, CreatedAt: ciSince,
			SeenAt: &seen, Computers: []api.CIRunnerComputer{
				{ID: "box-1", Version: "0.1.6", OS: "linux", Arch: "amd64", CPUs: 8, MemoryMB: 16384, DiskFreeMB: 51200, CIRun: &run, LinkedS: 90.5},
				{ID: "box-2", Version: "0.1.6", OS: "darwin", Arch: "arm64", CPUs: 10, MemoryMB: 32768, DiskFreeMB: 204800, LinkedS: 30},
			}},
		{Object: "ci_runner", ID: fmt.Sprintf("crn_%026d", 2), CIRepo: ciShopID, Name: "spare", Computers: []api.CIRunnerComputer{},
			CreatedAt: ciSince.Add(time.Hour)},
	}
	f.CIRunnersHeld(ciShopID, runners...)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	want := compact(map[string]any{"object": "list", "data": runners})
	for i, repo := range []string{"acme/shop", ciShopID} {
		if isErr, text := s.toolText(2+i, "list_ci_runners", map[string]any{"repo": repo}); isErr || text != want || strings.Contains(text, "token") {
			t.Fatalf("%s: %s", repo, text)
		}
	}
	listed := "GET /v1/ci/repos/" + ciShopID + "/runners"
	if asked := ciCalls(f); !slices.Equal(asked, []string{"GET /v1/ci/repos", listed, listed}) {
		t.Fatalf("asked %v", asked)
	}
	ciAllAgents(t, f)
	// (a repository with no runner: an empty list)
	if isErr, text := s.toolText(4, "list_ci_runners", map[string]any{"repo": ciBlogID}); isErr || text != `{"data":[],"object":"list"}` {
		t.Fatalf("%s", text)
	}
	before := len(ciCalls(f))
	for i, c := range []struct {
		args         map[string]any
		code, detail string
	}{
		{map[string]any{}, "invalid_request", "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": " "}, "invalid_request", "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": "acme/none"}, "not_found", "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(10+i, "list_ci_runners", c.args); e["code"] != c.code || e["detail"] != c.detail {
			t.Fatalf("%v: %v", c.args, e)
		}
	}
	if asked := ciCalls(f)[before:]; !slices.Equal(asked, []string{"GET /v1/ci/repos"}) {
		t.Fatalf("asked %v", asked)
	}
	gone := fmt.Sprintf("ci_%026d", 9)
	if e := s.refused(20, "list_ci_runners", map[string]any{"repo": gone}); e["code"] != "not_found" || e["status"] != 404.0 ||
		e["detail"] != "no such CI repository" {
		t.Fatalf("%v", e)
	}
}

// watch_ci of a repository waits until its worker is ready - made ready after ready_after, where said - and answers the repository
// as the API does, its worker's warm saying how far it has got, its alarm first where its runs can't start; refresh_ci says how to
// wait for it, with the time it was last ready; a run says the steps it runs now, and its steps, asked, once it has ended - as the
// hosted server's do (#1022: an agent asked a repository about 25 times whether its worker was ready, and a run's steps were said
// only once they ended).
func TestWatchCIWaitsForAWorkerAndSaysARunsSteps(t *testing.T) {
	f := fakeapi.New(t)
	repos := ciFixture(f)
	at := time.Date(2026, 12, 16, 4, 0, 0, 123456000, time.UTC)
	shop := repos[0]
	shop.Worker = api.CIWorker{State: "warming", ReadyAt: &at,
		Warm: &api.CIWarm{Doing: "steps", Step: api.Ptr("test a"), StepsDone: 3, Steps: 9, S: 41, AboutSLeft: api.Ptr(60.0)}}
	f.CIRepos(shop, repos[1])
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "refresh_ci", map[string]any{"repo": "acme/shop"})
	next := `,"next":"watch_ci with repo ` + ciShopID + ` and ready_after 2026-12-16T04:00:00.123456Z waits until its worker is ready again"}`
	if isErr || !strings.HasSuffix(text, next) || strings.TrimSuffix(text, next)+"}" != compact(shop) {
		t.Fatalf("%s", text)
	}
	isErr, text = s.toolText(3, "watch_ci", map[string]any{"repo": "acme/shop", "ready_after": "2026-12-16T04:00:00.123456Z", "timeout_s": 30})
	if isErr || text != compact(shop) ||
		!strings.Contains(text, `"warm":{"doing":"steps","step":"test a","steps_done":3,"steps":9,"s":41,"about_s_left":60}`) {
		t.Fatalf("%s", text)
	}
	if w := f.CIRepoWaits(); len(w) != 1 || w[0] != "ready_after=2026-12-16T04%3A00%3A00.123456Z&timeout_s=30" {
		t.Fatalf("waited %v", w)
	}
	// (one whose runs can't start: its alarm first)
	isErr, text = s.toolText(4, "watch_ci", map[string]any{"repo": ciBlogID, "timeout_s": 0})
	want := `{"alarm":{"repo":"acme/blog","ci_repo":"` + ciBlogID + `","since":"2026-10-23T11:00:00Z",` +
		`"words":"its warm copy can't be made ready: its install step failed","run":"` + ciRunID(9) + `"},` + compact(repos[1])[1:]
	if isErr || text != want {
		t.Fatalf("%s\nwant\n%s", text, want)
	}
	if w := f.CIRepoWaits(); len(w) != 2 || w[1] != "timeout_s=0" {
		t.Fatalf("waited %v", w)
	}

	// a run going says the steps it runs now, and no step list, asked or not...
	going := api.CIRun{Object: "ci_run", ID: ciRunID(3), CIRepo: ciShopID, Repo: "acme/shop", Why: "api", State: "running", CreatedAt: ciSince,
		Stack: []api.CIStacked{}, Running: []api.CIRunning{{Step: "test b", StartedAt: ciSince.Add(time.Minute), S: 12.5}}}
	going.Steps.Total, going.Steps.Passed = 3, 1
	f.CIHeld(going)
	isErr, text = s.toolText(5, "watch_ci", map[string]any{"run": ciRunID(3), "steps": true, "timeout_s": 0})
	if isErr || text != compact(going) || !strings.Contains(text, `"running":[{"step":"test b","started_at":"2026-10-23T11:01:00Z","s":12.5}]`) {
		t.Fatalf("%s", text)
	}
	// ...and one ended, its steps where they are asked for, as the run read alone says them
	ended := ciFailedRun(3, ciShopID, "acme/shop")
	steps := `[{"step":"test","state":"failed","s":2.5,"phase":"first"},{"step":"lint","state":"failed","s":0.75,"phase":"first"},` +
		`{"step":"build","state":"passed","s":31,"phase":"first"}]`
	if err := json.Unmarshal([]byte(steps), &ended.StepList); err != nil {
		t.Fatal(err)
	}
	f.CIHeld(ended)
	said := ended
	said.StepList = nil
	if isErr, text = s.toolText(6, "watch_ci", map[string]any{"run": ciRunID(3), "steps": true, "timeout_s": 0}); isErr ||
		text != strings.TrimSuffix(compact(said), "}")+`,"step_list":`+steps+`}` {
		t.Fatalf("%s", text)
	}
	if isErr, text = s.toolText(7, "watch_ci", map[string]any{"run": ciRunID(3), "timeout_s": 0}); isErr || text != compact(said) {
		t.Fatalf("%s", text)
	}

	for i, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, "say which run: its id (cir_...) - or a repository, to wait until its worker is ready"},
		{map[string]any{"run": ciRunID(1), "repo": "acme/shop"}, "say a run or a repository, not both"},
		{map[string]any{"repo": " "}, "say which repository: its CI id (ci_...) or its path, such as owner/name"},
		{map[string]any{"repo": "acme/shop", "until": "failure"}, "until and steps are a run's: a repository is waited for until its worker is ready"},
		{map[string]any{"repo": "acme/shop", "steps": true}, "until and steps are a run's: a repository is waited for until its worker is ready"},
		{map[string]any{"repo": "acme/shop", "ready_after": "yesterday"}, "ready_after is a time, as its worker's ready_at says one"},
		{map[string]any{"run": ciRunID(1), "ready_after": "2026-12-16T04:00:00Z"}, "ready_after is a repository's: a run is waited for until it ends"},
		{map[string]any{"repo": "acme/shop", "timeout_s": 111}, "timeout_s is between 0 and 110"},
		{map[string]any{"repo": "acme/none"}, "no repository acme/none is set up for CI: list_ci lists them"},
	} {
		if e := s.refused(10+i, "watch_ci", c.args); e["detail"] != c.want {
			t.Fatalf("%v: %v, want %q", c.args, e, c.want)
		}
	}
	if len(f.CIRepoWaits()) != 2 {
		t.Fatal("a refused call waited")
	}
	ciAllAgents(t, f)
}
