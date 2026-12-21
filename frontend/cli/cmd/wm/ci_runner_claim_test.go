//go:build linux || darwin

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

var claimCodeIn = regexp.MustCompile(`wmcc_[0-9a-z]+`)

// A harness for a runner asked for: its API holds acme/shop (ci_1), answers a claim waiting `waits` times before the ask is
// approved, and opens each link as links says - and wm is given no runner's token of its own: it takes the one it claims.
func newClaimHarness(t *testing.T, waits int, links ...fakeapi.RunnerLink) *harness {
	h := newRunnerHarness(t, links...)
	delete(h.env, envRunnerToken)
	h.api.CIRepos(api.CIRepo{Object: "ci_repo", ID: "ci_1", Repo: "acme/shop", Host: "github.com", Worker: api.CIWorker{State: "ready"}})
	h.api.RunnerAskWaits = waits
	return h
}

// The claims the API was asked, each with the code it carried.
func claimsAsked(h *harness) []string {
	var out []string
	for _, rq := range h.api.Requests() {
		if rq.Method == http.MethodPost && rq.Path == "/v1/ci/runners/claim" {
			out = append(out, strings.TrimPrefix(rq.Header.Get("Authorization"), "Bearer "))
		}
	}
	return out
}

// The name a claim from this computer gives, as the Requests page shows it.
func thisComputerAsNamed() string {
	if name := runnerComputerName(); name != "" {
		return name
	}
	return "a computer"
}

// wm ci runners ask asks for a runner and prints the ask and the one command to run on the computer that is to do the work, its
// code in the command's environment; and with the code in WM_CI_RUNNER_CLAIM, wm ci runner waits for the approval - saying so
// once, on the Requests page - then keeps the runner's token in a file only its user reads, in a folder only they open, named by
// the runner, under wm's own folder, and links with it. Each claim says this computer's own secret for the code - the same at
// every claim, made from a key kept to this computer's user - and its name, which wm requests --runners shows. It never prints
// the token, the code nor the secret. Started again with the same code, it links with the token it kept, and asks no claim.
func TestCIRunnerClaimWaitsForTheApprovalThenKeepsItsTokenToItsUserAndLinks(t *testing.T) {
	h := newClaimHarness(t, 2, fakeapi.RunnerLink{Bye: runnerWithdrawn}, fakeapi.RunnerLink{Bye: runnerWithdrawn})
	asked := h.wm("", "ci", "runners", "ask", "acme/shop", "--name", "laptop", "--why", "my own GPU").must(t, 0)
	code := claimCodeIn.FindString(asked.stdout)
	for _, said := range []string{"acme/shop", "laptop", "Run this once on the computer that is to do the work",
		envRunnerClaim + "=" + code + " wm ci runner", "https://app.wheelmachine.ai/requests",
		"The first computer that runs it is the only one that can take the token"} {
		if code == "" || !strings.Contains(asked.stdout, said) {
			t.Fatalf("it did not say %q:\n%s", said, asked.stdout)
		}
	}
	rq, ok := h.api.Last(http.MethodPost, "/v1/requests")
	var body map[string]any
	if !ok || json.Unmarshal(rq.Body, &body) != nil || body["kind"] != "runner" || body["repo"] != "ci_1" || body["name"] != "laptop" ||
		body["why"] != "my own GPU" {
		t.Fatalf("the ask: %s", rq.Body)
	}

	h.env[envRunnerClaim] = code
	r := h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 0)
	delete(h.env, envRunnerClaim)
	if n := strings.Count(r.stderr, "Waiting for a person to approve this runner on the dashboard's Requests page"); n != 1 {
		t.Fatalf("it said it waits %d times:\n%s", n, r.stderr)
	}
	if claims := claimsAsked(h); len(claims) != 3 || claims[0] != code || claims[2] != code {
		t.Fatalf("the claims asked: %d", len(claims))
	}
	keyFile := filepath.Join(h.env["XDG_CONFIG_HOME"], "wheelmachine", runnerPairKeyFile)
	key, err := os.ReadFile(keyFile)
	if fi, serr := os.Stat(keyFile); err != nil || serr != nil || fi.Mode().Perm() != 0o600 || len(strings.TrimSpace(string(key))) != 64 {
		t.Fatalf("this computer's key: %v %v", err, serr)
	}
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(string(key))))
	mac.Write([]byte(code))
	froms := h.api.RunnerClaimsFrom()
	if len(froms) != 3 || froms[0].Pair != hex.EncodeToString(mac.Sum(nil)) || froms[1] != froms[0] || froms[2] != froms[0] ||
		froms[0].Computer != runnerComputerName() {
		t.Fatalf("what its claims said of this computer: %+v", froms)
	}
	if out := r.stdout + r.stderr; strings.Contains(out, testRunnerToken) || strings.Contains(out, code) || strings.Contains(out, froms[0].Pair) {
		t.Fatalf("it showed the token, the code or the secret:\n%s", out)
	}
	runner := h.api.Asks[len(h.api.Asks)-1].Result
	if runner == nil || !strings.Contains(r.stderr, *runner) || !strings.Contains(r.stderr, "takes no more of its work") {
		t.Fatalf("it said:\n%s", r.stderr)
	}
	dir := filepath.Join(h.env["XDG_CONFIG_HOME"], "wheelmachine", "ci-runners")
	file := filepath.Join(dir, *runner, "token")
	for path, mode := range map[string]os.FileMode{dir: 0o700, filepath.Dir(file): 0o700, file: 0o600} {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v, want %v", path, fi.Mode(), err, mode)
		}
	}
	if kept, _ := os.ReadFile(file); strings.TrimSpace(string(kept)) != testRunnerToken {
		t.Fatal("the token kept is not the one claimed")
	}
	links := 0
	for _, rq := range h.api.Requests() {
		if rq.Path == "/v1/ci/runners/link" {
			links++
			if rq.Header.Get("Authorization") != "Bearer "+testRunnerToken {
				t.Fatal("the link was opened with another token")
			}
		}
	}
	if links != 1 {
		t.Fatalf("%d links opened", links)
	}
	// started again with the same code: the token kept is used, and no claim asked
	again := h.wm("", "ci", "runner", "--dir", t.TempDir(), "--claim", code).must(t, 0)
	if claims := claimsAsked(h); len(claims) != 3 || !strings.Contains(again.stderr, "claimed on this computer before") {
		t.Fatalf("started again: %d claims\n%s", len(claims), again.stderr)
	}
	// the ask, with the computer it is paired with
	listed := h.wm("", "requests", "--runners", "--all").must(t, 0)
	for _, said := range []string{"COMPUTER", "acme/shop", "laptop", thisComputerAsNamed(), "Claimed"} {
		if !strings.Contains(listed.stdout, said) {
			t.Fatalf("wm requests --runners did not say %q:\n%s", said, listed.stdout)
		}
	}
	if rq, ok := h.api.Last(http.MethodGet, "/v1/requests"); !ok || rq.Query.Get("kind") != "runner" || rq.Query.Get("open") != "" {
		t.Fatalf("the list asked: %v", ok)
	}
}

