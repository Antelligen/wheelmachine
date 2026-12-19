package fakeapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"wheelmachine/frontend/cli/api"
)

// Code Mode, as the API answers it, for the tests of wm code and wm-mcp's Code Mode tools: a program is not run, it is read. One
// that says `throw` fails with that as its message and its line; one that says `sleep` is still running at any wait; anything else
// is done and returns the number of its lines and the first word it says. A search answers the namespaces, or one line for the words.

func (s *Server) codeModeRoutes(mux *http.ServeMux) {
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /v1/code/search":          s.searchCode,
		"POST /v1/code/runs":           s.createCodeRun,
		"GET /v1/code/runs":            s.listCodeRuns,
		"GET /v1/code/runs/{id}":       s.getCodeRun,
		"POST /v1/code/runs/{id}/stop": s.stopCodeRun,
	} {
		mux.HandleFunc(pattern, fn)
	}
}

func (s *Server) searchCode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	text := "wm.machines  // Machines\nwm.sandboxes  // Sandboxes\n"
	hits := []api.CodeSearchHit{{Name: "machines", Kind: "namespace", Declaration: "wm.machines"}, {Name: "sandboxes", Kind: "namespace", Declaration: "wm.sandboxes"}}
	if q != "" {
		text = "wm.sandboxes.run(sandboxId: string, command: string): Promise<ExecResult>\n  // Runs a command in the sandbox.\n"
		hits = []api.CodeSearchHit{{Name: "sandboxes.run", Kind: "function", Declaration: "wm.sandboxes.run"}}
	}
	reply(w, 200, api.CodeSearch{Object: "code_search", Q: q, Text: text, Hits: hits})
}

func (s *Server) createCodeRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code     *string  `json:"code"`
		TimeoutS *float64 `json:"timeout_s"`
		WaitS    *float64 `json:"wait_s"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Code == nil || strings.TrimSpace(*in.Code) == "" {
		refuse(w, r, Refusal{Status: 400, Code: "invalid_request", Detail: "give `code`"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := api.CodeRun{Object: "code_run", ID: s.newID("run_"), State: "done", Logs: "", Error: json.RawMessage("null"),
		Calls: json.RawMessage(`{"total":2,"by_route":{},"failed":[],"slowest":[]}`), DurationMS: 12, CreatedAt: s.Now().UTC()}
	code := *in.Code
	switch {
	case strings.Contains(code, "throw"):
		run.State, run.Result = "failed", json.RawMessage("null")
		run.Error = json.RawMessage(`{"message":"boom","line":3}`)
	case strings.Contains(code, "sleep"):
		run.State, run.Result = "running", json.RawMessage("null")
	default:
		first := strings.Fields(code)
		word := ""
		if len(first) > 0 {
			word = first[0]
		}
		run.Result, _ = json.Marshal(map[string]any{"lines": strings.Count(code, "\n") + 1, "first": word})
	}
	run.Logs = "hello from the program\n"
	if s.codeRuns == nil {
		s.codeRuns = map[string]*api.CodeRun{}
	}
	s.codeRuns[run.ID] = &run
	s.codeOrder = append(s.codeOrder, run.ID)
	w.Header().Set("Location", "/v1/code/runs/"+run.ID)
	reply(w, 201, run)
}

func (s *Server) codeRunAt(w http.ResponseWriter, r *http.Request) *api.CodeRun {
	run := s.codeRuns[r.PathValue("id")]
	if run == nil {
		refuse(w, r, Refusal{Status: 404, Code: "not_found", Detail: "no such run"})
	}
	return run
}

func (s *Server) getCodeRun(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.codeRunAt(w, r); run != nil {
		if run.State == "running" && r.URL.Query().Get("wait_s") != "" && r.URL.Query().Get("wait_s") != "0" {
			run.State, run.Result = "done", json.RawMessage(`{"waited":true}`)
		}
		reply(w, 200, run)
	}
}

func (s *Server) stopCodeRun(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.codeRunAt(w, r); run != nil {
		if run.State == "running" {
			run.State = "stopped"
		}
		reply(w, 200, run)
	}
}

func (s *Server) listCodeRuns(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []api.CodeRun{}
	for i := len(s.codeOrder) - 1; i >= 0; i-- {
		run := *s.codeRuns[s.codeOrder[i]]
		run.Logs, run.Result = "", json.RawMessage("null")
		out = append(out, run)
	}
	reply(w, 200, api.CodeRunList{Object: "list", Data: out})
}
