// Owned by Lane M; changed only by M or with M's review.

package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// wm ci set changes the settings named of a repository, by its path or its id, asking for those alone, and shows the repository
// as it then is - paused, how it is resumed; with no setting named, or --pause with --resume, it says what it takes, and a
// repository the API does not know is said so.
func TestCISetChangesTheSettingsNamed(t *testing.T) {
	h := newHarness(t)
	badge := &api.CIBadge{URL: "https://api.example.test/v1/ci/badge/ci_1abc.svg", Markdown: "![Wheelflow](https://api.example.test/v1/ci/badge/ci_1abc.svg)"}
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Timeout: "30m", Badge: badge, Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "set", "acme/shop", "--timeout", "1h").must(t, 0)
	if !strings.Contains(r.stdout, "timeout") || !strings.Contains(r.stdout, "1h") {
		t.Fatalf("%s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 1 || p[0].ID != "ci_1" || len(p[0].Body) != 1 || p[0].Body["timeout"] != "1h" {
		t.Fatalf("asked: %+v", p)
	}
	h.wm("", "ci", "set", "ci_1", "--timeout", "6h", "--keep", "90d").must(t, 0)
	if p := h.api.CIPatches(); len(p) != 2 || p[1].ID != "ci_1" || len(p[1].Body) != 2 || p[1].Body["timeout"] != "6h" || p[1].Body["keep"] != "90d" {
		t.Fatalf("asked by its id: %+v", p)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--new-badge").must(t, 0)
	if !strings.Contains(r.stdout, badge.URL) || !strings.Contains(r.stdout, badge.Markdown) {
		t.Fatalf("its badge: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 3 || len(p[2].Body) != 1 || p[2].Body["new_badge"] != true {
		t.Fatalf("a new badge asked: %+v", p)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--pause").must(t, 0)
	if !strings.Contains(r.stdout, "paused") || !strings.Contains(r.stdout, "wm ci set acme/shop --resume") {
		t.Fatalf("paused: %s", r.stdout)
	}
	if r = h.wm("", "ci", "set", "acme/shop", "--resume").must(t, 0); strings.Contains(r.stdout, "paused") {
		t.Fatalf("resumed: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 5 || len(p[3].Body) != 1 || p[3].Body["paused"] != true || len(p[4].Body) != 1 || p[4].Body["paused"] != false {
		t.Fatalf("paused and resumed: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--pause", "--resume").must(t, 2); !strings.Contains(r.stderr, "not both") {
		t.Fatalf("paused and resumed at once: %s", r.stderr)
	}
	if r = h.wm("", "ci", "set", "acme/shop", "--skip-marked", "off").must(t, 0); !strings.Contains(r.stdout, "skip marked") || !strings.Contains(r.stdout, "off") {
		t.Fatalf("skip marked off: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 6 || len(p[5].Body) != 1 || p[5].Body["skip_marked"] != false {
		t.Fatalf("skip marked off, asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--skip-marked", "maybe").must(t, 2); !strings.Contains(r.stderr, "on or off") {
		t.Fatalf("skip marked neither on nor off: %s", r.stderr)
	}
	if r = h.wm("", "ci", "set", "acme/shop", "--cpus", "2").must(t, 0); !strings.Contains(r.stdout, "2 CPUs, 8 GB") {
		t.Fatalf("its size: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 7 || len(p[6].Body) != 1 || p[6].Body["cpus"] != 2.0 {
		t.Fatalf("its size, asked: %+v", p)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--webhook", "https://hooks.example.com/wheelflow").must(t, 0)
	if !strings.Contains(r.stdout, "https://hooks.example.com/wheelflow") || !strings.Contains(r.stdout, "whsec_fake") || !strings.Contains(r.stdout, "shown this once") {
		t.Fatalf("its webhook and its secret: %s", r.stdout)
	}
	h.wm("", "ci", "set", "acme/shop", "--webhook", "off").must(t, 0)
	h.wm("", "ci", "set", "acme/shop", "--webhook", "none").must(t, 0)
	if p := h.api.CIPatches(); len(p) != 10 || p[7].Body["webhook"] != "https://hooks.example.com/wheelflow" || len(p[8].Body) != 1 ||
		p[8].Body["webhook_on"] != false || len(p[9].Body) != 1 || p[9].Body["webhook"] != "" {
		t.Fatalf("its webhook, asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop").must(t, 2); !strings.Contains(r.stderr, "--timeout") {
		t.Fatalf("no setting named: %s", r.stderr)
	}
	if r := h.wm("", "ci", "set", "acme/other", "--timeout", "1h").must(t, 2); !strings.Contains(r.stderr, "no repository acme/other") {
		t.Fatalf("a repository not set up: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 10 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// wm ci set changes a repository's alerts, each on or off, and its Slack channel - an address, on, off, or none - asking for
// those alone, under alerts; the repository is shown with them, its Slack channel by its host and its last 4 characters alone,
// and first, where its runs can't start, why and since when.
func TestCISetChangesItsAlerts(t *testing.T) {
	h := newHarness(t)
	since := time.Date(2026, 12, 6, 9, 30, 0, 0, time.UTC)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"},
		Alerts: &api.CIAlerts{CantStart: true, To: "pusher", Failed: true, Fixed: true, Email: true, Folded: true},
		Alarm:  &api.CIAlarm{Since: since, Words: "Runs can't start: a run's copy could not be made"}})
	const hook = "https://hooks.slack.com/services/T000/B000/abcdWXYZ"
	r := h.wm("", "ci", "set", "acme/shop", "--alert-fixed", "off", "--slack", hook).must(t, 0)
	if !strings.Contains(r.stdout, "failed, can't start, to the person who pushed") || !strings.Contains(r.stdout, "e-mail, Slack (hooks.slack.com, ending WXYZ)") ||
		strings.Contains(r.stdout, "T000/B000") {
		t.Fatalf("its alerts: %s", r.stdout)
	}
	if !strings.Contains(r.stdout, "Runs can't start: a run's copy could not be made, since 2026-12-06 09:30 UTC") {
		t.Fatalf("its alarm: %s", r.stdout)
	}
	h.wm("", "ci", "set", "acme/shop", "--slack", "off").must(t, 0)
	h.wm("", "ci", "set", "acme/shop", "--slack", "none", "--alert-folded", "off", "--alert-email", "on").must(t, 0)
	p := h.api.CIPatches()
	alerts := func(i int) map[string]any {
		if i >= len(p) || len(p[i].Body) != 1 {
			return nil
		}
		al, _ := p[i].Body["alerts"].(map[string]any)
		return al
	}
	if len(p) != 3 {
		t.Fatalf("asked: %+v", p)
	}
	if al := alerts(0); len(al) != 2 || al["fixed"] != false || al["slack"] != hook {
		t.Fatalf("fixed off and a Slack channel, asked: %+v", p[0].Body)
	}
	if al := alerts(1); len(al) != 1 || al["slack_on"] != false {
		t.Fatalf("its Slack channel off, asked: %+v", p[1].Body)
	}
	if al := alerts(2); len(al) != 3 || al["slack"] != "" || al["folded"] != false || al["email"] != true {
		t.Fatalf("its Slack channel taken away, asked: %+v", p[2].Body)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--alert-email", "maybe").must(t, 2); !strings.Contains(r.stderr, "--alert-email is on or off") {
		t.Fatalf("neither on nor off: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 3 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// wm ci set --cancel-older on|off says whether a newer commit on a branch cancels its runs still going there, asking for that
// alone; the repository is shown saying which, and the branch its worker follows, whose runs it never cancels.
func TestCISetSaysWhetherANewerCommitCancelsOlderRuns(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "set", "acme/shop", "--cancel-older", "off").must(t, 0)
	if !strings.Contains(r.stdout, "older runs") || !strings.Contains(r.stdout, "run to their end") {
		t.Fatalf("off: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--cancel-older", "on").must(t, 0)
	if !strings.Contains(r.stdout, "canceled by a newer commit on their branch, but on main") {
		t.Fatalf("on: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 2 || len(p[0].Body) != 1 || p[0].Body["cancel_older"] != false || len(p[1].Body) != 1 ||
		p[1].Body["cancel_older"] != true {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--cancel-older", "maybe").must(t, 2); !strings.Contains(r.stderr, "--cancel-older is on or off") {
		t.Fatalf("neither on nor off: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// wm ci set --agents-rerun on|off says whether agents may run a repository's runs again and open its failed ones, asking for that
// alone, and the repository is shown saying which.
func TestCISetSaysWhetherAgentsMayRerunAndOpenFailedRuns(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "set", "acme/shop", "--agents-rerun", "off").must(t, 0)
	if !strings.Contains(r.stdout, "may not run its runs again or open failed ones; people may") {
		t.Fatalf("off: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--agents-rerun", "on").must(t, 0)
	if !strings.Contains(r.stdout, "may run its runs again and open failed ones") {
		t.Fatalf("on: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 2 || len(p[0].Body) != 1 || p[0].Body["agents_rerun"] != false || len(p[1].Body) != 1 ||
		p[1].Body["agents_rerun"] != true {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--agents-rerun", "maybe").must(t, 2); !strings.Contains(r.stderr, "--agents-rerun is on or off") {
		t.Fatalf("neither on nor off: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// wm ci show, given a repository by its path or its id, says what a cloud's trust rule names for its runs' sign-in: its issuer,
// and the subjects its runs say, on its branch and in a pull request - in JSON too. wm ci set --oidc on|off turns that sign-in on
// or off, asking for that alone, and the repository is shown saying which.
func TestCIShowAndSetSayARepositorysCloudSignIn(t *testing.T) {
	h := newHarness(t)
	subject := "repo:acme/shop:ref:refs/heads/main"
	oidc := &api.CIOIDC{On: true, Issuer: "https://api.wheelmachine.ai/v1/ci/oidc/acc_01jb2xk3n4p5q6r7s8t9v0w1x2", Subject: &subject,
		PullRequestSubject: "repo:acme/shop:pull_request"}
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Branch: "main", OIDC: oidc,
		Worker: api.CIWorker{State: "ready"}})
	for _, name := range []string{"acme/shop", "ci_1"} {
		r := h.wm("", "ci", "show", name).must(t, 0)
		for _, want := range []string{"cloud sign-in", "on: its runs may sign in", oidc.Issuer, subject + " (runs on main)", oidc.PullRequestSubject} {
			if !strings.Contains(r.stdout, want) {
				t.Fatalf("wm ci show %s, %q: %s", name, want, r.stdout)
			}
		}
	}
	if r := h.wm("", "ci", "show", "acme/shop", "--json").must(t, 0); !strings.Contains(r.stdout, `"issuer": "`+oidc.Issuer+`"`) ||
		!strings.Contains(r.stdout, `"pull_request_subject"`) {
		t.Fatalf("in JSON: %s", r.stdout)
	}
	if r := h.wm("", "ci", "show", "acme/other").must(t, 2); !strings.Contains(r.stderr, "no repository acme/other") {
		t.Fatalf("a repository not set up: %s", r.stderr)
	}

	r := h.wm("", "ci", "set", "acme/shop", "--oidc", "off").must(t, 0)
	if !strings.Contains(r.stdout, "off: its runs are given no token - wm ci set acme/shop --oidc on") || !strings.Contains(r.stdout, oidc.Issuer) {
		t.Fatalf("off: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--oidc", "on").must(t, 0)
	if !strings.Contains(r.stdout, "on: its runs may sign in to AWS, Google Cloud or Azure with no stored key") {
		t.Fatalf("on: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 2 || len(p[0].Body) != 1 || p[0].Body["oidc"] != false || len(p[1].Body) != 1 || p[1].Body["oidc"] != true {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--oidc", "maybe").must(t, 2); !strings.Contains(r.stderr, "--oidc is on or off") {
		t.Fatalf("neither on nor off: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked of the API for nothing: %+v", p)
	}
}

// wm ci set --secrets-to all|workflows asks for that setting alone, and the repository shows its secrets kept to its workflow files'
// jobs where they are; anything else is refused before the API is asked.
func TestCISetSecretsTo(t *testing.T) {
	h := newHarness(t)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Secrets: []string{"DEPLOY_TOKEN"},
		Worker: api.CIWorker{State: "ready"}})
	r := h.wm("", "ci", "set", "acme/shop", "--secrets-to", "Workflows").must(t, 0)
	if !strings.Contains(r.stdout, "DEPLOY_TOKEN - to its workflow files' jobs alone, each step those it names") {
		t.Fatalf("secrets to workflows: %s", r.stdout)
	}
	r = h.wm("", "ci", "set", "acme/shop", "--secrets-to", "all").must(t, 0)
	if !strings.Contains(r.stdout, "DEPLOY_TOKEN") || strings.Contains(r.stdout, "workflow files' jobs alone") {
		t.Fatalf("secrets to all: %s", r.stdout)
	}
	if p := h.api.CIPatches(); len(p) != 2 || len(p[0].Body) != 1 || p[0].Body["secrets_to"] != "workflows" ||
		len(p[1].Body) != 1 || p[1].Body["secrets_to"] != "all" {
		t.Fatalf("asked: %+v", p)
	}
	if r := h.wm("", "ci", "set", "acme/shop", "--secrets-to", "steps").must(t, 2); !strings.Contains(r.stderr, "--secrets-to is all or workflows") {
		t.Fatalf("secrets-to neither all nor workflows: %s", r.stderr)
	}
	if p := h.api.CIPatches(); len(p) != 2 {
		t.Fatalf("asked when refused: %+v", p)
	}
}