// A claim of an ask another computer claimed first is refused, and says so: the token goes to that computer alone, and this one
// keeps nothing and links with nothing. wm requests --runners names the computer the ask is paired with, and the code is never
// on wm's command line: the ask answers the command with the code in its environment.
func TestCIRunnerClaimIsRefusedWhereAnotherComputerClaimedFirst(t *testing.T) {
	h := newClaimHarness(t, 1, fakeapi.RunnerLink{Bye: runnerWithdrawn})
	asked := h.wm("", "ci", "runners", "ask", "acme/shop", "-q").must(t, 0)
	code := claimCodeIn.FindString(asked.stdout)
	if code == "" || strings.TrimSpace(asked.stdout) != envRunnerClaim+"="+code+" wm ci runner" {
		t.Fatalf("asked:\n%s", asked.stdout)
	}
	// (another computer claims it first: answered waiting, the ask is paired with that computer)
	other, err := api.New(api.WithBaseURL(h.api.URL), api.WithKey(code))
	if err != nil {
		t.Fatal(err)
	}
	theirs := api.CIRunnerClaimFrom{Pair: strings.Repeat("0", 64), Computer: "build-box"}
	if got, err := other.ClaimCIRunner(context.Background(), theirs); err != nil || got.State != api.ClaimWaiting {
		t.Fatalf("the other computer's claim: %+v %v", got, err)
	}
	h.env[envRunnerClaim] = code
	r := h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 1)
	delete(h.env, envRunnerClaim)
	if !strings.Contains(r.stderr, "another computer claimed this runner first") || !strings.Contains(r.stderr, "https://app.wheelmachine.ai/requests") ||
		strings.Contains(r.stderr, code) {
		t.Fatalf("this computer's claim:\n%s", r.stderr)
	}
	if kept, _ := filepath.Glob(filepath.Join(h.env["XDG_CONFIG_HOME"], "wheelmachine", runnerClaimsDir, "*", "token")); len(kept) != 0 {
		t.Fatalf("it kept %v", kept)
	}
	for _, rq := range h.api.Requests() {
		if rq.Path == "/v1/ci/runners/link" {
			t.Fatal("it linked")
		}
	}
	if listed := h.wm("", "requests", "--runners").must(t, 0); !strings.Contains(listed.stdout, "build-box") {
		t.Fatalf("wm requests --runners:\n%s", listed.stdout)
	}
	// the computer it is paired with claims it still, once it is approved
	if got, err := other.ClaimCIRunner(context.Background(), theirs); err != nil || got.State != api.ClaimClaimed || got.Token != testRunnerToken {
		t.Fatalf("the other computer's claim after: %+v %v", got, err)
	}
	if r := h.wm("", "requests", "--runners", "--deploy").must(t, 2); !strings.Contains(r.stderr, "--deploy or --runners") {
		t.Fatalf("both:\n%s", r.stderr)
	}
}

