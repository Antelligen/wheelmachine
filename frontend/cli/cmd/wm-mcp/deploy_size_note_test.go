package main

import (
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// get_deployment says the note naming a cheaper size, as the API says it of a deployment read alone (size_note) - its size never
// changed by it - and its description says so.
func TestGetDeploymentSaysTheNoteNamingACheaperSize(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.SizeNote = &api.DeploySizeNote{Size: "standard-2x-512mb", Currency: "USD", Month: 4.2, MonthNow: 36.5, MemoryMB: 90, CPUPercent: 1,
		Words: "It used at most 90 MB and 1% CPU in the last day: standard-2x-512mb would come to $4.20 if left on all month, not $36.50."}
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	if isErr, got := s.tool(2, "deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000,
		"size": "ultra-2x-4gb"}); isErr {
		t.Fatalf("deploy_app: %v", got)
	}
	isErr, got := s.tool(3, "get_deployment", map[string]any{"deployment": "shop"})
	note, _ := got["size_note"].(map[string]any)
	if isErr || note["size"] != "standard-2x-512mb" || note["month"] != 4.2 || note["month_now"] != 36.5 || note["memory_mb"] != 90.0 ||
		note["cpu_percent"] != 1.0 || note["words"] != f.Deploy.SizeNote.Words {
		t.Fatalf("get_deployment: %v", got)
	}
	if plan, _ := got["plan"].(map[string]any); plan["size"] != "ultra-2x-4gb" {
		t.Fatalf("its size moved: %v", got["plan"])
	}
	for _, tl := range tools() {
		if tl.Name == "get_deployment" && (!strings.Contains(tl.Description, "cheaper size") || !strings.Contains(tl.Description, "(size_note)") ||
			!strings.Contains(tl.Description, "never changed by itself")) {
			t.Fatalf("its description: %s", tl.Description)
		}
	}
}
