package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// The file tools.json holds what this server tells a client in its own words: initialize's instructions, and the
// tools as tools/list gives them - each one's name, title, description, input schema and annotations. Wheelmachine's
// hosted MCP server serves a copy of it, so that the two offer the same tools in the same words, and says of Deploy what
// it holds for that server alone (hostedDeployInstructions: it sends no folder); a tool changed here without the file
// fails this test.
const toolsFile = "tools.json"

// Set to write tools.json anew from the tools as they are now: WM_MCP_TOOLS_WRITE=1 go test ./cmd/wm-mcp
const toolsWriteEnv = "WM_MCP_TOOLS_WRITE"

// toolsJSON is the file as the tools are now: indented, its characters as they are, as the server writes them.
func toolsJSON(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Instructions             string `json:"instructions"`
		DeployInstructions       string `json:"deploy_instructions"`
		HostedDeployInstructions string `json:"hosted_deploy_instructions"`
		Tools                    []tool `json:"tools"`
	}{instructions, deployInstructions, hostedDeployInstructions, tools()}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestToolsJSONIsWhatTheServerOffers(t *testing.T) {
	want := toolsJSON(t)
	if os.Getenv(toolsWriteEnv) == "1" {
		if err := os.WriteFile(toolsFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(toolsFile)
	if err != nil {
		t.Fatalf("%v: write it with %s=1 go test ./cmd/wm-mcp", err, toolsWriteEnv)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is not what the server offers: write it anew with %s=1 go test ./cmd/wm-mcp, and give the hosted server the same copy",
			toolsFile, toolsWriteEnv)
	}
	// and it is what initialize and tools/list answer
	var file struct {
		Instructions       string `json:"instructions"`
		DeployInstructions string `json:"deploy_instructions"`
		Tools              []any  `json:"tools"`
	}
	if err := json.Unmarshal(got, &file); err != nil {
		t.Fatal(err)
	}
	told := file.Instructions
	if deployListed {
		// (Deploy's follow once its tools are listed, as the hosted server says them while Deploy is on)
		told += " " + file.DeployInstructions
	}
	s := start(t, connectTo(fakeapi.New(t)))
	if said := s.initialize("2025-11-25")["instructions"]; said != told {
		t.Fatalf("initialize says %q", said)
	}
	// (those of Deploy's it holds are for the hosted server until Deploy opens: deploy_test.go)
	if listed := ok(t, s.request(2, "tools/list", nil))["tools"]; !reflect.DeepEqual(listed, offeredOf(withoutHeldOut(file.Tools))) {
		t.Fatalf("tools/list answers other tools than %s", toolsFile)
	}
}

// The file's tools this server offers, in the file's order: all of them, or with Deploy's held, those before and after them - CI's
// come after Deploy's in the file, and are offered either way (tools_ci.go).
func offeredOf(all []any) []any {
	names := map[string]bool{}
	for _, t := range offered() {
		names[t.Name] = true
	}
	out := []any{}
	for _, t := range all {
		if m, ok := t.(map[string]any); ok && names[m["name"].(string)] {
			out = append(out, t)
		}
	}
	return out
}

// The file's tools without those wm-mcp holds out (heldOut): the others, in the file's order.
func withoutHeldOut(all []any) []any {
	out := []any{}
	for _, t := range all {
		if m, ok := t.(map[string]any); ok && heldOut[m["name"].(string)] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Whatever key it runs with, wm-mcp lists the sandbox tools, the lifecycle tools and Code Mode, and none that reaches inside a machine
// of a person's beyond a sandbox, nor starts, stops, forks or backs one up.
func TestWmMcpListsNoReachIntoMachines(t *testing.T) {
	names := map[string]bool{}
	for _, tl := range offered() {
		names[tl.Name] = true
	}
	for _, want := range []string{"list_machines", "get_machine", "create_machine", "pause_machine", "delete_machine", "create_sandbox", "apply_sandbox", "run_code", "whoami"} {
		if !names[want] {
			t.Errorf("%s is not listed", want)
		}
	}
	for name := range heldOut {
		if names[name] {
			t.Errorf("%s is listed", name)
		}
	}
}

// For a test of what a tool does against the stand-in API: the tools wm-mcp holds out are listed and callable for it.
func holdNothingOut(t *testing.T) {
	t.Helper()
	was := heldOut
	heldOut = map[string]bool{}
	t.Cleanup(func() { heldOut = was })
}
