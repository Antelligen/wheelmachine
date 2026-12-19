package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent is offered nothing of reserving (the owner, 2026-11-21: a service is paid by the hour as it runs, and nothing can
// be reserved): no tool reads or changes a plan, deploy_app takes no plan, and neither a tool, the instructions nor
// tools.json - the hosted server's copy - say reserving, a quarter, a renewal or a discount. deploy_app given a plan is told
// there is no such argument, and nothing is made; the tool that read plans is no tool.
func TestAnAgentIsOfferedNothingOfReserving(t *testing.T) {
	deployOpenHere(t)
	said := []string{instructions, deployInstructions, hostedDeployInstructions}
	for _, tl := range tools() {
		if tl.Name == "deployment_plan" {
			t.Errorf("deployment_plan is a tool")
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tl.InputSchema, &schema); err != nil {
			t.Fatalf("%s: %v", tl.Name, err)
		}
		if _, has := schema.Properties["plan"]; has {
			t.Errorf("%s takes a plan", tl.Name)
		}
		said = append(said, tl.Name+": "+tl.Title+" "+tl.Description+" "+string(tl.InputSchema))
	}
	file, err := os.ReadFile(toolsFile)
	if err != nil {
		t.Fatal(err)
	}
	said = append(said, string(file))
	for _, words := range said {
		lower := strings.ToLower(words)
		for _, w := range []string{"reserv", "quarter", "renew", "discount", "% off", "paid from credit now", "deployment_plan"} {
			if strings.Contains(lower, w) {
				t.Errorf("%q is said: %.240s", w, words)
			}
		}
	}
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	got := s.request(2, "tools/call", map[string]any{"name": "deployment_plan", "arguments": map[string]any{"deployment": "shop"}})
	if e, _ := got["error"].(map[string]any); e == nil || e["message"] != "Unknown tool: deployment_plan" {
		t.Errorf("the tool that read plans: %v", got)
	}
	isErr, body := s.tool(3, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000,
		"plan": "quarter", "wait_s": 0})
	if e := toolFailed(t, isErr, body); e["code"] != "invalid_request" || !strings.Contains(fmt.Sprint(e["detail"]), `no argument "plan" here`) {
		t.Errorf("deploy_app given a plan: %v", e)
	}
	if asked := f.DeployAsked(); len(asked) != 0 {
		t.Errorf("made: %d", len(asked))
	}
}
