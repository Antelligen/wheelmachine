package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A harness whose API holds one repository set up for CI, acme/shop (ci_1), with no runner yet.
func newRunnersHarness(t *testing.T) *harness {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}},
		api.CIRepo{Object: "ci_repo", ID: "ci_2", Repo: "acme/blog", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	return h
}

// wm ci runners <repo> lists a repository's runners, the oldest first - each one's id, name, when it was made, its computers
// linked and busy and when one was last seen - then each computer linked, as it said itself; never a token, in any form.
func TestCIRunnersListsARepositorysRunnersAndTheirComputers(t *testing.T) {
	h := newRunnersHarness(t)
	seen, run := time.Date(2026, 10, 23, 12, 2, 0, 0, time.UTC), "cir_7"
	h.api.CIRunnersHeld("ci_1",
		api.CIRunner{Object: "ci_runner", ID: "crn_1", CIRepo: "ci_1", Name: "laptop", Token: "wmcr_" + strings.Repeat("7", 32),
			Linked: 2, Busy: 1, CreatedAt: time.Date(2026, 10, 20, 9, 30, 0, 0, time.UTC), SeenAt: &seen,
			Computers: []api.CIRunnerComputer{
				{ID: "box-1", Version: "0.1.6", OS: "linux", Arch: "amd64", CPUs: 8, MemoryMB: 16 << 10, DiskFreeMB: 100 << 10, CIRun: &run,
					LinkedS: 3700},
				{ID: "mac-2", Version: "0.1.6", OS: "darwin", Arch: "arm64", CPUs: 10, MemoryMB: 32 << 10, LinkedS: 50},
			}},
		api.CIRunner{Object: "ci_runner", ID: "crn_2", CIRepo: "ci_1", Name: "spare", Computers: []api.CIRunnerComputer{},
			CreatedAt: time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC)})
	r := h.wm("", "ci", "runners", "acme/shop").must(t, 0)
	rows := lines(r.stdout)
	want := []string{
		"ID NAME MADE LINKED BUSY LAST SEEN",
		"crn_1 laptop 2026-10-20 09:30 UTC 2 1 3m ago",
		"crn_2 spare 2026-10-22 08:00 UTC 0 0 never",
		"",
		"COMPUTER RUNNER SYSTEM CPUS MEMORY FREE DISK RUN LINKED FOR WM",
		"box-1 crn_1 linux/amd64 8 16.0 GiB 100.0 GiB cir_7 1h 01m 0.1.6",
		"mac-2 crn_1 darwin/arm64 10 32.0 GiB - free 50s 0.1.6",
	}
	if len(rows) != len(want) {
		t.Fatalf("listed:\n%s", r.stdout)
	}
	for i, row := range rows {
		if strings.Join(strings.Fields(row), " ") != want[i] {
			t.Fatalf("row %d is %q, want %q:\n%s", i, row, want[i], r.stdout)
		}
	}
	if col := strings.Index(rows[0], "LAST SEEN"); strings.Index(rows[1], "3m ago") != col || strings.Index(rows[2], "never") != col {
		t.Fatalf("columns are aligned:\n%s", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodGet, "/v1/ci/repos/ci_1/runners"); !ok {
		t.Fatalf("asked: %+v", h.api.Requests())
	}
	if r = h.wm("", "ci", "runners", "ls", "ci_1", "-q").must(t, 0); r.stdout != "crn_1\ncrn_2\n" {
		t.Fatalf("their ids: %q", r.stdout)
	}
	r = h.wm("", "ci", "runners", "ci_1", "--json").must(t, 0)
	var runners []api.CIRunner
	if err := json.Unmarshal([]byte(r.stdout), &runners); err != nil || len(runners) != 2 || len(runners[0].Computers) != 2 ||
		runners[0].Computers[0].CIRun == nil || *runners[0].Computers[0].CIRun != run || runners[1].SeenAt != nil {
		t.Fatalf("as JSON: %v\n%s", err, r.stdout)
	}
	if strings.Contains(r.stdout, "token") || strings.Contains(r.stdout, "wmcr_") {
		t.Fatalf("a token, listed:\n%s", r.stdout)
	}
	// a repository with none says how one is made
	if r = h.wm("", "ci", "runners", "acme/blog").must(t, 0); r.stdout != "No runner: wm ci runners add acme/blog makes one.\n" {
		t.Fatalf("none: %q", r.stdout)
	}
	if r = h.wm("", "ci", "runners", "acme/blog", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("none, as JSON: %q", r.stdout)
	}
}

