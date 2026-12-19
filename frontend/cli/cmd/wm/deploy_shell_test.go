package main

import (
	"encoding/json"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments shell (and wm deploy shell): a shell inside a deployment through its project's terminal - a command given run
// there - asked as its app's, never as a machine's; one it cannot open, in the API's words.
func TestDeploymentsShellOpensATerminalInsideIt(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	var d api.Deployment
	if err := json.Unmarshal([]byte(h.wm("", "deployments", "get", "shop", "--json").must(t, 0).stdout), &d); err != nil || d.DeployProject == nil {
		t.Fatalf("%+v %v", d, err)
	}
	path := "/v1/deploy/projects/" + *d.DeployProject + "/services/" + d.ID + "/terminal"

	r := h.wm("whoami\nexit 3\n", "deployments", "shell", "shop", "--", "ls", "-la").must(t, 3)
	if !strings.Contains(r.stdout, "$ ") || !strings.Contains(r.stdout, "WHOAMI\n") {
		t.Fatalf("output did not cross: %q", r.stdout)
	}
	q := h.api.TerminalQuery()
	if got := strings.Join(q["cmd"], " "); got != "ls -la" || q.Has("user") || q.Has("cwd") || q.Has("instance") {
		t.Fatalf("asked for: %v", q)
	}
	if _, ok := h.api.Last("GET", path); !ok {
		t.Fatalf("its terminal was not asked for: %v", h.api.Requests())
	}
	// wm deploy shell, the same; its second instance by its number
	h.wm("exit 0\n", "deploy", "shell", "shop").must(t, 0)
	if r := h.wm("", "deployments", "shell", "--instance", "2", "shop").must(t, 1); !strings.Contains(r.stderr, "It has no instance 2.") {
		t.Fatalf("%s", r.stderr)
	}
	if h.api.TerminalQuery().Get("instance") != "" {
		t.Fatalf("asked for: %v", h.api.TerminalQuery())
	}
	// a scheduled job between its runs says how to begin one
	h.wm("", "deploy", "https://github.com/acme/report", "--name", "report", "--runs-as", "job", "--start", "python3 report.py").must(t, 0)
	r = h.wm("", "deployments", "shell", "report").must(t, 1)
	if !strings.Contains(r.stderr, "Press Run now, then open its terminal.") || machineWord.MatchString(r.stdout+r.stderr) {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	// what wm takes, before anything is asked
	if r := h.wm("", "deployments", "shell").must(t, 2); !strings.Contains(r.stderr, "say which deployment") {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "shell", "--instance", "0", "shop").must(t, 2)
}
