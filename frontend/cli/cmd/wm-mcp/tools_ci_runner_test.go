package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// The words both servers give an agent of a runner it asked for, waiting for its person (the hosted server's test of
// ask_for_ci_runner holds it to the same words).
func runnerAskNoteFor(command string) string {
	return "Run this once on the computer that is to do the work: " + command + " - it waits for your person's approval on the " +
		"dashboard's Requests page, https://app.wheelmachine.ai/requests, then takes the runner's token itself, keeps it in a file " +
		"only that computer's user can read, and links; the token is never shown. The first computer that runs it is the only one " +
		"that can take the token, and your person sees its name on the Requests page. Where wm is not on that computer, put it " +
		"there first: curl -fsSL https://wheelmachine.ai/install.sh | sh"
}

// ask_for_ci_runner asks for a runner of a repository - POST /v1/requests with kind runner, marked as an agent's - and answers the
// ask as the API answered it, its claim with it, and the one command to run on the computer that is to do the work, in the words
// the hosted server gives. Without a repository it asks nothing.
func TestAskForCIRunnerAsksAndAnswersTheOneCommandToRun(t *testing.T) {
	f := fakeapi.New(t)
	ciFixture(f)
	s := startAskingCI(t, connectTo(f))
	s.initialize("2025-11-25")

	isErr, text := s.toolText(2, "ask_for_ci_runner", map[string]any{"repo": "acme/shop", "name": "laptop", "why": "my own GPU"})
	var got struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		State      string `json:"state"`
		CIRepo     string `json:"ci_repo"`
		RunnerName string `json:"runner_name"`
		Claim      struct {
			Code    string `json:"code"`
			Command string `json:"command"`
		} `json:"claim"`
		Note string `json:"note"`
	}
	if isErr || json.Unmarshal([]byte(text), &got) != nil {
		t.Fatalf("%v %s", isErr, text)
	}
	if got.Kind != "runner" || got.State != "waiting" || got.CIRepo != ciShopID || got.RunnerName != "laptop" ||
		!strings.HasPrefix(got.Claim.Code, "wmcc_") || got.Claim.Command != "WM_CI_RUNNER_CLAIM="+got.Claim.Code+" wm ci runner" {
		t.Fatalf("%s", text)
	}
	if want := runnerAskNoteFor(got.Claim.Command); got.Note != want {
		t.Fatalf("note:\n%s\nwant:\n%s", got.Note, want)
	}
	rq, ok := f.Last(http.MethodPost, "/v1/requests")
	var body map[string]any
	if !ok || json.Unmarshal(rq.Body, &body) != nil || len(body) != 4 || body["kind"] != "runner" || body["repo"] != "acme/shop" ||
		body["name"] != "laptop" || body["why"] != "my own GPU" || rq.Header.Get(api.HeaderAgent) != "wm-mcp" {
		t.Fatalf("the ask: %s %v", rq.Body, rq.Header)
	}

	asks := len(f.Asks)
	if e := s.refused(3, "ask_for_ci_runner", map[string]any{"repo": " "}); e["code"] != "invalid_request" {
		t.Fatalf("%v", e)
	}
	if len(f.Asks) != asks {
		t.Fatal("an ask with no repository was sent")
	}
}
