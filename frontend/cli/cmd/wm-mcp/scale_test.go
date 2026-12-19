package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// scale_deployment sets how a deployment scales by itself, sending only what it was given - its budget to the cent - and
// answers how it scales now. What cannot be asked is refused before anything is asked; what the API refuses comes back in its
// words; a call its person's rules hold is answered with its request; and it says what it is.
func TestScaleDeploymentSetsHowADeploymentScales(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, made := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000,
		"keep_awake": true, "wait_s": 0})
	if isErr {
		t.Fatalf("%v", made)
	}
	id := made["id"].(string)
	path := "/v1/deploy/projects/dpj_" + strings.TrimPrefix(id, "dep_") + "/services/" + id + "/scaling"
	isErr, got := s.tool(3, "scale_deployment", map[string]any{"deployment": "shop", "min": 1, "max": 4, "budget": 20.004})
	scaling, _ := got["scaling"].(map[string]any)
	if isErr || got["deployment"] != id || got["name"] != "shop" || got["instances"] == nil || scaling["min"] != float64(1) ||
		scaling["max"] != float64(4) || scaling["most"] != float64(4) || scaling["budget"] != float64(20) || scaling["currency"] != "USD" ||
		scaling["state"] != "on" || scaling["words"] != "Scales by itself from 1 to 4 instances." {
		t.Fatalf("%v", got)
	}
	if seen, ok := f.Last(http.MethodPut, path); !ok || string(seen.Body) != `{"min":1,"max":4,"budget":20}` {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	isErr, got = s.tool(4, "scale_deployment", map[string]any{"deployment": id, "budget": 35.5})
	if scaling, _ := got["scaling"].(map[string]any); isErr || scaling["budget"] != 35.5 || scaling["max"] != float64(4) {
		t.Fatalf("%v", got)
	}
	if seen, _ := f.Last(http.MethodPut, path); string(seen.Body) != `{"budget":35.5}` {
		t.Fatalf("%s", seen.Body)
	}
	// refused before anything is asked
	for i, args := range []map[string]any{
		{"deployment": "shop"},
		{"deployment": " ", "min": 1},
		{"deployment": "shop", "min": 0},
		{"deployment": "shop", "max": 2.5},
		{"deployment": "shop", "min": 3, "max": 2},
		{"deployment": "shop", "min": 1, "max": 5},
		{"deployment": "shop", "budget": 4.99},
		{"deployment": "shop", "budget": 250},
		{"deployment": "shop", "most": 3},
	} {
		isErr, got := s.tool(10+i, "scale_deployment", args)
		if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
			t.Fatalf("%v: %v", args, e)
		}
	}
	if seen, _ := f.Last(http.MethodPut, path); string(seen.Body) != `{"budget":35.5}` {
		t.Fatalf("asked: %s", seen.Body)
	}
	// one that sleeps when idle - as its person may ask - scales as any other; and what the API refuses, in its words: a worker
	// runs as one instance
	if isErr, made := s.tool(20, "deploy_app", map[string]any{"url": "https://github.com/acme/blog", "name": "blog", "start": "x", "port": 3000,
		"keep_awake": false, "wait_s": 0}); isErr {
		t.Fatalf("%v", made)
	}
	isErr, got = s.tool(21, "scale_deployment", map[string]any{"deployment": "blog", "max": 3})
	if scaling, _ := got["scaling"].(map[string]any); isErr || scaling["max"] != float64(3) || scaling["state"] != "on" ||
		scaling["words"] != "Scales by itself from 1 to 3 instances. It pauses when idle only while it runs one instance." {
		t.Fatalf("%v", got)
	}
	if isErr, made := s.tool(22, "deploy_app", map[string]any{"url": "https://github.com/acme/queue", "name": "queue", "start": "python3 worker.py",
		"runs_as": "worker", "wait_s": 0}); isErr {
		t.Fatalf("%v", made)
	}
	isErr, got = s.tool(23, "scale_deployment", map[string]any{"deployment": "queue", "max": 2})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "It is a worker, which runs as one instance." {
		t.Fatalf("%v", e)
	}
	// an agent's call held for approval: its request, nothing done
	f.HoldDeployCalls(true)
	isErr, got = s.tool(24, "scale_deployment", map[string]any{"deployment": "shop", "max": 2})
	if isErr || got["object"] != "request" || got["what"] != "Change how shop scales" || got["rule"] != "scale" || got["note"] != heldNoteOf(f, got["id"].(string)) {
		t.Fatalf("%v", got)
	}
	f.HoldDeployCalls(false)
	isErr, got = s.tool(25, "get_deployment", map[string]any{"deployment": "shop"})
	if scaling, _ := got["scaling"].(map[string]any); isErr || scaling["max"] != float64(4) {
		t.Fatalf("%v", got)
	}
	// and what it is: a change, the same each time, that says the rules it meets
	for _, tl := range tools() {
		if tl.Name != "scale_deployment" {
			continue
		}
		if a := tl.Annotations; a.ReadOnlyHint || !a.IdempotentHint || a.DestructiveHint {
			t.Fatalf("%+v", a)
		}
		for _, want := range []string{"scale rule", "limit rule", "calendar month", "as many are added at once as carry it when it is busy, within seconds", "given back once it has been quiet 5 minutes",
			"one that pauses when idle scales the same way", "one with a disk runs as one instance"} {
			if !strings.Contains(tl.Description, want) {
				t.Fatalf("no %q in %s", want, tl.Description)
			}
		}
		return
	}
	t.Fatal("no scale_deployment")
}
