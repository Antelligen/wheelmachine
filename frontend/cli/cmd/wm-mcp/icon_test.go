package main

import (
	"fmt"
	"slices"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// The server names its icon at the API's address it calls: an app that lists a server beside its name shows it, where before
// it showed a picture of its own finding. An address that is not one names none.
func TestServerInfoNamesTheIconAtTheAPIsAddress(t *testing.T) {
	f := fakeapi.New(t)
	t.Setenv(api.EnvBaseURL, "https://api.example.test/")
	info := start(t, connectTo(f)).initialize("2025-11-25")["serverInfo"].(map[string]any)
	var got []string
	for _, ic := range info["icons"].([]any) {
		m := ic.(map[string]any)
		got = append(got, fmt.Sprint(m["src"], " ", m["mimeType"], " ", m["sizes"]))
	}
	want := []string{"https://api.example.test/icon-512.png image/png [512x512]", "https://api.example.test/icon-192.png image/png [192x192]",
		"https://api.example.test/favicon.svg image/svg+xml [any]"}
	if !slices.Equal(got, want) || info["name"] != "wheelmachine" || info["title"] != "Wheelmachine" {
		t.Fatalf("serverInfo %v", info)
	}
	t.Setenv(api.EnvBaseURL, "not an address")
	if info := start(t, connectTo(f)).initialize("2025-11-25")["serverInfo"].(map[string]any); info["icons"] != nil {
		t.Fatalf("icons at no address: %v", info["icons"])
	}
}