// wm ci runners add makes a runner, called as --name says, and shows its token this once, said to be shown only now, with how a
// computer is started with it - the token in WM_CI_RUNNER_TOKEN or a file, never on the command line. -q gives the token alone,
// and --json the runner whole, saying on standard error that it is shown once. A list after shows no token.
func TestCIRunnersAddMakesOneAndShowsItsTokenOnce(t *testing.T) {
	h := newRunnersHarness(t)
	r := h.wm("", "ci", "runners", "add", "acme/shop", "--name", "laptop").must(t, 0)
	made := h.api.CIRunnersMade()
	if len(made) != 1 || made[0].Name != "laptop" || made[0].CIRepo != "ci_1" || !strings.HasPrefix(made[0].ID, "crn_") ||
		!strings.HasPrefix(made[0].Token, "wmcr_") {
		t.Fatalf("made: %+v", made)
	}
	tok := made[0].Token
	if strings.Count(r.stdout, tok) != 1 || strings.Contains(r.stderr, tok) {
		t.Fatalf("the token is shown once:\n%s%s", r.stdout, r.stderr)
	}
	for _, said := range []string{"id:", made[0].ID, "name:", "laptop", "token:", "The token is shown only this once: keep it as a secret",
		"\n  WM_CI_RUNNER_TOKEN=<token> wm ci runner\n", "\n  wm ci runner --token-file <file>\n"} {
		if !strings.Contains(r.stdout, said) {
			t.Fatalf("it did not say %q:\n%s", said, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "--token ") || strings.Contains(r.stdout, "runner "+tok) {
		t.Fatalf("it says to give the token on the command line:\n%s", r.stdout)
	}
	if rq, ok := h.api.Last(http.MethodPost, "/v1/ci/repos/ci_1/runners"); !ok || string(rq.Body) != `{"name":"laptop"}` {
		t.Fatalf("asked: %+v", rq)
	}
	// with no name, none is sent, and the API calls it runner
	h.wm("", "ci", "runners", "add", "ci_1").must(t, 0)
	if rq, _ := h.api.Last(http.MethodPost, "/v1/ci/repos/ci_1/runners"); len(rq.Body) != 0 {
		t.Fatalf("a name sent: %s", rq.Body)
	}
	if made = h.api.CIRunnersMade(); len(made) != 2 || made[1].Name != "runner" {
		t.Fatalf("made: %+v", made)
	}
	r = h.wm("", "ci", "runners", "add", "ci_1", "-q").must(t, 0)
	if made = h.api.CIRunnersMade(); len(made) != 3 || r.stdout != made[2].Token+"\n" || r.stderr != "" {
		t.Fatalf("-q: %q %q", r.stdout, r.stderr)
	}
	r = h.wm("", "ci", "runners", "add", "ci_1", "--json").must(t, 0)
	var one api.CIRunner
	if err := json.Unmarshal([]byte(r.stdout), &one); err != nil {
		t.Fatalf("as JSON: %v\n%s", err, r.stdout)
	}
	if made = h.api.CIRunnersMade(); len(made) != 4 || one.ID != made[3].ID || one.Token != made[3].Token ||
		!strings.Contains(r.stderr, "shown only this once") {
		t.Fatalf("as JSON:\n%s%s", r.stdout, r.stderr)
	}
	r = h.wm("", "ci", "runners", "acme/shop").must(t, 0)
	if len(lines(r.stdout)) != 5 || strings.Contains(r.stdout, "wmcr_") {
		t.Fatalf("listed:\n%s", r.stdout)
	}
}

// wm ci runners rm withdraws a runner, named by its id, and says so; one withdrawn already is no such runner. A runner named
// otherwise, or not named, is refused before the API is asked.
func TestCIRunnersRmWithdrawsOne(t *testing.T) {
	h := newRunnersHarness(t)
	h.api.CIRunnersHeld("ci_1", api.CIRunner{Object: "ci_runner", ID: "crn_1", CIRepo: "ci_1", Name: "laptop",
		Computers: []api.CIRunnerComputer{}, CreatedAt: time.Date(2026, 10, 20, 9, 30, 0, 0, time.UTC)})
	r := h.wm("", "ci", "runners", "rm", "acme/shop", "crn_1").must(t, 0)
	if r.stdout != "" || !strings.Contains(r.stderr, "Withdrew crn_1: its token works no more, and its computers take no more of") {
		t.Fatalf("it said:\n%s%s", r.stdout, r.stderr)
	}
	if w := h.api.CIRunnersWithdrawn(); !slices.Equal(w, []string{"crn_1"}) {
		t.Fatalf("withdrawn: %v", w)
	}
	if _, ok := h.api.Last(http.MethodDelete, "/v1/ci/repos/ci_1/runners/crn_1"); !ok {
		t.Fatalf("asked: %+v", h.api.Requests())
	}
	if r = h.wm("", "ci", "runners", "acme/shop").must(t, 0); !strings.HasPrefix(r.stdout, "No runner") {
		t.Fatalf("listed after: %s", r.stdout)
	}
	if r = h.wm("", "ci", "runners", "rm", "ci_1", "crn_1").must(t, 1); !strings.Contains(r.stderr, "wm: no such runner (not_found, 404") {
		t.Fatalf("withdrawn twice: %s", r.stderr)
	}
	asked := len(h.api.Requests())
	for _, c := range []struct {
		args []string
		said string
	}{
		{[]string{"acme/shop", "laptop"}, "a runner is named by its id (crn_...), as wm ci runners acme/shop lists them: not laptop"},
		{[]string{"acme/shop"}, "say which repository and which runner"},
		{[]string{"acme/shop", "crn_1", "crn_2"}, "too many words: crn_2"},
	} {
		if r := h.wm("", append([]string{"ci", "runners", "rm"}, c.args...)...).must(t, 2); !strings.Contains(r.stderr, c.said) {
			t.Fatalf("%v: %s", c.args, r.stderr)
		}
	}
	if len(h.api.Requests()) != asked {
		t.Fatalf("a command that is not right called the API: %+v", h.api.Requests()[asked:])
	}
}

// A runner is made and withdrawn by a person: an agent's key is refused, and wm says the API's words plainly - nothing made, no
// token shown. Reading them is an agent's too.
func TestCIRunnersAreMadeAndWithdrawnByAPerson(t *testing.T) {
	h := newRunnersHarness(t)
	h.api.CIRunnersHeld("ci_1", api.CIRunner{Object: "ci_runner", ID: "crn_1", CIRepo: "ci_1", Name: "laptop",
		Computers: []api.CIRunnerComputer{}, CreatedAt: time.Date(2026, 10, 20, 9, 30, 0, 0, time.UTC)})
	h.api.Refuse = func(r *http.Request) *fakeapi.Refusal {
		if r.Method != http.MethodGet && strings.Contains(r.URL.Path, "/runners") {
			return &fakeapi.Refusal{Status: 403, Code: "forbidden", Detail: "an agent does not make or withdraw a repository's runners: its person does"}
		}
		return nil
	}
	for _, args := range [][]string{{"add", "acme/shop", "--name", "laptop"}, {"rm", "acme/shop", "crn_1"}} {
		r := h.wm("", append([]string{"ci", "runners"}, args...)...).must(t, 1)
		if r.stdout != "" || !strings.HasPrefix(r.stderr, "wm: an agent does not make or withdraw a repository's runners: its person does (forbidden, 403") ||
			strings.Contains(r.stderr, "wmcr_") {
			t.Fatalf("%v: it said:\n%s%s", args, r.stdout, r.stderr)
		}
	}
	if len(h.api.CIRunnersMade()) != 0 || len(h.api.CIRunnersWithdrawn()) != 0 {
		t.Fatal("an agent's call made or withdrew a runner")
	}
	if r := h.wm("", "ci", "runners", "acme/shop").must(t, 0); !strings.Contains(r.stdout, "crn_1") {
		t.Fatalf("listed: %s", r.stdout)
	}
}

// A repository not set up for CI: named by its path, wm says so before it asks for its runners; named by an id the API does not
// know, it says the API's words.
func TestCIRunnersOfARepositoryNotThere(t *testing.T) {
	h := newRunnersHarness(t)
	for _, args := range [][]string{{"acme/other"}, {"add", "acme/other"}, {"rm", "acme/other", "crn_1"}} {
		r := h.wm("", append([]string{"ci", "runners"}, args...)...).must(t, 2)
		if !strings.Contains(r.stderr, "no repository acme/other is set up for CI: wm ci ls lists them") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	for _, args := range [][]string{{"ci_99"}, {"add", "ci_99"}, {"rm", "ci_99", "crn_1"}} {
		r := h.wm("", append([]string{"ci", "runners"}, args...)...).must(t, 1)
		if !strings.Contains(r.stderr, "wm: no such CI repository (not_found, 404") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	for _, rq := range h.api.Requests() {
		if strings.Contains(rq.Path, "/runners") && !strings.HasPrefix(rq.Path, "/v1/ci/repos/ci_99/") {
			t.Fatalf("asked of a repository not named: %s %s", rq.Method, rq.Path)
		}
	}
	if len(h.api.CIRunnersMade()) != 0 {
		t.Fatal("a runner was made")
	}
}

// A runner is made by one call, never sent again once it may have reached the API: the API keeps no answer to give a second
// time, so a call sent twice could make two runners, the token of one seen by nobody. A refusal for a moment is said instead.
func TestCIRunnersAddIsSentOnce(t *testing.T) {
	h := newRunnersHarness(t)
	h.api.Refuse = func(r *http.Request) *fakeapi.Refusal {
		if r.Method == http.MethodPost {
			return &fakeapi.Refusal{Status: 503, Code: "unavailable", Detail: "try again in a moment"}
		}
		return nil
	}
	r := h.wm("", "ci", "runners", "add", "ci_1").must(t, 1)
	posts := 0
	for _, rq := range h.api.Requests() {
		if rq.Method == http.MethodPost {
			posts++
		}
	}
	if posts != 1 || !strings.Contains(r.stderr, "try again in a moment") {
		t.Fatalf("sent %d times: %s", posts, r.stderr)
	}
	// run again once the API answers, it makes the one runner
	h.api.Refuse = nil
	h.wm("", "ci", "runners", "add", "ci_1").must(t, 0)
	if made := h.api.CIRunnersMade(); len(made) != 1 {
		t.Fatalf("made: %+v", made)
	}
}

// wm ci runners is in wm ci's help, beside wm ci runner, and says its forms in its own; wm's help names neither until CI opens.
// wm ci runner's help says where its token is given - WM_CI_RUNNER_TOKEN or --token-file - and has no --token.
func TestCIRunnersHelp(t *testing.T) {
	h := newHarness(t)
	if r := h.wm("", "ci", "runners").must(t, 2); !strings.Contains(r.stderr, "Usage: wm ci runners <command>") {
		t.Fatalf("no command: %s", r.stderr)
	}
	r := h.wm("", "ci", "runners", "-h").must(t, 0)
	for _, said := range []string{"add <repo> [--name <name>]", "rm <repo> <runner>", "wm ci runner -h", "never an agent"} {
		if !strings.Contains(r.stdout, said) {
			t.Fatalf("it did not say %q:\n%s", said, r.stdout)
		}
	}
	if r = h.wm("", "ci", "runners", "add", "-h").must(t, 0); !strings.Contains(r.stdout, "print the token only") ||
		strings.Contains(r.stdout, "print ids only") {
		t.Fatalf("wm ci runners add -h:\n%s", r.stdout)
	}
	r = h.wm("", "ci", "-h").must(t, 0)
	if !strings.Contains(r.stdout, "\n  runners <repo> ") || !strings.Contains(r.stdout, "\n  runner ") ||
		!strings.Contains(r.stdout, "WM_CI_RUNNER_TOKEN") || strings.Contains(r.stdout, "--token <") {
		t.Fatalf("wm ci -h:\n%s", r.stdout)
	}
	r = h.wm("", "ci", "runner", "-h").must(t, 0)
	if !strings.Contains(r.stdout, "-token-file file") || !strings.Contains(r.stdout, "WM_CI_RUNNER_TOKEN") ||
		strings.Contains(r.stdout, "-token string") || strings.Contains(r.stdout, "--token <") {
		t.Fatalf("wm ci runner -h:\n%s", r.stdout)
	}
	if r = h.wm("", "-h").must(t, 0); !api.CIOpen && strings.Contains(r.stdout, "runner") {
		t.Fatalf("wm -h names runners while CI is not open:\n%s", r.stdout)
	}
	if len(h.api.Requests()) != 0 {
		t.Fatal("help called the API")
	}
}
