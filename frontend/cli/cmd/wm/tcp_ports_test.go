package main

import (
	"encoding/json"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// A TCP port is added with its address printed, listed and taken off; each as JSON too. Before TCP ports open, an add is
// refused in the API's words and the list says so.
func TestATCPPortIsAddedListedAndTakenOff(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	if r := h.wm("", "deployments", "tcp-ports", "add", "shop", "5432").must(t, 1); !strings.Contains(r.stderr, "TCP ports open later.") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "tcp-ports", "ls", "shop").must(t, 0); !strings.Contains(r.stderr, "TCP ports open later.") {
		t.Fatalf("%s", r.stderr)
	}
	h.api.TCPOpen(true)
	r := h.wm("", "deployments", "tcp-ports", "add", "shop", "5432").must(t, 0)
	if strings.TrimSpace(r.stdout) != "shop.run.wheelmachine.ai:20000" || !strings.Contains(r.stderr, "Added TCP port 5432") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	r = h.wm("", "deployments", "tcp-ports", "add", "shop", "1883", "--public", "24242", "--json").must(t, 0)
	var x api.TCPPort
	if err := json.Unmarshal([]byte(r.stdout), &x); err != nil || x.Port != 1883 || x.PublicPort != 24242 || x.Address != "shop.run.wheelmachine.ai:24242" {
		t.Fatalf("%v %s", err, r.stdout)
	}
	if r := h.wm("", "deployments", "tcp-ports", "add", "shop", "5432").must(t, 1); !strings.Contains(r.stderr, "already") {
		t.Fatalf("%s", r.stderr)
	}
	r = h.wm("", "deployments", "tcp-ports", "ls", "shop").must(t, 0)
	for _, want := range []string{"PORT", "ADDRESS", "WOKE", "1883", "shop.run.wheelmachine.ai:24242", "5432", "shop.run.wheelmachine.ai:20000"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("%q is not said:\n%s", want, r.stdout)
		}
	}
	if strings.Index(r.stdout, "1883") > strings.Index(r.stdout, "5432") || strings.Contains(r.stderr, "open later") {
		t.Fatalf("not by the port inside, or said to open later: %s %s", r.stdout, r.stderr)
	}
	if r := h.wm("", "deployments", "tcp-ports", "ls", "shop", "-q").must(t, 0); strings.TrimSpace(r.stdout) !=
		"shop.run.wheelmachine.ai:24242\nshop.run.wheelmachine.ai:20000" {
		t.Fatalf("%s", r.stdout)
	}
	h.wm("", "deployments", "tcp-ports", "rm", "shop", "5432").must(t, 0)
	h.wm("", "deployments", "tcp-ports", "rm", "shop", "1883").must(t, 0)
	if r := h.wm("", "deployments", "tcp-ports", "ls", "shop", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "tcp-ports", "rm", "shop", "5432").must(t, 1); !strings.Contains(r.stderr, "no such TCP port") {
		t.Fatalf("%s", r.stderr)
	}
	// what is asked wrongly is said, and nothing is called
	for _, args := range [][]string{{"add", "shop"}, {"add", "shop", "0"}, {"add", "shop", "http"}, {"rm", "shop", "65536"}} {
		if r := h.wm("", append([]string{"deployments", "tcp-ports"}, args...)...).must(t, 2); !strings.Contains(r.stderr, "port") {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	// and its help says what it is
	if r := h.wm("", "deployments", "tcp-ports", "-h").must(t, 0); !strings.Contains(r.stdout, "add <deployment> <port>") {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "-h").must(t, 0); !strings.Contains(r.stdout, "tcp-ports") {
		t.Fatalf("%s", r.stdout)
	}
}

// An agent's add and its taking off wait for its person where their rules say so, as every write of Deploy's does.
func TestATCPPortAddedByAnAgentWaitsForApproval(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop", "--start", "npm start", "--port", "3000").must(t, 0)
	h.api.TCPOpen(true)
	h.api.HoldDeployCalls(true)
	for _, args := range [][]string{{"add", "shop", "5432"}, {"rm", "shop", "5432"}} {
		r := h.wm("", append([]string{"deployments", "tcp-ports"}, args...)...).must(t, 0)
		if !strings.HasPrefix(r.stdout, "Waiting for your approval: rq_") || !strings.Contains(r.stderr, "runs out in a day") {
			t.Fatalf("%v:\n%s\n%s", args, r.stdout, r.stderr)
		}
	}
	var q api.Request
	if r := h.wm("", "deployments", "tcp-ports", "add", "shop", "5432", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &q) != nil ||
		q.Kind != api.RequestDeploy || q.What == nil || *q.What != "Add a TCP port to shop" {
		t.Fatalf("%s", r.stdout)
	}
	// nothing was done
	h.api.HoldDeployCalls(false)
	if r := h.wm("", "deployments", "tcp-ports", "ls", "shop", "--json").must(t, 0); strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("%s", r.stdout)
	}
}
