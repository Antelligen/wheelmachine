package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy --reach for one run from an image: an image, or code built from its Dockerfile, reaches everything for now - narrowed,
// it is refused before anything is asked, in the API's words; at everything, it is deployed as before. Code read with a --reach of
// less than everything is read as code: detect is asked with what it is to reach, and what it reads is deployed.
func TestAnImageReachesEverythingForNow(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	const words = "A service run from an image reaches everything for now: what it can reach can be narrowed for code."
	for _, args := range [][]string{
		{"deploy", "--image", "ghcr.io/acme/web:1.4", "--reach", "nothing"},
		{"deploy", "--image", "ghcr.io/acme/web:1.4", "--reach", "api.example.com"},
		{"deploy", "--image", "ghcr.io/acme/web:1.4", "--into", "shop", "--kind", "worker", "--reach", "nothing"},
		{"deploy", "https://github.com/acme/tool", "--dockerfile", "Dockerfile", "--reach", "nothing"},
		{"deploy", "https://github.com/acme/tool", "--dockerfile", "", "--reach", "api.example.com"},
	} {
		if r := h.wm("", args...).must(t, 2); !strings.Contains(r.stderr, words) {
			t.Fatalf("%v: %s", args, r.stderr)
		}
	}
	if asked := h.api.DeployAsked(); len(asked) != 0 {
		t.Fatalf("refused, yet asked: %+v", asked)
	}
	h.wm("", "deploy", "--image", "ghcr.io/acme/web:1.4", "--reach", "everything").must(t, 0)
	if a := h.api.DeployAsked(); len(a) != 1 || a[0].Reach == nil || a[0].Reach.To != api.DeployReachEverything {
		t.Fatalf("%+v", a)
	}
	// code whose only build file is a Dockerfile, to reach less: read as code - detect asked with what it is to reach
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Start: "node server.js", Port: 5000,
		Note: api.Ptr("A Dockerfile is run only for a service that reaches everything: say how the app builds and starts without it.")}
	r := h.wm("", "deploy", "https://github.com/acme/tool", "--reach", "nothing").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/detect"); !ok || !strings.Contains(string(seen.Body), `"reach":{"to":"nothing"}`) {
		t.Fatalf("detect: %v %s", ok, seen.Body)
	}
	if a := h.api.DeployAsked(); len(a) != 2 || a[1].Dockerfile != "" || a[1].Start != "node server.js" || a[1].Port != 5000 || a[1].Reach == nil ||
		a[1].Reach.To != api.DeployReachNothing {
		t.Fatalf("%+v", a)
	}
	if !strings.Contains(r.stdout+r.stderr, "A Dockerfile is run only for a service that reaches everything") {
		t.Fatalf("%s%s", r.stdout, r.stderr)
	}
	// (at everything, detect is asked as before)
	h.api.Deploy.Guess = api.DeployGuess{Object: "deploy_guess", Runtime: "docker", Dockerfile: api.Ptr("Dockerfile")}
	h.wm("", "deploy", "https://github.com/acme/tool", "--name", "tool-all").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/detect"); !ok || strings.Contains(string(seen.Body), `"reach"`) {
		t.Fatalf("detect: %v %s", ok, seen.Body)
	}
}
