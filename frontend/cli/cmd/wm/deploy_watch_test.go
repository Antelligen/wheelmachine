package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deployments set --watch: a deployment's watch paths - one pattern each time the flag is given, a comma a pattern's own -
// sent in place of those it has; --watch "" takes them off, and every push deploys it again; get says them while it has some;
// with --stage they wait for wm deployments apply as any setting does; what the API refuses is said in its words; and the flag
// is in the command's help.
func TestDeploymentsSetWatch(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.api.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Provider: "github", Repo: "acme/shop"}}
	h.wm("", "deploy", "acme/shop", "--name", "shop").must(t, 0)
	// none, as every deployment has until its person sets some: nothing said
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); strings.Contains(r.stdout, "Watch paths") {
		t.Fatalf("%s", r.stdout)
	}
	var d api.Deployment
	r := h.wm("", "deployments", "set", "shop", "--watch", "api/**", "--watch", "/shared/{a,b}/**", "--watch", "!**/*.md", "--json").must(t, 0)
	if json.Unmarshal([]byte(r.stdout), &d) != nil || !slices.Equal(d.Watch, []string{"api/**", "/shared/{a,b}/**", "!**/*.md"}) {
		t.Fatalf("%s", r.stdout)
	}
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"watch":["api/**","/shared/{a,b}/**","!**/*.md"]}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); !strings.Contains(r.stdout, "api/**, /shared/{a,b}/**, !**/*.md") {
		t.Fatalf("%s", r.stdout)
	}
	// taken off: an empty list sent, and nothing said again
	h.wm("", "deployments", "set", "shop", "--watch", "").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deployments/"+d.ID); !ok || strings.TrimSpace(string(seen.Body)) != `{"watch":[]}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	if r := h.wm("", "deployments", "get", "shop").must(t, 0); strings.Contains(r.stdout, "Watch paths") {
		t.Fatalf("%s", r.stdout)
	}
	// with --stage, it waits as any setting does
	h.wm("", "deployments", "set", "shop", "--stage", "--watch", "web/**").must(t, 0)
	if seen, ok := h.api.Last(http.MethodPatch, "/v1/deploy/projects/"+text(d.DeployProject)+"/services/"+d.ID); !ok ||
		strings.TrimSpace(string(seen.Body)) != `{"watch":["web/**"]}` {
		t.Fatalf("%v %q", ok, seen.Body)
	}
	// what the API refuses, in its words
	if r := h.wm("", "deployments", "set", "shop", "--watch", "!").must(t, 1); !strings.Contains(r.stderr, "! alone leaves out nothing") {
		t.Fatalf("%s", r.stderr)
	}
	// and the flag in the help, with how to take them off
	help := h.wm("", "deployments", "set", "-h").must(t, 0)
	if said := help.stdout + help.stderr; !strings.Contains(said, "--watch pattern") || !strings.Contains(said, `"" for every push`) ||
		!strings.Contains(said, "--upload-limit and --watch") {
		t.Fatalf("%s", said)
	}
}
