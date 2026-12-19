package main

import (
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// deployment_runs says, of the live run, how many times its app was started again once it ended by itself, when it last was and
// how it had ended, as the API's runs say it (restarts); and its description says so.
func TestDeploymentRunsSayHowOftenTheLiveVersionWasStartedAgain(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.Restarts = &api.DeployRestarts{Count: 2, LastAt: time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC), LastExitCode: 1}
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, got := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000}); isErr {
		t.Fatalf("deploy_app: %v", got)
	}
	isErr, got := s.tool(3, "deployment_runs", map[string]any{"deployment": "shop"})
	data, _ := got["data"].([]any)
	if isErr || len(data) == 0 {
		t.Fatalf("deployment_runs: %v", got)
	}
	live, _ := data[0].(map[string]any)
	restarts, _ := live["restarts"].(map[string]any)
	if live["live"] != true || restarts["count"] != 2.0 || restarts["last_at"] != "2026-12-05T08:00:00Z" || restarts["last_exit_code"] != 1.0 {
		t.Fatalf("its live run: %v", live)
	}
	for _, tl := range tools() {
		if tl.Name == "deployment_runs" && (!strings.Contains(tl.Description, "started again") || !strings.Contains(tl.Description, "(restarts)")) {
			t.Fatalf("its description: %s", tl.Description)
		}
	}
}
