package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments scale shows how a deployment scales by itself, and with flags sets it first, at once: only what was given is
// sent, and it says the numbers in the account's currency and the API's words. What cannot be a number of instances or a
// budget is refused before anything is asked; what the API refuses is said in its words; get shows it; a worker runs as one
// instance; and an agent's call held is said as every held call is.
func TestADeploymentsScalingIsShownAndSet(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--always-on").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	path := "/v1/deploy/projects/dpj_" + strings.TrimPrefix(id, "dep_") + "/services/" + id + "/scaling"
	// shown, nothing set
	if r := h.wm("", "deployments", "scale", "shop").must(t, 0); r.stdout != "shop: 1 instance; those it adds when busy stop at $10 a month ($0.00 so far)\n"+
		"Runs 1 instance, as Fewest and Most are the same.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := h.api.Last(http.MethodPut, path); ok {
		t.Fatal("set when it was only shown")
	}
	// set: the three, then one alone
	r := h.wm("", "deployments", "scale", "shop", "--min", "1", "--max", "4", "--budget", "$20").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPut, path); !ok || string(seen.Body) != `{"min":1,"max":4,"budget":20}` {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	if r.stdout != "shop: from 1 to 4 instances; those it adds when busy stop at $20 a month ($0.00 so far)\nScales by itself from 1 to 4 instances.\n" {
		t.Fatalf("%q", r.stdout)
	}
	h.wm("", "deployments", "scale", id, "--budget", "12.5").must(t, 0)
	if seen, _ := h.api.Last(http.MethodPut, path); string(seen.Body) != `{"budget":12.5}` {
		t.Fatalf("%s", seen.Body)
	}
	if got := h.wm("", "deployments", "get", "shop").must(t, 0).stdout; !strings.Contains(got, "Scaling:") ||
		!strings.Contains(got, "from 1 to 4 instances; those it adds when busy stop at $12.50 a month ($0.00 so far)") {
		t.Fatalf("%s", got)
	}
	var d api.Deployment
	if out := h.wm("", "deployments", "scale", "shop", "--max", "3", "--json").must(t, 0).stdout; json.Unmarshal([]byte(out), &d) != nil ||
		d.ID != id || d.Scaling == nil || d.Scaling.Min != 1 || d.Scaling.Max != 3 || d.Scaling.Most != 4 || d.Scaling.Budget != 12.5 ||
		d.Scaling.State != api.DeployScalingOn {
		t.Fatalf("%s", out)
	}
	if r := h.wm("", "deployments", "scale", "shop", "-q").must(t, 0); r.stdout != id+"\n" {
		t.Fatalf("%q", r.stdout)
	}
	// what wm does not take, before anything is asked
	for _, args := range [][]string{{}, {"shop", "blog"}, {"shop", "--min", "0"}, {"shop", "--max", "-1"}, {"shop", "--budget", "4.99"},
		{"shop", "--budget", "201"}, {"shop", "--budget", "twenty"}, {"shop", "--min", "5", "--max", "2"}, {"shop", "--min", "1.5"},
		{"shop", "--min", "1", "--max", "5"}} {
		h.wm("", append([]string{"deployments", "scale"}, args...)...).must(t, 2)
	}
	if seen, _ := h.api.Last(http.MethodPut, path); string(seen.Body) != `{"max":3}` {
		t.Fatalf("asked: %s", seen.Body)
	}
	// what the API refuses, in its words: Most at most 3 more than Fewest, and 10 at most
	if r := h.wm("", "deployments", "scale", "shop", "--max", "11").must(t, 1); !strings.Contains(r.stderr, "a service runs at most 10 instances") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "scale", "shop", "--max", "5").must(t, 1); !strings.Contains(r.stderr, "max is at most 3 more than min (4)") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "scale", "shop", "--min", "6").must(t, 1); !strings.Contains(r.stderr, "min is at most max (3)") {
		t.Fatalf("%s", r.stderr)
	}
	// one that sleeps when idle - as its person may ask - scales as any other, and says when it pauses
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog", "--sleep-when-idle").must(t, 0)
	if r := h.wm("", "deployments", "scale", "blog").must(t, 0); r.stdout != "blog: 1 instance; those it adds when busy stop at $10 a month ($0.00 so far)\n"+
		"Runs 1 instance, as Fewest and Most are the same.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if r := h.wm("", "deployments", "scale", "blog", "--max", "3").must(t, 0); r.stdout != "blog: from 1 to 3 instances; those it adds when busy stop at "+
		"$10 a month ($0.00 so far)\nScales by itself from 1 to 3 instances. It pauses when idle only while it runs one instance.\n" {
		t.Fatalf("%q", r.stdout)
	}
	// a worker runs as one instance: said, and refused in the API's words
	h.wm("", "deploy", "https://github.com/acme/queue", "--name", "queue", "--runs-as", "worker", "--start", "python3 worker.py").must(t, 0)
	if r := h.wm("", "deployments", "scale", "queue").must(t, 0); r.stdout != "queue is a worker, which runs as one instance.\n" {
		t.Fatalf("%q", r.stdout)
	}
	if got := h.wm("", "deployments", "get", "queue").must(t, 0).stdout; strings.Contains(got, "Scaling:") {
		t.Fatalf("%s", got)
	}
	if r := h.wm("", "deployments", "scale", "queue", "--max", "2").must(t, 1); !strings.Contains(r.stderr, "It is a worker, which runs as one instance.") {
		t.Fatalf("%s", r.stderr)
	}
	// an agent's call held for approval is said, and nothing is set
	h.api.HoldDeployCalls(true)
	r = h.wm("", "deployments", "scale", "shop", "--budget", "50").must(t, 0)
	if !strings.HasPrefix(r.stdout, "Waiting for your approval: rq_") || !strings.Contains(r.stderr, "runs out in a day") {
		t.Fatalf("%s\n%s", r.stdout, r.stderr)
	}
	var q api.Request
	if out := h.wm("", "deployments", "scale", "shop", "--max", "2", "--json").must(t, 0).stdout; json.Unmarshal([]byte(out), &q) != nil ||
		q.Rule == nil || *q.Rule != api.DeployRuleScale || q.What == nil || *q.What != "Change how shop scales" {
		t.Fatalf("%s", out)
	}
	h.api.HoldDeployCalls(false)
	if r := h.wm("", "deployments", "scale", "shop").must(t, 0); !strings.Contains(r.stdout, "from 1 to 3 instances; those it adds when busy stop at $12.50") {
		t.Fatalf("%s", r.stdout)
	}
	// and the help says what busy and quiet are, and what the budget holds
	help := strings.Join(strings.Fields(h.wm("", "deployments", "scale", "-h").must(t, 0).stdout), " ")
	for _, want := range []string{"--min", "--max", "--budget", "adds instances by itself", "as many at once as carry it", "16 requests or more on their way",
		"looked at every 2 seconds", "70%", "2 whole minutes", "gives back what it no longer needs when it is quiet for 5 minutes",
		"autoscaling switch on, it runs from --min up to --max once you have set its scaling here, or up to 100 instances if you never have",
		"calendar month (UTC)",
		"sleeps only while it runs one instance", "up to 3 extra instances", "those it added stop"} {
		if !strings.Contains(help, want) {
			t.Fatalf("no %q in %s", want, help)
		}
	}
	if !strings.Contains(h.wm("", "deployments", "-h").must(t, 0).stdout, "scale <deployment>") {
		t.Fatal("not in the help")
	}
}

// A scaling's line says its numbers in the account's currency: a whole budget without cents, what was spent as money says it.
func TestAScalingsLineSaysItsNumbersInTheAccountsCurrency(t *testing.T) {
	for _, c := range []struct {
		s    api.DeployScaling
		want string
	}{
		{api.DeployScaling{Min: 1, Max: 4, Budget: 20, Spent: 3.12, Currency: api.CurrencyUSD},
			"from 1 to 4 instances; those it adds when busy stop at $20 a month ($3.12 so far)"},
		{api.DeployScaling{Min: 2, Max: 2, Budget: 20.5, Spent: 0.25, Currency: api.CurrencyEUR},
			"2 instances; those it adds when busy stop at €20.50 a month (€0.2500 so far)"},
		{api.DeployScaling{Min: 1, Max: 1, Budget: 10, Currency: api.CurrencyGBP}, "1 instance; those it adds when busy stop at £10 a month (£0.00 so far)"},
	} {
		if got := scalingWords(&c.s); got != c.want {
			t.Fatalf("%q, want %q", got, c.want)
		}
	}
}
