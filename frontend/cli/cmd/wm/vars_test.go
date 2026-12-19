package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A variable set waits for wm deployments apply, and its deployment gets it only once apply deploys it; one given what is live
// takes its change back; a secret is named from Secrets, never given a value; and unset takes one away, at apply too.
func TestVariablesWaitForApply(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--name", "api").must(t, 0)
	vars := func() []api.DeployVar {
		t.Helper()
		var list []api.DeployVar
		if r := h.wm("", "deployments", "vars", "ls", "shop", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &list) != nil {
			t.Fatalf("%s", r.stdout)
		}
		return list
	}
	r := h.wm("", "deployments", "vars", "set", "shop", "LOG_LEVEL=debug", "EMPTY=").must(t, 0)
	if got := lines(r.stdout); len(got) != 3 || !strings.Contains(r.stdout, "Variable LOG_LEVEL is added") || !strings.Contains(got[1], "waiting") {
		t.Fatalf("%q", got)
	}
	var sent string
	for _, q := range h.api.Requests() {
		if q.Method == http.MethodPost && strings.HasSuffix(q.Path, "/vars") {
			sent = string(q.Body)
		}
	}
	if !strings.Contains(sent, `"name":"EMPTY","value":""`) || !strings.Contains(sent, `"used_by":["dep_`) {
		t.Fatalf("sent: %s", sent)
	}
	if list := vars(); len(list) != 2 || list[0].Change == nil || list[0].Change.Kind != "add" {
		t.Fatalf("%+v", list)
	}
	if r := h.wm("", "deployments", "vars", "ls", "shop").must(t, 0); !strings.Contains(r.stdout, "LOG_LEVEL") || !strings.Contains(r.stdout, "debug") ||
		!strings.Contains(r.stdout, "to be added") {
		t.Fatalf("%s", r.stdout)
	}
	// named from Secrets, never a value; a deployment's address
	if r := h.wm("", "deployments", "vars", "set", "shop", "--from-secrets", "STRIPE_KEY=sk_live"); r.code != 2 || !strings.Contains(r.stderr, "without =") {
		t.Fatalf("%d %s", r.code, r.stderr)
	}
	if r := h.wm("", "deployments", "vars", "set", "shop", "PLAIN"); r.code != 2 || !strings.Contains(r.stderr, "NAME=value") {
		t.Fatalf("%d %s", r.code, r.stderr)
	}
	h.wm("", "deployments", "vars", "set", "shop", "--from-secrets", "STRIPE_KEY").must(t, 0)
	h.wm("", "deployments", "vars", "set", "shop", "--set-by", "api", "API_URL").must(t, 0)
	r = h.wm("", "deployments", "vars", "ls", "shop").must(t, 0)
	if !strings.Contains(r.stdout, "from Secrets") || !strings.Contains(r.stdout, "the address of") {
		t.Fatalf("%s", r.stdout)
	}
	// applied: live with them, and nothing waits
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	for _, v := range vars() {
		if v.Change != nil {
			t.Fatalf("still waits: %+v", v)
		}
	}
	// given what is live: its change taken back; unset: waits, then gone at apply
	h.wm("", "deployments", "vars", "set", "shop", "LOG_LEVEL=info").must(t, 0)
	h.wm("", "deployments", "vars", "set", "shop", "LOG_LEVEL=debug").must(t, 0)
	if r := h.wm("", "deployments", "changes", "shop", "-q").must(t, 0); r.stdout != "" {
		t.Fatalf("%q", r.stdout)
	}
	h.wm("", "deployments", "vars", "unset", "shop", "EMPTY").must(t, 0)
	if list := vars(); len(list) != 4 || list[0].Name != "API_URL" {
		t.Fatalf("%+v", list)
	}
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	if r := h.wm("", "deployments", "vars", "ls", "shop", "-q").must(t, 0); r.stdout != "API_URL\nLOG_LEVEL\nSTRIPE_KEY\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "vars", "unset", "shop", "NOPE"); r.code != 1 || !strings.Contains(r.stderr, "no such variable") {
		t.Fatalf("%d %s", r.code, r.stderr)
	}
}

// wm's calls are its person's own: none is marked as an agent's (api.HeaderAgent), as wm-mcp's are, so none is held to the rules
// their agents meet - a variable set, Deploy pressed, a deployment deleted.
func TestWmsCallsAreNeverMarkedAsAnAgents(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	h.wm("", "deployments", "vars", "set", "shop", "LOG_LEVEL=debug").must(t, 0)
	h.wm("", "deployments", "apply", "shop").must(t, 0)
	h.wm("", "deployments", "rm", "--yes", "shop").must(t, 0)
	all := h.api.Requests()
	if len(all) < 4 {
		t.Fatalf("calls: %d", len(all))
	}
	for _, q := range all {
		if v, has := q.Header[http.CanonicalHeaderKey(api.HeaderAgent)]; has {
			t.Fatalf("%s %s is marked as an agent's: %q", q.Method, q.Path, v)
		}
	}
}
