//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A stand-in for wm that says how it was started - its arguments, its folder, and the claim, the runner's token, the API's key
// and its address in its environment - in the file WM_TEST_RUNNER_SAID names, and something in its log.
const fakeWM = `#!/bin/sh
{
	printf 'args=%s\n' "$*"
	printf 'dir=%s\n' "$(pwd -P)"
	printf 'claim=%s\n' "${WM_CI_RUNNER_CLAIM-}"
	printf 'token=%s\n' "${WM_CI_RUNNER_TOKEN-none}"
	printf 'key=%s\n' "${WHEELMACHINE_API_KEY-none}"
	printf 'base=%s\n' "${WHEELMACHINE_BASE_URL-none}"
} > "$WM_TEST_RUNNER_SAID.new" && mv "$WM_TEST_RUNNER_SAID.new" "$WM_TEST_RUNNER_SAID"
echo "the runner started"
`

// start_ci_runner asks for a runner as ask_for_ci_runner does, then starts wm ci runner on this computer - in the background, in
// a folder of its own under the home folder - with the claim's code in its environment alone: never in its arguments, nor in the
// tool's answer, nor a runner's token or the API key this server was started with - the API's address it keeps. What it says
// goes to a log only this computer's user reads, under wm's own folder, and the answer names the folder and the log. Where wm is
// not here, it asks nothing.
func TestStartCIRunnerStartsTheClaimHereAndNeverAnswersItsCode(t *testing.T) {
	home, config, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("WM_CI_RUNNER_CLAIM", "wmcc_"+strings.Repeat("7", 32))
	t.Setenv("WM_CI_RUNNER_TOKEN", "wmcr_"+strings.Repeat("8", 32))
	said := filepath.Join(t.TempDir(), "said")
	t.Setenv("WM_TEST_RUNNER_SAID", said)
	wm := filepath.Join(bin, "wm")
	if err := os.WriteFile(wm, []byte(fakeWM), 0o755); err != nil {
		t.Fatal(err)
	}
	was := wmProgram
	t.Cleanup(func() { wmProgram = was })
	wmProgram = func() (string, error) { return wm, nil }

	f := fakeapi.New(t)
	ciFixture(f)
	f.RunnerAskWaits = 1
	t.Setenv(api.EnvAPIKey, f.Key)
	t.Setenv(api.EnvBaseURL, f.URL)
	s := startAskingCI(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "start_ci_runner", map[string]any{"repo": ciShopID, "name": "laptop", "why": "my own GPU"})
	var got startedRunner
	if isErr || json.Unmarshal([]byte(text), &got) != nil || !strings.HasPrefix(got.Request, "rq_") {
		t.Fatalf("%v %s", isErr, text)
	}
	if strings.Contains(text, "wmcc_") || strings.Contains(text, "wmcr_") || strings.Contains(text, `"claim"`) {
		t.Fatalf("it answered the code, or a token: %s", text)
	}
	folder := filepath.Join(home, "wm-ci-runners", got.Request)
	log := filepath.Join(config, "wheelmachine", "ci-runners", got.Request+".log")
	if got.State != "waiting" || got.CIRepo != ciShopID || got.Repo != "acme/shop" || got.RunnerName != "laptop" || got.Folder != folder ||
		got.Log != log || !strings.Contains(got.Note, "Started on this computer, in the background") ||
		!strings.Contains(got.Note, "https://app.wheelmachine.ai/requests") || string(got.WaitingOn) == "null" {
		t.Fatalf("%s", text)
	}
	rq, ok := f.Last(http.MethodPost, "/v1/requests")
	var body map[string]any
	if !ok || json.Unmarshal(rq.Body, &body) != nil || body["kind"] != "runner" || body["repo"] != ciShopID || body["name"] != "laptop" ||
		rq.Header.Get(api.HeaderAgent) != "wm-mcp" {
		t.Fatalf("the ask: %s", rq.Body)
	}

	// (the runner, started on its own, says how it was started)
	var ran map[string]string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if raw, err := os.ReadFile(said); err == nil {
			ran = map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				k, v, _ := strings.Cut(line, "=")
				ran[k] = v
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the runner was not started")
		}
	}
	realFolder, _ := filepath.EvalSymlinks(folder)
	if ran["args"] != "ci runner --dir "+folder || ran["dir"] != realFolder || ran["token"] != "none" || ran["key"] != "none" ||
		ran["base"] != f.URL || !strings.HasPrefix(ran["claim"], "wmcc_") || ran["claim"] == "wmcc_"+strings.Repeat("7", 32) {
		t.Fatalf("it was started so: %v", ran)
	}
	// (the code it was given is the ask's: its claim waits for the ask's approval)
	claimer, err := api.New(api.WithBaseURL(f.URL), api.WithKey(ran["claim"]))
	if err != nil {
		t.Fatal(err)
	}
	waiting, err := claimer.ClaimCIRunner(context.Background(), api.CIRunnerClaimFrom{Pair: strings.Repeat("p", 40)})
	if err != nil || waiting.State != api.ClaimWaiting || waiting.Request != got.Request {
		t.Fatalf("its code claims %v %+v", err, waiting)
	}

	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if raw, _ := os.ReadFile(log); strings.Contains(string(raw), "the runner started") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("its log does not hold what it said")
		}
	}
	for path, mode := range map[string]os.FileMode{log: 0o600, filepath.Dir(log): 0o700, folder: 0o700, filepath.Dir(folder): 0o700} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != mode {
			t.Fatalf("%s: %v %v, want %v", path, fi.Mode().Perm(), err, mode)
		}
	}

	// Where wm is not on this computer, nothing is asked.
	wmProgram = func() (string, error) {
		return "", &api.Error{Code: api.CodeUnavailable, Detail: "wm is not on this computer"}
	}
	asks := len(f.Asks)
	if e := s.refused(3, "start_ci_runner", map[string]any{"repo": ciShopID}); e["code"] != api.CodeUnavailable {
		t.Fatalf("%v", e)
	}
	if len(f.Asks) != asks {
		t.Fatal("it asked for a runner it could not start")
	}
}