// This computer's secret for a code is the same for the code each time, another for another code, and another on another
// computer - whose key is its own; its key is made once, kept to its user, and one made wider is kept to them again. A key that
// is not wm's is said so, and nothing is claimed with it.
func TestThisComputersSecretForAClaimIsItsOwnAndTheSameEachTime(t *testing.T) {
	here, there := t.TempDir(), t.TempDir()
	on := func(dir string) *app {
		return &app{getenv: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return dir
			}
			return ""
		}}
	}
	codeA, codeB := "wmcc_"+strings.Repeat("a", 32), "wmcc_"+strings.Repeat("b", 32)
	first, err := on(here).runnerPair(codeA)
	if err != nil || len(first) != 64 {
		t.Fatalf("%q %v", first, err)
	}
	keyFile := filepath.Join(here, "wheelmachine", runnerPairKeyFile)
	key, _ := os.ReadFile(keyFile)
	for _, c := range []struct {
		dir, code string
		same      bool
	}{{here, codeA, true}, {here, codeB, false}, {there, codeA, false}} {
		got, err := on(c.dir).runnerPair(c.code)
		if err != nil || (got == first) != c.same || strings.Contains(got, strings.TrimSpace(string(key))) {
			t.Fatalf("%s %s: %q %v", c.dir, c.code, got, err)
		}
	}
	if again, _ := os.ReadFile(keyFile); string(again) != string(key) {
		t.Fatal("the key was made again")
	}
	if err := os.Chmod(keyFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := on(here).runnerPair(codeA); err != nil || got != first {
		t.Fatalf("%q %v", got, err)
	}
	if fi, err := os.Stat(keyFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the key is not kept to its user: %v %v", fi.Mode(), err)
	}
	if err := os.WriteFile(keyFile, []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := on(here).runnerPair(codeA); err == nil || !strings.Contains(err.Error(), "not one wm made") {
		t.Fatalf("a key not wm's: %v", err)
	}
	if name := runnerComputerName(); len(name) > 64 || !(name == "" || runnerIDWell(name)) {
		t.Fatalf("this computer's name %q", name)
	}
}

// The code comes from --claim, the first line of --claim-file's file or WM_CI_RUNNER_CLAIM, once, and never beside a runner's token;
// anything else is said before anything is asked. A code whose ask was declined - or never made, or used - is no such claim.
func TestCIRunnerClaimSaysWhatItNeeds(t *testing.T) {
	h := newClaimHarness(t, 0, fakeapi.RunnerLink{Bye: runnerWithdrawn})
	files := t.TempDir()
	tokenFile := filepath.Join(files, "token")
	if err := os.WriteFile(tokenFile, []byte(testRunnerToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	someCode := "wmcc_" + strings.Repeat("1", 32)
	for _, c := range []struct {
		args []string
		said string
	}{
		{[]string{"--claim", someCode, "--token-file", tokenFile}, "not both"},
		{[]string{"--claim", someCode, "--claim-file", tokenFile}, "--claim or --claim-file"},
		{[]string{"--claim", "wmcr_" + strings.Repeat("2", 32)}, "a claim's code begins wmcc_"},
	} {
		r := h.wm("", append([]string{"ci", "runner", "--dir", t.TempDir()}, c.args...)...).must(t, 2)
		if !strings.Contains(r.stderr, c.said) || strings.Contains(r.stderr, testRunnerToken) {
			t.Fatalf("%v said:\n%s", c.args, r.stderr)
		}
	}
	if claims := claimsAsked(h); len(claims) != 0 {
		t.Fatalf("%d claims asked of what was said wrong", len(claims))
	}
	r := h.wm("", "ci", "runner", "--dir", t.TempDir(), "--claim", someCode).must(t, 1)
	if !strings.Contains(r.stderr, "no such claim") {
		t.Fatalf("a code never made:\n%s", r.stderr)
	}
	// declined: no such claim, from the environment as from a file
	asked := h.wm("", "ci", "runners", "ask", "ci_1", "-q").must(t, 0)
	code := claimCodeIn.FindString(asked.stdout)
	if strings.TrimSpace(asked.stdout) != envRunnerClaim+"="+code+" wm ci runner" || !h.api.DecideRunner(h.api.Asks[len(h.api.Asks)-1].ID, false) {
		t.Fatalf("asked:\n%s", asked.stdout)
	}
	h.env[envRunnerClaim] = code
	if r := h.wm("", "ci", "runner", "--dir", t.TempDir()).must(t, 1); !strings.Contains(r.stderr, "no such claim") {
		t.Fatalf("a declined ask's code:\n%s", r.stderr)
	}
	delete(h.env, envRunnerClaim)
	codeFile := filepath.Join(files, "code")
	if err := os.WriteFile(codeFile, []byte(code+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := h.wm("", "ci", "runner", "--dir", t.TempDir(), "--claim-file", codeFile).must(t, 1); !strings.Contains(r.stderr, "no such claim") ||
		strings.Contains(r.stderr, code) {
		t.Fatalf("a declined ask's code from a file:\n%s", r.stderr)
	}
}
