package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// An agent's change_deployment sets a deployment's watch paths: sent in place of those it has, and answered with it; an empty
// list takes them off; with stage they wait for Deploy as any setting does; more than the API keeps is told before anything is
// asked, and what the API refuses is said in its words.
func TestChangeDeploymentSetsWhatAPushMustChange(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
	f.Deploy.Repos = []api.DeployRepo{{Connection: "code_a", Provider: "github", Repo: "acme/shop"}}
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	n := 1
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		n++
		isErr, got := s.tool(n, name, args)
		if isErr {
			t.Fatalf("%s %v: %v", name, args, got)
		}
		return got
	}
	sent := func(method, path string) string {
		t.Helper()
		r, ok := f.Last(method, path)
		if !ok {
			t.Fatalf("nothing was sent to %s %s", method, path)
		}
		return strings.TrimSpace(string(r.Body))
	}
	watchOf := func(d map[string]any) []string {
		t.Helper()
		list, ok := d["watch"].([]any)
		if !ok {
			t.Fatalf("no watch: %v", d)
		}
		out := []string{}
		for _, x := range list {
			out = append(out, x.(string))
		}
		return out
	}
	made := call("deploy_app", map[string]any{"repo": "acme/shop", "name": "shop", "start": "x", "port": 3000, "wait_s": 0})
	id, project := made["id"].(string), made["deploy_project"].(string)
	if w := watchOf(made); len(w) != 0 {
		t.Fatalf("%q", w)
	}
	if d := call("change_deployment", map[string]any{"deployment": "shop", "watch": []string{"api/**", "!**/*.md"}}); !slices.Equal(watchOf(d), []string{"api/**", "!**/*.md"}) {
		t.Fatalf("%v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"watch":["api/**","!**/*.md"]}` {
		t.Fatalf("%s", got)
	}
	// taken off: every push deploys it again
	if d := call("change_deployment", map[string]any{"deployment": "shop", "watch": []string{}}); len(watchOf(d)) != 0 {
		t.Fatalf("%v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"watch":[]}` {
		t.Fatalf("%s", got)
	}
	// with stage, it waits for Deploy
	if kept := call("change_deployment", map[string]any{"deployment": "shop", "watch": []string{"web/**"}, "stage": true}); kept["object"] != "list" ||
		len(kept["data"].([]any)) != 1 || kept["data"].([]any)[0].(map[string]any)["field"] != "watch" {
		t.Fatalf("%v", kept)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"watch":["web/**"]}` {
		t.Fatalf("%s", got)
	}
	// more than 20, told before anything is asked
	before := len(f.Requests())
	many := slices.Repeat([]string{"api/**"}, 21)
	n++
	isErr, got := s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "watch": many})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" {
		t.Fatalf("%v", e)
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d calls made for what was asked wrongly", after-before)
	}
	// and the API's refusal, in its words
	n++
	isErr, got = s.tool(n, "change_deployment", map[string]any{"deployment": "shop", "watch": []string{"!"}})
	if e := toolFailed(t, isErr, got); e["code"] != "invalid_request" || e["detail"] != "! alone leaves out nothing: say what it leaves out, such as !**/*.md" {
		t.Fatalf("%v", e)
	}
}
