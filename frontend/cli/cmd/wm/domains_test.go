package main

import (
	"encoding/json"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A domain is added with the two records to make printed, checked until it works, listed and taken off; each as JSON too.
func TestADomainIsAddedCheckedListedAndTakenOff(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	r := h.wm("", "deployments", "domains", "add", "shop", "Shop.Example.com").must(t, 0)
	for _, want := range []string{"shop.example.com", "waiting", "CNAME", "domains.run.wheelmachine.ai", "_wheelmachine.shop.example.com",
		"wheelmachine-verify=", "not found yet"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("%q is not said:\n%s", want, r.stdout)
		}
	}
	if !strings.Contains(r.stderr, "wm deployments domains check shop shop.example.com") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "domains", "add", "shop", "shop.example.com").must(t, 1); !strings.Contains(r.stderr, "already") {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deployments", "domains", "ls", "shop").must(t, 0)
	if !strings.Contains(r.stdout, "shop.example.com") || !strings.Contains(r.stdout, "0 of 2") || !strings.Contains(r.stdout, "not yet") {
		t.Fatalf("%s", r.stdout)
	}
	h.api.DomainsFound(true)
	r = h.wm("", "deployments", "domains", "check", "shop", "shop.example.com", "--json").must(t, 0)
	var d api.Domain
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil || d.State != api.DomainActive || !d.Records[0].Found || !d.Records[1].Found {
		t.Fatalf("%v %s", err, r.stdout)
	}
	if r := h.wm("", "deployments", "domains", "ls", "shop", "-q").must(t, 0); strings.TrimSpace(r.stdout) != "shop.example.com" {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "domains", "rm", "shop", "shop.example.com").must(t, 0)
	if r := h.wm("", "deployments", "domains", "ls", "shop", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "domains", "rm", "shop", "shop.example.com").must(t, 1); !strings.Contains(r.stderr, "no such domain") {
		t.Fatalf("%s", r.stderr)
	}
	// what is asked wrongly is said, and nothing is called
	if r := h.wm("", "deployments", "domains", "add", "shop").must(t, 2); !strings.Contains(r.stderr, "which deployment, and which domain") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "domains", "move", "shop").must(t, 2); !strings.Contains(r.stderr, "no command") {
		t.Fatalf("%s", r.stderr)
	}
	// and its help says what it is, and nothing of a Deploy not open
	if r := h.wm("", "deployments", "domains", "-h").must(t, 0); !strings.Contains(r.stdout, "add <deployment> <domain>") ||
		strings.Contains(r.stdout, "Not open yet") {
		t.Fatalf("%s", r.stdout)
	}
}

func TestADomainSaysDeployIsNotOpen(t *testing.T) {
	h := newHarness(t)
	h.api.Deploy.Closed = true
	if r := h.wm("", "deployments", "domains", "ls", "dep_01jb2xk3n4p5q6r7s8t9v0w1x2").must(t, 1); !strings.Contains(r.stderr, "Deploy is not open yet") {
		t.Fatalf("%s", r.stderr)
	}
}
