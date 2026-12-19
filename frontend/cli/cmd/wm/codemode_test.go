package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wm code search, run, runs and stop: the typed calls found by their words, a program read from a file or from standard input and
// what it returned printed (the whole answer with --json), the runs listed, and one stopped; and the code hosts' own commands,
// which share the word, go on as they were.
func TestCodeModeCommands(t *testing.T) {
	h := newHarness(t)
	if got := h.wm("", "code", "search").must(t, 0); !strings.Contains(got.stdout, "wm.sandboxes") {
		t.Fatalf("search %q", got.stdout)
	}
	if got := h.wm("", "code", "search", "sandbox", "run").must(t, 0); !strings.Contains(got.stdout, "wm.sandboxes.run(") {
		t.Fatalf("search words %q", got.stdout)
	}
	if req, ok := h.api.Last(http.MethodGet, "/v1/code/search"); !ok || req.Query.Get("q") != "sandbox run" {
		t.Fatalf("asked %v", req)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "prog.ts")
	if err := os.WriteFile(file, []byte("const x: number = 1;\nreturn x;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := h.wm("", "code", "run", file, "--timeout", "90s", "--wait", "10s").must(t, 0)
	if !strings.Contains(r.stdout, `"lines": 3`) || !strings.Contains(r.stderr, "hello from the program") || !strings.Contains(r.stderr, "2 API calls") {
		t.Fatalf("run: %q %q", r.stdout, r.stderr)
	}
	req, _ := h.api.Last(http.MethodPost, "/v1/code/runs")
	var sent map[string]any
	if err := json.Unmarshal(req.Body, &sent); err != nil || sent["timeout_s"] != 90.0 || sent["wait_s"] != 10.0 || !strings.Contains(sent["code"].(string), "const x: number") {
		t.Fatalf("sent %s", req.Body)
	}
	// from standard input, and the whole answer for an agent
	j := h.wm("return 7", "--json", "code", "run", "-").must(t, 0)
	var run map[string]any
	if err := json.Unmarshal([]byte(j.stdout), &run); err != nil || run["state"] != "done" || run["object"] != "code_run" || run["result"] == nil {
		t.Fatalf("--json %q (%v)", j.stdout, err)
	}
	// a program that throws ends wm with 1 and says its line
	f := h.wm("throw new Error('x')", "code", "run", "-").must(t, 1)
	if !strings.Contains(f.stderr, "failed: boom (line 3)") {
		t.Fatalf("failed %q", f.stderr)
	}
	// one still going is left going, and stopped
	g := h.wm("await sleep(9)", "code", "run", "-", "--wait", "0s").must(t, 0)
	if !strings.Contains(g.stdout, "still running: run_") {
		t.Fatalf("running %q", g.stdout)
	}
	id := strings.Fields(strings.TrimPrefix(g.stdout, "still running: "))[0]
	if list := h.wm("", "code", "runs").must(t, 0); !strings.Contains(list.stdout, id) || !strings.Contains(list.stdout, "running") {
		t.Fatalf("runs %q", list.stdout)
	}
	if st := h.wm("", "code", "stop", id).must(t, 0); !strings.Contains(st.stdout, id+": stopped") {
		t.Fatalf("stop %q", st.stdout)
	}
	for _, c := range []struct {
		args []string
		in   string
		want string
	}{
		{[]string{"code", "run"}, "", "the file to run"},
		{[]string{"code", "run", "-", "--timeout", "2h"}, "x", "--timeout is 1s to 1h"},
		{[]string{"code", "run", "-", "--wait", "11m"}, "x", "--wait is 0s to 10m"},
		{[]string{"code", "stop"}, "", "which run to stop"},
	} {
		if r := h.wm(c.in, c.args...).must(t, 2); !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v: %q", c.args, r.stderr)
		}
	}
	if r := h.wm("", "code", "run", filepath.Join(dir, "none.ts")).must(t, 1); !strings.Contains(r.stderr, "none.ts") {
		t.Fatalf("a file that is not there: %q", r.stderr)
	}
	if r := h.wm("   ", "code", "run", "-").must(t, 1); !strings.Contains(r.stderr, "empty") {
		t.Fatalf("an empty program: %q", r.stderr)
	}
	// the code hosts' own commands go on as they were
	if r := h.wm("", "code", "connect").must(t, 2); !strings.Contains(r.stderr, "wm code connect github") {
		t.Fatalf("connect %q", r.stderr)
	}
	if help := h.wm("", "code", "help").must(t, 0); !strings.Contains(help.stdout, "Code Mode") || !strings.Contains(help.stdout, "run <file.ts") {
		t.Fatalf("help %q", help.stdout)
	}
}
