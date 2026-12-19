package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments push-image pushes a deployment's live version to a registry as an image and waits until it is pushed, saying what
// the registry keeps it as and the name that pulls that very image; with --no-wait it answers once it is begun, and with no <to> it
// says how the newest push stands. wm deploy push-image is the same. One that fails says why and ends 1; what is asked wrongly is
// told before anything is sent. The help lists it.
func TestAVersionIsPushedAsAnImage(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	id := strings.TrimSpace(h.wm("", "deployments", "get", "shop", "-q").must(t, 0).stdout)
	r := h.wm("", "deployments", "push-image", "shop", "ghcr.io/acme/shop:1", "--username", "acme", "--password-secret", "GHCR_TOKEN").must(t, 0)
	if !strings.Contains(r.stderr, "Pushing shop as ghcr.io/acme/shop:1") || !strings.Contains(r.stdout, "pushed") ||
		!regexp.MustCompile(`Image:\s+ghcr\.io/acme/shop@sha256:[0-9a-f]{64}\n`).MatchString(r.stdout) || !strings.Contains(r.stdout, "node:22-trixie-slim") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
	if seen, ok := h.api.Last(http.MethodPost, "/v1/deployments/"+id+"/image"); !ok ||
		string(seen.Body) != `{"to":"ghcr.io/acme/shop:1","username":"acme","password_secret":"GHCR_TOKEN"}` {
		t.Fatalf("%v %s", ok, seen.Body)
	}
	// not waited for: begun; another while it goes, refused in the API's words; and with no <to>, as it ended
	r = h.wm("", "deploy", "push-image", "shop", "acme/shop:2", "--no-wait", "--json").must(t, 0)
	var begun api.DeployImage
	if err := json.Unmarshal([]byte(r.stdout), &begun); err != nil || begun.State != api.ImagePushing || begun.To != "docker.io/acme/shop:2" ||
		begun.EndedAt != nil {
		t.Fatalf("%v %s", err, r.stdout)
	}
	if r := h.wm("", "deployments", "push-image", "shop", "acme/shop:3").must(t, 1); !strings.Contains(r.stderr, "a push of it is under way") {
		t.Fatalf("%s", r.stderr)
	}
	if r := h.wm("", "deployments", "push-image", "shop").must(t, 0); !strings.Contains(r.stdout, begun.ID) || !strings.Contains(r.stdout, "pushed") {
		t.Fatalf("%s", r.stdout)
	}
	// one that fails says why, and ends 1
	h.api.Deploy.PushFails = "The registry refused the name and token it was given. Check them, then push again."
	if r := h.wm("", "deployments", "push-image", "shop", "ghcr.io/acme/shop:4").must(t, 1); !strings.Contains(r.stdout, h.api.Deploy.PushFails) ||
		strings.Contains(r.stdout, "sha256:") {
		t.Fatalf("%s", r.stdout)
	}
	// what is asked wrongly is told before anything is sent
	sent := len(h.api.DeployPushes())
	for _, args := range [][]string{
		{"deployments", "push-image"},
		{"deployments", "push-image", "shop", "ghcr.io/acme/shop:1", "--username", "acme"},
		{"deployments", "push-image", "shop", "ghcr.io/acme/shop:1", "--password-secret", "GHCR_TOKEN"},
		{"deployments", "push-image", "shop", "ghcr.io/acme/shop:1", "--username", "acme", "--password-secret", "ghp_a-token-not-a-name"},
		{"deployments", "push-image", "shop", "--run", "dpr_1"},
		{"deployments", "push-image", "shop", "ghcr.io/acme/shop:1", "more"},
	} {
		h.wm("", args...).must(t, 2)
	}
	if len(h.api.DeployPushes()) != sent || sent != 3 {
		t.Fatalf("pushed %d, then %d", sent, len(h.api.DeployPushes()))
	}
	if r := h.wm("", "deployments", "-h").must(t, 0); !strings.Contains(r.stdout, "push-image <deployment> <to>") {
		t.Fatalf("%s", r.stdout)
	}
	// (its help is wrapped to the terminal's width: read as one line)
	if r := h.wm("", "deployments", "push-image", "-h").must(t, 0); !strings.Contains(strings.Join(strings.Fields(r.stdout+r.stderr), " "),
		"docker run -p 3000:3000 -e PORT=3000 ghcr.io/acme/web:1") {
		t.Fatalf("%s %s", r.stdout, r.stderr)
	}
}