// An ask whose id the API answered as no request's id - a path, say - is never made a folder, a log or a runner: start_ci_runner
// starts nothing, makes nothing under the home folder or wm's own, and says to take the ask back.
func TestStartCIRunnerMakesNoPathOfAnIDThatIsNoRequests(t *testing.T) {
	home, config, bin := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", config)
	said := filepath.Join(t.TempDir(), "said")
	t.Setenv("WM_TEST_RUNNER_SAID", said)
	wm := filepath.Join(bin, "wm")
	if err := os.WriteFile(wm, []byte(fakeWM), 0o755); err != nil {
		t.Fatal(err)
	}
	was := wmProgram
	t.Cleanup(func() { wmProgram = was })
	wmProgram = func() (string, error) { return wm, nil }

	f := fakeapi.New(t)
	ciFixture(f)
	// (in front of the API, one that answers the ask with an id that walks out of its folder)
	to, err := url.Parse(f.URL)
	if err != nil {
		t.Fatal(err)
	}
	front := httputil.NewSingleHostReverseProxy(to)
	front.ModifyResponse = func(res *http.Response) error {
		if res.Request.Method != http.MethodPost || res.Request.URL.Path != "/v1/requests" {
			return nil
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		var q map[string]any
		if err != nil || json.Unmarshal(raw, &q) != nil {
			return fmt.Errorf("the ask's answer: %v", err)
		}
		q["id"] = "rq_1/../../../../escaped"
		if raw, err = json.Marshal(q); err != nil {
			return err
		}
		res.Body, res.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
		res.Header.Set("Content-Length", strconv.Itoa(len(raw)))
		return nil
	}
	srv := httptest.NewServer(front)
	t.Cleanup(srv.Close)
	s := startAskingCI(t, func() (*api.Client, error) {
		return api.New(append([]api.Option{api.WithBaseURL(srv.URL), api.WithKey(f.Key),
			api.WithRetryPolicy(api.RetryPolicy{MaxAttempts: 2, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})}, clientOptions()...)...)
	})
	s.initialize("2025-11-25")

	e := s.refused(2, "start_ci_runner", map[string]any{"repo": ciShopID})
	if e["code"] != api.CodeInternal || !strings.Contains(fmt.Sprint(e), "no request's id") || !strings.Contains(fmt.Sprint(e), "Requests page") {
		t.Fatalf("%v", e)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Stat(said); err == nil {
		t.Fatal("a runner was started")
	}
	for _, dir := range []string{filepath.Join(home, "wm-ci-runners"), filepath.Join(config, "wheelmachine", "ci-runners")} {
		if made, err := os.ReadDir(dir); err != nil || len(made) != 0 {
			t.Fatalf("%s holds %v (%v)", dir, made, err)
		}
	}
	for _, bad := range []string{"", "rq_", "rq_a/b", "rq_..", "../rq_1", "rq_1\n", "RQ_1", "rq_" + strings.Repeat("a", 65)} {
		if requestIDWell.MatchString(bad) {
			t.Fatalf("%q was taken for a request's id", bad)
		}
	}
	if !requestIDWell.MatchString("rq_00000000000000000000000001") || !requestIDWell.MatchString("rq_aZ09") {
		t.Fatal("a request's id was refused")
	}
}
