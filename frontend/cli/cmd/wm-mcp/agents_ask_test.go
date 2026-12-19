package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// What a held call's tool says of it, for the fake's account: where its person approves it, and to wait for them.
func heldNoteOf(f *fakeapi.Server, id string) string {
	return heldNote(id, dashboard+"/deploy?view=activity&account="+f.Account)
}

// An agent sets a plain value, and its app gets it with no other step: the change is deployed by itself, being the one that waits. With
// another change waiting nothing is deployed, and the answer says so; apply false leaves it to wait; and one of value, from_secrets
// and set_by is given, never two.
func TestAnAgentSetsAPlainValueAndItIsDeployedByItself(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	isErr, set := s.tool(3, "set_variable", map[string]any{"deployment": "shop", "name": "GREETING", "value": "team"})
	deploy, _ := set["deploy"].(map[string]any)
	if isErr || deploy == nil || set["note"] != nil || len(set["data"].([]any)) != 1 {
		t.Fatalf("set and deployed: %v", set)
	}
	services, _ := deploy["services"].([]any)
	if len(services) != 1 || services[0].(map[string]any)["service"] != id || services[0].(map[string]any)["state"] != "deploying" {
		t.Fatalf("its deploy: %v", deploy)
	}
	sent, ok := f.Last("POST", "/v1/deploy/projects/"+made["deploy_project"].(string)+"/deploy")
	if !ok || !strings.Contains(string(sent.Body), made["environment"].(string)) {
		t.Fatalf("Deploy pressed for its environment: %v %s", ok, sent.Body)
	}
	// (its run ends, as the API's would: the app starts with it)
	person, err := api.New(api.WithBaseURL(f.URL), api.WithKey(f.Key))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := person.WaitForDeployment(ctx, id, time.Minute); err != nil {
		t.Fatal(err)
	}
	isErr, listed := s.tool(4, "list_variables", map[string]any{"deployment": "shop"})
	if data := listed["data"].([]any); isErr || len(data) != 1 || data[0].(map[string]any)["value"] != "team" || data[0].(map[string]any)["change"] != nil {
		t.Fatalf("live: %v", listed)
	}

	// another change waiting, the person's own: nothing is deployed, and it says so
	if _, err := person.AddDeployVar(ctx, made["deploy_project"].(string), api.DeployVarSet{Name: "LOG_LEVEL", Value: api.Ptr("debug"),
		UsedBy: []string{id}, Environment: made["environment"].(string)}); err != nil {
		t.Fatal(err)
	}
	pressed := len(pressesOf(f))
	isErr, set = s.tool(5, "set_variable", map[string]any{"deployment": "shop", "name": "GREETING", "value": "everyone"})
	if isErr || set["deploy"] != nil || set["note"] != "Set, and not deployed yet: 1 other change waits in its environment. apply_deploy_changes deploys them all together." ||
		len(pressesOf(f)) != pressed {
		t.Fatalf("waiting with another: %v", set)
	}
	// apply false: it waits, said nothing of
	isErr, set = s.tool(6, "set_variable", map[string]any{"deployment": "shop", "name": "MODE", "value": "fast", "apply": false})
	if isErr || set["deploy"] != nil || set["note"] != nil || len(pressesOf(f)) != pressed {
		t.Fatalf("apply false: %v", set)
	}
	for i, args := range []map[string]any{
		{"deployment": "shop", "name": "MODE"},
		{"deployment": "shop", "name": "MODE", "value": "fast", "from_secrets": true},
		{"deployment": "shop", "name": "MODE", "value": "fast", "set_by": "shop"},
	} {
		isErr, got := s.tool(10+i, "set_variable", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "give one of value, from_secrets or set_by" {
			t.Fatalf("%v: %v", args, e)
		}
	}
}

// Deploy pressed, each time it was.
func pressesOf(f *fakeapi.Server) []fakeapi.Request {
	var out []fakeapi.Request
	for _, r := range f.Requests() {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/deploy") && strings.HasPrefix(r.Path, "/v1/deploy/projects/") {
			out = append(out, r)
		}
	}
	return out
}

// Every call this server makes is marked as an agent's (X-Agent: wm-mcp), so that the API holds its deletes and limits to its person's
// rules; and a call held so answers with the link where the person approves it.
func TestWmMcpsCallsAreMarkedAsAnAgentsAndAHeldOneLinksItsApproval(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000}); isErr {
		t.Fatalf("%v", made)
	}
	f.HoldDeployCalls(true)
	isErr, got := s.tool(3, "delete_deployment", map[string]any{"deployment": "shop"})
	id, _ := got["id"].(string)
	link := "https://app.wheelmachine.ai/deploy?view=activity&account=" + f.Account
	if note, _ := got["note"].(string); isErr || got["state"] != "waiting" || note != heldNoteOf(f, id) || !strings.Contains(note, link+" - then wait") ||
		!strings.Contains(note, "request "+id+" waits") {
		t.Fatalf("held: %v", got)
	}
	all := f.Requests()
	if len(all) < 4 {
		t.Fatalf("calls: %d", len(all))
	}
	for _, r := range all {
		if r.Header.Get(api.HeaderAgent) != "wm-mcp" {
			t.Fatalf("%s %s is not marked as an agent's: %q", r.Method, r.Path, r.Header.Get(api.HeaderAgent))
		}
	}
}

// deploy_request with wait_s answers within seconds of the request being decided, and as it stands when wait_s runs out; without it,
// at once.
func TestDeployRequestWaitsForThePersonsDecision(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000}); isErr {
		t.Fatalf("%v", made)
	}
	f.HoldDeployCalls(true)
	_, held := s.tool(3, "delete_deployment", map[string]any{"deployment": "shop"})
	id := held["id"].(string)
	if isErr, got := s.tool(4, "deploy_request", map[string]any{"request": id}); isErr || got["state"] != "waiting" {
		t.Fatalf("at once: %v", got)
	}
	began := time.Now()
	if isErr, got := s.tool(5, "deploy_request", map[string]any{"request": id, "wait_s": 1.5}); isErr || got["state"] != "waiting" ||
		time.Since(began) < 1500*time.Millisecond {
		t.Fatalf("still waiting once wait_s ran out, after %s: %v", time.Since(began), got)
	}
	decided := make(chan time.Time, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		f.DecideDeploy(id, true)
		decided <- time.Now()
	}()
	isErr, got := s.tool(6, "deploy_request", map[string]any{"request": id, "wait_s": 60})
	answered := time.Now()
	if isErr || got["state"] != "done" {
		t.Fatalf("decided: %v", got)
	}
	if after := answered.Sub(<-decided); after > 3*time.Second {
		t.Fatalf("answered %s after it was decided", after)
	}
	isErr, got = s.tool(7, "deploy_request", map[string]any{"request": id, "wait_s": 601})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
		t.Fatalf("%v", e)
	}
}
