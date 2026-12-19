package api

import (
	"encoding/json"
	"testing"
)

// An app is read as the API answers it: an AI app not in the machine says so, with its size, and an app from an API that
// does not say `added` - one from before the AI apps were added when they are wanted - is in the machine.
func TestAnAppIsReadAsAddedUnlessTheAPISaysItIsNot(t *testing.T) {
	var list []App
	raw := `[{"object":"app","name":"ollama","kind":"service","on":false,"added":false,"bytes":412000000},` +
		`{"object":"app","name":"codex","kind":"agent","on":true,"added":true},` +
		`{"object":"app","name":"desktop","kind":"web","on":true}]`
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Added || list[0].Bytes == nil || *list[0].Bytes != 412000000 || !list[1].Added || list[1].Bytes != nil ||
		!list[2].Added || list[2].On == nil || !*list[2].On {
		t.Fatalf("read: %+v", list)
	}
	out, err := json.Marshal(list[2])
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(out, &back); err != nil || back["added"] != true || back["name"] != "desktop" {
		t.Fatalf("written again: %s", out)
	}
}
