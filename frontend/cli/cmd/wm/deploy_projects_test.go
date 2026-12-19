package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments projects says whether a name is free, makes an empty project there, lists it and deletes it whole - asking
// first, and only once it is said to.
func TestDeployProjectsAreMadeLookedAtListedAndDeletedWhole(t *testing.T) {
	h := newHarness(t)
	if r := h.wm("", "deployments", "projects", "name", "shop").must(t, 0); strings.TrimSpace(r.stdout) != "Free: https://shop.run.wheelmachine.ai" {
		t.Fatalf("%q", r.stdout)
	}
	r := h.wm("", "deployments", "projects", "new", "shop", "--place", "helsinki").must(t, 0)
	if !strings.Contains(r.stdout, "https://shop.run.wheelmachine.ai") || !strings.Contains(r.stdout, "helsinki") {
		t.Fatalf("%s", r.stdout)
	}
	seen, ok := h.api.Last(http.MethodPost, "/v1/deploy/projects")
	var asked map[string]any
	if !ok || json.Unmarshal(seen.Body, &asked) != nil || asked["name"] != "shop" || asked["place"] != "helsinki" || asked["project"] != nil ||
		seen.Header.Get("Idempotency-Key") == "" {
		t.Fatalf("asked: %v %s", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "projects", "name", "shop").must(t, 1); strings.TrimSpace(r.stdout) != "That name is taken." {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "projects", "new", "Shop").must(t, 1); !strings.Contains(r.stderr, "Small letters, digits and single dashes") {
		t.Fatalf("%s", r.stderr)
	}
	id := strings.TrimSpace(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout)
	if !strings.HasPrefix(id, "dpj_") {
		t.Fatalf("%q", id)
	}
	if out := lines(h.wm("", "deployments", "projects", "ls").must(t, 0).stdout); len(out) != 2 || !strings.Contains(out[1], "empty") ||
		!strings.Contains(out[1], "https://shop.run.wheelmachine.ai") {
		t.Fatalf("%q", out)
	}
	// deleted only once it is said to be
	h.wm("no\n", "deployments", "projects", "rm", "shop").must(t, 2)
	if got := lines(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout); len(got) != 1 {
		t.Fatalf("%q", got)
	}
	if r := h.wm("", "deployments", "projects", "rm", "--yes", "shop").must(t, 0); strings.TrimSpace(r.stdout) != id {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodDelete, "/v1/deploy/projects/"+id); !ok {
		t.Fatal("not asked to delete it")
	}
	if got := h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout; strings.TrimSpace(got) != "" {
		t.Fatalf("%q", got)
	}
	if r := h.wm("", "deployments", "projects", "rm", "--yes", "shop").must(t, 1); !strings.Contains(r.stderr, "shop") {
		t.Fatalf("%s", r.stderr)
	}
	// a project deleted takes its deployments with it
	h.wm("", "deploy", "https://github.com/acme/api").must(t, 0)
	h.wm("", "deployments", "projects", "rm", "--yes", "api").must(t, 0)
	if got := h.wm("", "deployments", "ls", "-q").must(t, 0).stdout; strings.TrimSpace(got) != "" {
		t.Fatalf("its deployment stays: %q", got)
	}
	h.api.Deploy.Closed = true
	if r := h.wm("", "deployments", "projects", "new", "blog").must(t, 1); !strings.Contains(r.stderr, "Deploy is not open yet") {
		t.Fatalf("%s", r.stderr)
	}
}

// A deploy project's settings are shown and changed, the project named by its id or by a deployment of it; only what is
// asked for is sent; what the API refuses is said as it said it, and what cannot be a setting is refused before anything
// is asked.
func TestADeployProjectsSettingsAreShownAndChanged(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	r := h.wm("", "deployments", "projects", "get", "shop").must(t, 0)
	if !strings.Contains(r.stdout, "off: no address is slowed") || !strings.Contains(r.stdout, "Slowed today:") ||
		!strings.Contains(r.stdout, "nothing") || !strings.Contains(r.stdout, "Deploy on push:") {
		t.Fatalf("%s", r.stdout)
	}
	var p api.DeployProject
	r = h.wm("", "deployments", "projects", "set", "shop", "--protection=false", "--per-minute", "1200", "--json").must(t, 0)
	if json.Unmarshal([]byte(r.stdout), &p) != nil || !strings.HasPrefix(p.ID, "dpj_") || p.Protection == nil || p.Protection.On || p.Protection.PerMinute != 1200 {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+p.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"protection":{"on":false,"per_minute":1200}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "projects", "get", p.ID).must(t, 0); !strings.Contains(r.stdout, "off: no address is slowed") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "projects", "set", p.ID, "-q", "--protection").must(t, 0); r.stdout != p.ID+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	// under attack: off until it is turned on, sent alone, said, and taken out
	if r := h.wm("", "deployments", "projects", "get", p.ID).must(t, 0); !regexp.MustCompile(`(?m)^Under attack:\s+off$`).MatchString(r.stdout) {
		t.Fatalf("%s", r.stdout)
	}
	r = h.wm("", "deployments", "projects", "set", "shop", "--under-attack", "--json").must(t, 0)
	if json.Unmarshal([]byte(r.stdout), &p) != nil || p.Protection == nil || !p.Protection.UnderAttack || !p.Protection.On {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+p.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"protection":{"under_attack":true}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "projects", "get", "shop").must(t, 0); !regexp.MustCompile(`(?m)^Under attack:\s+on$`).MatchString(r.stdout) {
		t.Fatalf("%s", r.stdout)
	}
	// (protection off while under attack: one address is still held to 60 a minute, and said so)
	if r := h.wm("", "deployments", "projects", "set", "shop", "--protection=false").must(t, 0); !strings.Contains(r.stdout, "off, but under attack: at most 60") {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "projects", "set", "shop", "--protection").must(t, 0)
	h.wm("", "deployments", "projects", "set", "shop", "--under-attack=false").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+p.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"protection":{"under_attack":false}}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	// an address sends no pushes: refused as the API refuses it
	if r := h.wm("", "deployments", "projects", "set", "shop", "--push-deploys").must(t, 1); !strings.Contains(r.stderr, "repository") {
		t.Fatalf("%s", r.stderr)
	}
	asked := len(h.api.Requests())
	for _, args := range [][]string{
		{"deployments", "projects"},
		{"deployments", "projects", "no-such"},
		{"deployments", "projects", "get"},
		{"deployments", "projects", "set", "shop"},
		{"deployments", "projects", "set", "shop", "--per-minute", "150"},
		{"deployments", "projects", "set", "shop", "--per-minute", "20000"},
		{"deployments", "projects", "set", "shop", "--per-minute", "0"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if n := len(h.api.Requests()); n != asked {
		t.Fatalf("%d asked of what could not be", n-asked)
	}
	// named by its own name too, as the group's other commands name one - an empty one among them - and by a deployment's id
	h.wm("", "deployments", "projects", "new", "lab").must(t, 0)
	if r := h.wm("", "deployments", "projects", "get", "lab").must(t, 0); !strings.Contains(r.stdout, "lab") {
		t.Fatalf("%s", r.stdout)
	}
	dep := strings.TrimSpace(h.wm("", "deployments", "ls", "-q").must(t, 0).stdout)
	if r := h.wm("", "deployments", "projects", "get", dep).must(t, 0); !strings.HasPrefix(dep, "dep_") || !strings.Contains(r.stdout, p.ID) {
		t.Fatalf("%q: %s", dep, r.stdout)
	}
}

// A deploy project's alerts are shown - each on or off, and who gets them - and set, the project named by its name or its id:
// only what is asked for is sent, where they go replaced as a whole; what the API refuses is said as it said it, and what cannot
// be an alert is refused before anything is asked.
func TestADeployProjectsAlertsAreShownAndSet(t *testing.T) {
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	r := h.wm("", "deployments", "projects", "alerts", "shop").must(t, 0)
	for _, want := range []string{"crash:", "deploy_fails:", "busy:", "errors:", "agent_asks:", "job_fails:", "scaling_held:", "Sent to:", "you@example.com"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("%q not in %s", want, r.stdout)
		}
	}
	// (as it is made, every alert is on but a scheduled job's failed run and scaling held by its budget, off until turned on)
	for _, line := range lines(r.stdout) {
		if strings.Contains(line, "off") != (strings.HasPrefix(line, "job_fails:") || strings.HasPrefix(line, "scaling_held:")) {
			t.Fatalf("as it is made, every alert is on but job_fails and scaling_held: %s", r.stdout)
		}
	}
	// scaling_held is turned on and off as the others are, only it sent
	h.wm("", "deployments", "projects", "alerts", "shop", "--on", "scaling_held").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPut, "/v1/deploy/projects/"+strings.TrimSpace(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout)+
		"/alerts"); !ok || strings.TrimSpace(string(seen.Body)) != `{"alerts":{"scaling_held":true}}` {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	for _, line := range lines(h.wm("", "deployments", "projects", "alerts", "shop").must(t, 0).stdout) {
		if strings.HasPrefix(line, "scaling_held:") && strings.Contains(line, "off") {
			t.Fatalf("still off: %s", line)
		}
	}
	h.wm("", "deployments", "projects", "alerts", "shop", "--off", "scaling_held").must(t, 0)
	var got api.DeployAlerts
	r = h.wm("", "deployments", "projects", "alerts", "shop", "--off", "busy,errors", "--on", "crash", "--to", " You@Example.com ", "--json").must(t, 0)
	if json.Unmarshal([]byte(r.stdout), &got) != nil || got.Alerts.Busy || got.Alerts.Errors || !got.Alerts.Crash || len(got.SendTo) != 1 ||
		got.SendTo[0].To != "you@example.com" || !got.SendTo[0].On {
		t.Fatalf("%s", r.stdout)
	}
	p := strings.TrimSpace(h.wm("", "deployments", "projects", "ls", "-q").must(t, 0).stdout)
	if seen, ok := h.api.Last(http.MethodPut, "/v1/deploy/projects/"+p+"/alerts"); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"alerts":{"crash":true,"busy":false,"errors":false},"send_to":[{"kind":"email","to":"You@Example.com","on":true}]}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "projects", "alerts", p).must(t, 0); !strings.Contains(r.stdout, "busy:") || !strings.Contains(r.stdout, "off") {
		t.Fatalf("%s", r.stdout)
	}
	// sent nowhere, then the id alone
	if r := h.wm("", "deployments", "projects", "alerts", "shop", "--to", "").must(t, 0); !strings.Contains(r.stdout, "nobody") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "projects", "alerts", "shop", "-q", "--on", "busy").must(t, 0); r.stdout != p+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	// an address of nobody here: refused as the API refuses it
	if r := h.wm("", "deployments", "projects", "alerts", "shop", "--to", "someone@example.com").must(t, 1); !strings.Contains(r.stderr, "sees this project") {
		t.Fatalf("%s", r.stderr)
	}
	asked := len(h.api.Requests())
	for _, args := range [][]string{
		{"deployments", "projects", "alerts"},
		{"deployments", "projects", "alerts", "shop", "--on", "naps"},
		{"deployments", "projects", "alerts", "shop", "--on", "busy", "--off", "busy"},
		{"deployments", "projects", "alerts", "shop", "lab"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if n := len(h.api.Requests()); n != asked {
		t.Fatalf("%d asked of what could not be", n-asked)
	}
	// an empty project's are set once something is deployed in it
	h.wm("", "deployments", "projects", "new", "lab").must(t, 0)
	if r := h.wm("", "deployments", "projects", "alerts", "lab").must(t, 0); !strings.Contains(r.stdout, "you@example.com") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "projects", "alerts", "lab", "--off", "busy").must(t, 1); !strings.Contains(r.stderr, "no service yet") {
		t.Fatalf("%s", r.stderr)
	}
}
