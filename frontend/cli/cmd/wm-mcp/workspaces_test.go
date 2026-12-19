package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// list_workspaces: a key of a person's own account lists that account, which the key works in, and each organisation the person
// is in, with their role there; a key made in an organisation lists that one alone, says why, and never asks for the others,
// which are the person's alone; and it takes nothing.
func TestListWorkspacesGivesTheAccountAndItsPersonsOrganisations(t *testing.T) {
	f := fakeapi.New(t)
	f.Orgs = []api.Org{{ID: "acc_00000000000000000000000077", Object: "org", Name: "Acme", Role: api.RoleAdmin, People: 3}}
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "list_workspaces", map[string]any{})
	data, _ := got["data"].([]any)
	if isErr || got["object"] != "list" || len(data) != 2 {
		t.Fatalf("%v", got)
	}
	own, org := data[0].(map[string]any), data[1].(map[string]any)
	if own["id"] != "acc_test" || own["kind"] != "person" || own["role"] != api.RoleOwner || own["key_works_here"] != true {
		t.Fatalf("the account: %v", own)
	}
	if org["id"] != "acc_00000000000000000000000077" || org["kind"] != "org" || org["name"] != "Acme" || org["role"] != api.RoleAdmin ||
		org["people"] != 3.0 || org["key_works_here"] != false {
		t.Fatalf("the organisation: %v", org)
	}
	if _, has := got["note"]; has {
		t.Fatalf("a key of the person's own account lists every one: %v", got)
	}

	// a key made in an organisation: that one alone
	f.Org = &fakeapi.Org{ID: "acc_00000000000000000000000077", Name: "Acme", Role: api.RoleMember, Teams: []string{f.Project()}}
	before := len(f.Requests())
	isErr, got = s.tool(3, "list_workspaces", map[string]any{})
	data, _ = got["data"].([]any)
	if isErr || len(data) != 1 || data[0].(map[string]any)["id"] != "acc_00000000000000000000000077" || data[0].(map[string]any)["kind"] != "org" ||
		data[0].(map[string]any)["role"] != api.RoleMember || data[0].(map[string]any)["key_works_here"] != true ||
		!strings.Contains(got["note"].(string), "made in an organisation") {
		t.Fatalf("%v", got)
	}
	for _, r := range f.Requests()[before:] {
		if r.Method == http.MethodGet && r.Path == "/v1/orgs" {
			t.Fatal("an organisation's key asked for the person's other organisations")
		}
	}
	isErr, got = s.tool(4, "list_workspaces", map[string]any{"org": "acme"})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
		t.Fatalf("%v", e)
	}
}
