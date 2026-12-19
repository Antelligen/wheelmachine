package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments autoscaling shows a project's switch - off, what it does to each service and what they cost - and turns it: on
// with the code we e-mail its person (off a terminal: sent, and asked for with --code; a wrong one said so, nothing turned), off
// with none, at once. Its words and money are the API's; -q says on or off, --json the switch; anything but on or off is refused
// before anything is asked.
func TestADeployProjectsAutoscalingIsShownAndTurned(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.ConfirmCode = "482913"
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--always-on", "--cpus", "2").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	project := "dpj_" + strings.TrimPrefix(id, "dep_")
	path := "/v1/deploy/projects/" + project + "/autoscaling"
	// shown: off, nothing turned
	if r := h.wm("", "deployments", "autoscaling", project).must(t, 0); r.stdout != "Autoscaling is off.\n"+
		"shop gets more instances when busy, and fewer when quiet.\n"+
		"  shop · Ultra · CPU 2X · 4 GB: $0.0500 an hour each\n"+
		"By the second, only while an instance runs. At most 100 each: $5.00 an hour.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodPut, path); ok {
		t.Fatal("turned when it was only shown")
	}
	// on: off a terminal, the code for it sent, and asked for with --code - nothing turned
	r := h.wm("", "deployments", "autoscaling", project, "on").must(t, 2)
	if !strings.Contains(r.stderr, "a…@example.com") || !strings.Contains(r.stderr, "--code") || h.api.ConfirmsSent != 1 {
		t.Fatalf("no code asked for: %q (sent %d)", r.stderr, h.api.ConfirmsSent)
	}
	if req, _ := h.api.Last(http.MethodPost, "/v1/confirm-codes"); !strings.Contains(string(req.Body), `"autoscale_on"`) ||
		!strings.Contains(string(req.Body), project) {
		t.Fatalf("the code asked for: %s", req.Body)
	}
	if r := h.wm("", "deployments", "autoscaling", project, "on", "--code", "111111").must(t, 1); !strings.Contains(r.stderr, "not right") {
		t.Fatalf("a wrong code: %q", r.stderr)
	}
	if r := h.wm("", "deployments", "autoscaling", project, "-q").must(t, 0); r.stdout != "off\n" {
		t.Fatalf("turned on by a wrong code: %q", r.stdout)
	}
	// ...with it: on, the code carried, and its service says so
	if r := h.wm("", "deployments", "autoscaling", project, "on", "--code", "482913").must(t, 0); !strings.HasPrefix(r.stdout, "Autoscaling is on.\n") {
		t.Fatalf("%q", r.stdout)
	}
	if req, _ := h.api.Last(http.MethodPut, path); req.Header.Get("X-Confirm-Code") != "482913" || string(req.Body) != `{"on":true}` {
		t.Fatalf("asked: %v %s", req.Header, req.Body)
	}
	if got := h.wm("", "deployments", "scale", "shop").must(t, 0).stdout; !strings.Contains(got, "Autoscaling is on: from 1 to 100 instances, as busy as it is.") {
		t.Fatalf("%s", got)
	}
	// off: at once, no code
	sent := h.api.ConfirmsSent
	if r := h.wm("", "deployments", "autoscaling", project, "off", "-q").must(t, 0); r.stdout != "off\n" || h.api.ConfirmsSent != sent {
		t.Fatalf("%q (codes sent %d)", r.stdout, h.api.ConfirmsSent-sent)
	}
	off, _ := h.api.Last(http.MethodPut, path)
	if off.Header.Get("X-Confirm-Code") != "" || string(off.Body) != `{"on":false}` {
		t.Fatalf("asked: %v %s", off.Header, off.Body)
	}
	var v api.DeployAutoscaling
	if out := h.wm("", "deployments", "autoscaling", project, "--json").must(t, 0).stdout; json.Unmarshal([]byte(out), &v) != nil || v.On ||
		v.Most != 100 || len(v.Services) != 1 || !v.Services[0].Scales || v.Services[0].Hour != 0.05 || v.ChangedAt == nil {
		t.Fatalf("%s", out)
	}
	// what wm does not take, before anything is asked
	asked := len(h.api.Requests())
	for _, args := range [][]string{{}, {project, "maybe"}, {project, "on", "off"}} {
		h.wm("", append([]string{"deployments", "autoscaling"}, args...)...).must(t, 2)
	}
	if n := len(h.api.Requests()); n != asked {
		t.Fatalf("asked %d more", n-asked)
	}
}

// With the switch on, a service whose scaling was set runs up to its own most, and one never set up to 100: the switch says how
// many each only where each that scales runs up to the same, else what they come to an hour alone - as the dashboard's card says
// it - and --json gives each one's most.
func TestTheSwitchSaysHowManyEachOnlyWhereEachRunsUpToTheSame(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--always-on", "--cpus", "2").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	project := "dpj_" + strings.TrimPrefix(id, "dep_")
	// shop set to 4 at most: 4 each, and its hour at 4
	h.wm("", "deployments", "scale", "shop", "--max", "4").must(t, 0)
	if r := h.wm("", "deployments", "autoscaling", project).must(t, 0); r.stdout != "Autoscaling is off.\n"+
		"shop gets more instances when busy, and fewer when quiet.\n"+
		"  shop · Ultra · CPU 2X · 4 GB: $0.0500 an hour each\n"+
		"By the second, only while an instance runs. At most 4 each: $0.2000 an hour.\n" {
		t.Fatalf("%q", r.stdout)
	}
	h.wm("", "deployments", "autoscaling", project, "on").must(t, 0)
	if got := h.wm("", "deployments", "scale", "shop").must(t, 0).stdout; !strings.Contains(got, "Autoscaling is on: from 1 to 4 instances, as busy as it is.") {
		t.Fatalf("%s", got)
	}
	// api beside it, its scaling never set, up to 100: the hour alone
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "shop", "--start", "./app", "--port", "8080", "--cpus", "2").must(t, 0)
	h.wm("", "deployments", "apply", "api").must(t, 0)
	if r := h.wm("", "deployments", "autoscaling", project).must(t, 0); !strings.HasSuffix(r.stdout,
		"By the second, only while an instance runs. At most $5.20 an hour.\n") || strings.Contains(r.stdout, " each: ") {
		t.Fatalf("%q", r.stdout)
	}
	var v api.DeployAutoscaling
	out := h.wm("", "deployments", "autoscaling", project, "--json").must(t, 0).stdout
	if json.Unmarshal([]byte(out), &v) != nil || v.Most != 100 || v.HourMost != 5.2 || len(v.Services) != 2 {
		t.Fatalf("%s", out)
	}
	for _, s := range v.Services {
		if want := map[string]int{"shop": 4, "api": 100}[s.Name]; !s.Scales || s.Most != want {
			t.Fatalf("%s: up to %d, not %d: %s", s.Name, s.Most, want, out)
		}
	}
}
