package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
)

// The words of reserving, in any of its forms: none of them is wm's to say (the owner, 2026-11-21: a service is paid by
// the hour as it runs, and nothing can be reserved).
var reservingSaid = []string{"reserv", "quarter", "renew", "discount", "% off", "(-10%)", "(-20%)", "paid until", "-plan", "no-renew"}

// The first of the words of reserving s says, or "".
func saysReserving(s string) string {
	lower := strings.ToLower(s)
	for _, w := range reservingSaid {
		if strings.Contains(lower, w) {
			return w
		}
	}
	return ""
}

// wm offers nothing of reserving: wm deploy takes no --plan or --no-renew and sends no plan but a size - the one that fits what
// it deploys, as detect says it, where none is given - never a period or a renewal; wm deployments has no reserve,
// plan or renewals; and neither wm's help, Deploy's, any of its commands', the sizes' nor the agents' rules say reserving, a
// quarter, a renewal or a discount.
func TestWmOffersNothingOfReserving(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	for _, args := range [][]string{
		{"deploy", "https://github.com/acme/quarter", "--name", "quarter", "--plan", "quarter"},
		{"deploy", "https://github.com/acme/later", "--name", "later", "--plan", "later"},
		{"deploy", "https://github.com/acme/once", "--name", "once", "--no-renew"},
	} {
		if r := h.wm("", args...); r.code != 2 {
			t.Errorf("wm %s: exit %d, want 2\n%s%s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
		}
	}
	if asked := h.api.DeployAsked(); len(asked) != 0 {
		t.Errorf("deployed with a plan: %d", len(asked))
	}
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	req, _ := h.api.Last(http.MethodPost, "/v1/deployments")
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	if plan, sent := body["plan"]; sent {
		if p, _ := plan.(map[string]any); len(p) != 1 || p["size"] == nil {
			t.Errorf("a plan of more than a size was sent: %s", req.Body)
		}
	}
	for _, args := range [][]string{{"deployments", "reserve", "shop", "quarter"}, {"deployments", "plan", "shop"}, {"deployments", "renewals"}} {
		if r := h.wm("", args...); r.code != 2 || !strings.Contains(r.stderr, `no command "`+args[1]+`" in wm deployments`) {
			t.Errorf("wm %s: exit %d\n%s%s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
		}
	}
	helps := [][]string{{"-h"}, {"deploy", "-h"}, {"deployments", "-h"}, {"sizes", "-h"}}
	for name := range deploymentCommands {
		helps = append(helps, []string{"deployments", name, "-h"})
	}
	slices.SortFunc(helps, func(a, b []string) int { return strings.Compare(strings.Join(a, " "), strings.Join(b, " ")) })
	for _, args := range helps {
		r := h.wm("", args...)
		if w := saysReserving(r.stdout + r.stderr); w != "" {
			t.Errorf("wm %s says %q:\n%s%s", strings.Join(args, " "), w, r.stdout, r.stderr)
		}
	}
	if r := h.wm("", "deployments", "rules").must(t, 0); saysReserving(r.stdout+r.stderr) != "" {
		t.Errorf("the agents' rules:\n%s%s", r.stdout, r.stderr)
	}
}

// wm sizes says what an hour and a month of a deployment of each size come to, in the account's currency, and nothing
// reserved - no quarter, no year, no share off, no word of reserving opening - and its --json neither.
func TestWmSizesSayAnHourAndAMonthAndNothingReserved(t *testing.T) {
	h := newHarness(t)
	r := h.wm("", "sizes").must(t, 0)
	if w := saysReserving(r.stdout + r.stderr); w != "" || strings.Contains(r.stdout+r.stderr, "%") || strings.Contains(r.stderr, "plans") {
		t.Errorf("wm sizes says %q:\n%s%s", w, r.stdout, r.stderr)
	}
	var deploy [][]string
	for _, l := range lines(r.stdout) {
		if f := strings.Fields(l); len(f) > 0 && (f[0] == "DEPLOY" || len(deploy) > 0) {
			deploy = append(deploy, f)
		}
	}
	if len(deploy) != 11 || strings.Join(deploy[0], " ") != "DEPLOY KIND CPU MEMORY HOUR MONTH AVAILABLE" ||
		strings.Join(deploy[1], " ") != "standard-1x-256mb Standard 1X 256 MB $0.0029/h $2.10 Opens later" ||
		strings.Join(deploy[7], " ") != "ultra-2x-4gb Ultra 2X 4 GB $0.0500/h $36.50 yes" {
		t.Errorf("a deployment's prices: %q\n%s", deploy, r.stdout)
	}
	r = h.wm("", "sizes", "--json").must(t, 0)
	for _, w := range []string{`"quarter`, `"year`, `off_percent"`, `"deploy_plans"`} {
		if strings.Contains(r.stdout, w) {
			t.Errorf("wm sizes --json says %s: %s", w, r.stdout)
		}
	}
	var sizes struct {
		Deploy []map[string]any `json:"deploy"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &sizes); err != nil || len(sizes.Deploy) != 10 || sizes.Deploy[6]["hour"] != 0.05 ||
		sizes.Deploy[6]["month"] != 36.5 {
		t.Errorf("wm sizes --json: %v %s", err, r.stdout)
	}
}

// A deployment is shown with its plan - its kind and its size - and nothing reserved, as text and as JSON, even as an API
// of before would answer one: reserved for a quarter, paid until a day, and renewing then. wm deployments get --json says
// the plan the API says, of a deployment wm deploy made at its size.
func TestADeploymentIsShownWithItsPlanAndNothingReserved(t *testing.T) {
	var d api.Deployment
	if err := json.Unmarshal([]byte(`{"object":"deployment","id":"dep_1","name":"shop","state":"live","port":3000,"keep_awake":true,`+
		`"plan":{"kind":"full","size":"2c4g","period":"quarter","instances":1,"renews":true,"paid_until":"2027-02-21T12:00:00Z"},`+
		`"created_at":"2026-11-21T12:00:00Z","updated_at":"2026-11-21T12:00:00Z"}`), &d); err != nil {
		t.Fatal(err)
	}
	for _, asJSON := range []bool{false, true} {
		var out, errs bytes.Buffer
		a := &app{stdout: &out, stderr: &errs, json: asJSON, getenv: func(string) string { return "" },
			now: func() time.Time { return time.Date(2026, 11, 21, 12, 5, 0, 0, time.UTC) }}
		if err := a.printDeployment(&d); err != nil {
			t.Fatal(err)
		}
		if w := saysReserving(out.String() + errs.String()); w != "" {
			t.Errorf("shown (JSON %v) with %q:\n%s%s", asJSON, w, out.String(), errs.String())
		}
		if asJSON {
			if plan := planSaid(t, out.String()); plan != `{"kind":"full","size":"2c4g"}` {
				t.Errorf("shown as JSON with its plan %s:\n%s", plan, out.String())
			}
		}
	}
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--cpus", "4").must(t, 0)
	r := h.wm("", "deployments", "get", "shop", "--json").must(t, 0)
	if plan := planSaid(t, r.stdout); plan != `{"kind":"ultra","size":"ultra-4x-8gb"}` {
		t.Errorf("wm deployments get --json says its plan as %s:\n%s", plan, r.stdout)
	}
	if w := saysReserving(r.stdout + r.stderr); w != "" {
		t.Errorf("wm deployments get --json says %q:\n%s%s", w, r.stdout, r.stderr)
	}
}

// The plan a deployment's JSON says, compact: "" where it says none.
func planSaid(t *testing.T, s string) string {
	t.Helper()
	var said struct {
		Plan json.RawMessage `json:"plan"`
	}
	if err := json.Unmarshal([]byte(s), &said); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, s)
	}
	if len(said.Plan) == 0 {
		return ""
	}
	var b bytes.Buffer
	if err := json.Compact(&b, said.Plan); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
