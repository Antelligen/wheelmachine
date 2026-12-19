package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// Code Mode through an agent's tools: the typed calls searched, a program run and read again, a run still going waited for and
// stopped, the runs listed; arguments that are not right said so before any call.
func TestCodeModeTools(t *testing.T) {
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, ns := s.tool(2, "search_api", map[string]any{}); isErr || !strings.Contains(ns["text"].(string), "wm.sandboxes") {
		t.Fatalf("%v", ns)
	}
	if isErr, found := s.tool(3, "search_api", map[string]any{"q": "sandbox run"}); isErr || !strings.Contains(found["text"].(string), "wm.sandboxes.run(") {
		t.Fatalf("%v", found)
	}
	if req, _ := f.Last(http.MethodGet, "/v1/code/search"); req.Query.Get("q") != "sandbox run" {
		t.Fatalf("asked %v", req.Query)
	}
	isErr, run := s.tool(4, "run_code", map[string]any{"code": "return 1", "timeout_s": 60, "wait_s": 5})
	if isErr || run["state"] != "done" || run["object"] != "code_run" || run["logs"] == "" {
		t.Fatalf("%v", run)
	}
	sent, _ := f.Last(http.MethodPost, "/v1/code/runs")
	var body map[string]any
	if err := json.Unmarshal(sent.Body, &body); err != nil || body["code"] != "return 1" || body["timeout_s"] != 60.0 || body["wait_s"] != 5.0 {
		t.Fatalf("sent %s", sent.Body)
	}
	if isErr, e := s.tool(5, "run_code", map[string]any{"code": "throw 1"}); isErr || e["state"] != "failed" || e["error"].(map[string]any)["line"] != 3.0 {
		t.Fatalf("a program that failed is an answer, not a tool's error: %v", e)
	}
	_, slow := s.tool(6, "run_code", map[string]any{"code": "sleep", "wait_s": 0})
	if slow["state"] != "running" {
		t.Fatalf("%v", slow)
	}
	if _, got := s.tool(7, "get_code_run", map[string]any{"run": slow["id"], "wait_s": 30}); got["state"] != "done" {
		t.Fatalf("%v", got)
	}
	_, other := s.tool(8, "run_code", map[string]any{"code": "sleep", "wait_s": 0})
	if _, stopped := s.tool(9, "stop_code_run", map[string]any{"run": other["id"]}); stopped["state"] != "stopped" {
		t.Fatalf("%v", stopped)
	}
	if _, list := s.tool(10, "list_code_runs", map[string]any{}); len(list["data"].([]any)) != 4 || list["object"] != "list" {
		t.Fatalf("%v", list)
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"run_code", map[string]any{}, "give code"},
		{"run_code", map[string]any{"code": "1", "timeout_s": 5000}, "timeout_s is 1 to 3600"},
		{"run_code", map[string]any{"code": "1", "wait_s": 700}, "wait_s is 0 to 600"},
		{"get_code_run", map[string]any{}, "give the run"},
		{"stop_code_run", map[string]any{}, "give the run"},
		{"get_code_run", map[string]any{"run": "run_00000000000000000000000099"}, "no such run"},
		{"search_api", map[string]any{"q": strings.Repeat("x", 600)}, "at most 500"},
		{"stop_code_run", map[string]any{"run": "x", "wait_s": 1}, "no argument"},
	} {
		isErr, e := s.tool(20, c.name, c.args)
		if !isErr || !strings.Contains(strings.ToLower(jsonOf(e)), strings.ToLower(c.want)) {
			t.Fatalf("%s %v: %v", c.name, c.args, e)
		}
	}
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }
