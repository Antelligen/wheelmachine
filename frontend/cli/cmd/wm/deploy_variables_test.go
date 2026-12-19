package main

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// What a create asked the API, as it went.
func createdWith(t *testing.T, h *harness) map[string]any {
	t.Helper()
	r, ok := h.api.Last(http.MethodPost, "/v1/deployments")
	if !ok {
		t.Fatal("nothing was made")
	}
	var body map[string]any
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// --var gives a deployment its own variables as it is made, each NAME=value - NAME= an empty one, and a value holding = or a
// comma as it is - repeated for more; and with --into a service its own. One without =, with no name or one that is not a
// variable's, given twice, or also given with --secret, is refused before anything is asked, in words that say how to write it
// and never say a value.
func TestDeployGivesVariablesAsItIsMade(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--var", "LOG_LEVEL=debug", "--var", "EMPTY=",
		"--var", "GREETING=a=b, c").must(t, 0)
	want := map[string]any{"LOG_LEVEL": "debug", "EMPTY": "", "GREETING": "a=b, c"}
	if got := createdWith(t, h)["variables"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v", got)
	}
	for _, bad := range [][]string{
		{"--var", "LOG_LEVEL"},
		{"--var", "sk_live_quiet9"},
		{"--var", "=quiet9"},
		{"--var", "log level=quiet9"},
		{"--var", "MODE=quiet9", "--var", "MODE=quiet8"},
		{"--var", "API_KEY=quiet9", "--secret", "API_KEY"},
	} {
		r := h.wm("", append([]string{"deploy", "https://github.com/acme/other", "--name", "other"}, bad...)...).must(t, 2)
		if !strings.Contains(r.stderr, "--var") || strings.Contains(r.stderr, "quiet") {
			t.Fatalf("%v: %s", bad, r.stderr)
		}
	}
	if r := h.wm("", "deploy", "https://github.com/acme/other", "--name", "other", "--var", "LOG_LEVEL").must(t, 2); !strings.Contains(r.stderr, "NAME=value") {
		t.Fatalf("not said how: %s", r.stderr)
	}
	if body := createdWith(t, h); body["name"] != "shop" {
		t.Fatalf("asked again: %v", body)
	}
	// a service of a project, its own
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./app", "--port", "8080", "--var", "MODE=strict").must(t, 0)
	added := h.api.DeployAdded()
	if raw, _ := json.Marshal(added[len(added)-1]); len(added) != 1 || !strings.Contains(string(raw), `"variables":{"MODE":"strict"}`) {
		t.Fatalf("added %s", raw)
	}
	if r := h.wm("", "deploy", "-h"); !strings.Contains(r.stdout+r.stderr, "--var") {
		t.Fatalf("its help: %s%s", r.stdout, r.stderr)
	}
}

// --database links what it makes to a database of the account, by its name or its id - a service added with --into too - for
// its build and its start to have the database's address and public key, as the API gives them; the API's "no such database" is
// said as it is, and an empty one is refused before anything is asked.
func TestDeployLinksADatabase(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/board", "--name", "board", "--database", "teamboard", "--var", "VITE_SUPABASE_ANON_KEY=own").must(t, 0)
	if body := createdWith(t, h); body["database"] != "teamboard" || !reflect.DeepEqual(body["variables"], map[string]any{"VITE_SUPABASE_ANON_KEY": "own"}) {
		t.Fatalf("sent %v", body)
	}
	h.api.Refuse = func(q *http.Request) *fakeapi.Refusal {
		if q.Method == http.MethodPost && q.URL.Path == "/v1/deployments" {
			return &fakeapi.Refusal{Status: 404, Code: "not_found", Detail: "no such database"}
		}
		return nil
	}
	if r := h.wm("", "deploy", "https://github.com/acme/other", "--name", "other", "--database", "no-such-board").must(t, 1); !strings.Contains(r.stderr, "no such database") {
		t.Fatalf("%s", r.stderr)
	}
	h.api.Refuse = nil
	asked := len(h.api.DeployAsked())
	if r := h.wm("", "deploy", "https://github.com/acme/other", "--name", "other", "--database", "").must(t, 2); !strings.Contains(r.stderr, "--database") ||
		len(h.api.DeployAsked()) != asked {
		t.Fatalf("%s", r.stderr)
	}
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "./app", "--port", "8080", "--database", "db_01jb2xk3n4p5q6r7s8t9v0w1x2").must(t, 0)
	added := h.api.DeployAdded()
	if raw, _ := json.Marshal(added[len(added)-1]); !strings.Contains(string(raw), `"database":"db_01jb2xk3n4p5q6r7s8t9v0w1x2"`) {
		t.Fatalf("added %s", raw)
	}
	if r := h.wm("", "deploy", "-h"); !strings.Contains(r.stdout+r.stderr, "--database") {
		t.Fatalf("its help: %s%s", r.stdout, r.stderr)
	}
}
