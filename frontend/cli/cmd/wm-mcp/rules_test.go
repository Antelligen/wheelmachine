package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// get_rules answers each product's rules as the API gives them, as they are: a product the key does not reach is named with
// reached false and nothing more, and what a rule leaves out stays out - as the hosted server gives on the API's own answer.
func TestGetRulesAnswersTheAPIsRules(t *testing.T) {
	f := fakeapi.New(t)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	isErr, got := s.tool(2, "get_rules", map[string]any{})
	raw, err := json.Marshal(f.AgentRules)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if isErr || !reflect.DeepEqual(got, want) {
		t.Fatalf("get_rules %v, and the API answers %s", got, raw)
	}
	products, _ := got["products"].([]any)
	if first, _ := products[0].(map[string]any); len(first) != 2 || first["product"] != "deploy" || first["reached"] != false {
		t.Fatalf("a product not reached: %v", first)
	}
}
