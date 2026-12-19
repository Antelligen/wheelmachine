package main

import (
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// Deploy's tools for each of its actions (tools_deploy_more.go), against the stand-in API: each by its own route, with what it
// sends; and what is asked wrongly told before anything is called.
func TestEachOfDeploysActionsIsDoneByItsTool(t *testing.T) {
	deployOpenHere(t)
	f := fakeapi.New(t)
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
	fails := func(name string, args map[string]any) map[string]any {
		t.Helper()
		n++
		isErr, got := s.tool(n, name, args)
		return toolFailed(t, isErr, got)
	}
	sent := func(method, path string) string {
		t.Helper()
		r, ok := f.Last(method, path)
		if !ok {
			t.Fatalf("nothing was sent to %s %s", method, path)
		}
		return strings.TrimSpace(string(r.Body))
	}
	made := call("deploy_app", map[string]any{"url": "https://github.com/acme/shop", "name": "shop", "start": "x", "port": 3000})
	id, project := made["id"].(string), made["deploy_project"].(string)

	// its project, by its name, its id and a deployment of it; one made alone and deleted by its name alone
	if list := call("list_deploy_projects", map[string]any{}); list["object"] != "list" || len(list["data"].([]any)) != 1 {
		t.Fatalf("list_deploy_projects %v", list)
	}
	for _, word := range []string{"shop", project, id} {
		if p := call("get_deploy_project", map[string]any{"deploy_project": word}); p["object"] != "deploy_project" || p["id"] != project {
			t.Fatalf("get_deploy_project %s: %v", word, p)
		}
	}
	if free := call("check_deploy_name", map[string]any{"name": "blank"}); free["free"] != true || free["address"] != "https://blank.run.wheelmachine.ai" {
		t.Fatalf("check_deploy_name %v", free)
	}
	if alone := call("create_deploy_project", map[string]any{"name": "blank", "region": "helsinki"}); alone["name"] != "blank" || alone["place"] != "helsinki" {
		t.Fatalf("create_deploy_project %v", alone)
	}
	if got := sent(http.MethodPost, "/v1/deploy/projects"); got != `{"name":"blank","place":"helsinki"}` {
		t.Fatalf("%s", got)
	}
	if taken := call("check_deploy_name", map[string]any{"name": "blank"}); taken["free"] != false {
		t.Fatalf("check_deploy_name %v", taken)
	}
	if e := fails("delete_deploy_project", map[string]any{"deploy_project": "blank", "confirm": "Blank"}); e["code"] != "invalid_request" {
		t.Fatalf("deleted by another name: %v", e)
	}
	if gone := call("delete_deploy_project", map[string]any{"deploy_project": "blank", "confirm": "blank"}); gone["deleted"] != true {
		t.Fatalf("delete_deploy_project %v", gone)
	}
	if e := fails("get_deploy_project", map[string]any{"deploy_project": "blank"}); e["code"] != "not_found" {
		t.Fatalf("still there: %v", e)
	}
	// its protection and pushes, and its alerts
	if p := call("change_deploy_project", map[string]any{"deploy_project": "shop", "per_minute": 1200, "protection": true}); p["protection"].(map[string]any)["per_minute"] != 1200.0 {
		t.Fatalf("change_deploy_project %v", p)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project); got != `{"protection":{"on":true,"per_minute":1200}}` {
		t.Fatalf("%s", got)
	}
	// (under attack alone: a visitor's browser checked before its apps)
	if p := call("change_deploy_project", map[string]any{"deploy_project": "shop", "under_attack": true}); p["protection"].(map[string]any)["under_attack"] != true {
		t.Fatalf("change_deploy_project %v", p)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project); got != `{"protection":{"under_attack":true}}` {
		t.Fatalf("%s", got)
	}
	if a := call("get_deploy_alerts", map[string]any{"deploy_project": "shop"}); a["object"] != "deploy_alerts" || a["alerts"].(map[string]any)["busy"] != true {
		t.Fatalf("get_deploy_alerts %v", a)
	}
	if a := call("set_deploy_alerts", map[string]any{"deploy_project": "shop", "alerts": map[string]any{"busy": false, "job_fails": true}}); a["alerts"].(map[string]any)["busy"] != false {
		t.Fatalf("set_deploy_alerts %v", a)
	}
	if got := sent(http.MethodPut, "/v1/deploy/projects/"+project+"/alerts"); got != `{"alerts":{"busy":false,"job_fails":true}}` {
		t.Fatalf("%s", got)
	}
	// a deployment changed at once, and a change kept for Deploy, let go of, kept again and deployed
	if d := call("change_deployment", map[string]any{"deployment": "shop", "build": "make", "keep_awake": true}); d["object"] != "deployment" || d["build"] != "make" {
		t.Fatalf("change_deployment %v", d)
	}
	if got := sent(http.MethodPatch, "/v1/deployments/"+id); got != `{"build":"make","keep_awake":true}` {
		t.Fatalf("%s", got)
	}
	if kept := call("change_deployment", map[string]any{"deployment": "shop", "start": "node app.js", "stage": true}); kept["object"] != "list" || len(kept["data"].([]any)) != 1 {
		t.Fatalf("change_deployment, kept: %v", kept)
	}
	if got := sent(http.MethodPatch, "/v1/deploy/projects/"+project+"/services/"+id); got != `{"start":"node app.js"}` {
		t.Fatalf("%s", got)
	}
	waiting := call("list_deploy_changes", map[string]any{"deploy_project": "shop"})
	if len(waiting["data"].([]any)) != 1 {
		t.Fatalf("list_deploy_changes %v", waiting)
	}
	change := waiting["data"].([]any)[0].(map[string]any)["id"].(string)
	if let := call("discard_deploy_change", map[string]any{"deploy_project": "shop", "change": change}); let["discarded"] != true || let["change"] != change {
		t.Fatalf("discard_deploy_change %v", let)
	}
	sent(http.MethodDelete, "/v1/deploy/projects/"+project+"/changes/"+change)
	call("change_deployment", map[string]any{"deployment": "shop", "port": 4000, "stage": true})
	if done := call("apply_deploy_changes", map[string]any{"deploy_project": "shop"}); done["object"] != "deploy_changes" || done["project"] != project {
		t.Fatalf("apply_deploy_changes %v", done)
	}
	sent(http.MethodPost, "/v1/deploy/projects/"+project+"/deploy")
	// its metrics, the deployment's and its project's
	if mx := call("deployment_metrics", map[string]any{"deployment": "shop", "range": "6h"}); mx["object"] != "deploy_metrics" || mx["range"] != "6h" {
		t.Fatalf("deployment_metrics %v", mx)
	}
	if mx := call("deployment_metrics", map[string]any{"deploy_project": "shop"}); mx["object"] != "deploy_metrics" {
		t.Fatalf("deployment_metrics of its project %v", mx)
	}
	sent(http.MethodGet, "/v1/deploy/projects/"+project+"/metrics")
	// Deploy's templates: found by what they are, one read whole, and a project made from one; the tool that only listed them is gone
	all := call("search_templates", map[string]any{})
	if all["object"] != "list" || len(all["data"].([]any)) != 4 {
		t.Fatalf("search_templates %v", all)
	}
	if first := all["data"].([]any)[0].(map[string]any); first["id"] != "nextjs" || first["name"] != "Next.js" || first["available"] != true ||
		first["files"] != nil || first["start"] != nil {
		t.Fatalf("search_templates says what each is, and describe_template the rest: %v", first)
	}
	if later := all["data"].([]any)[3].(map[string]any); later["id"] != "mysql" || later["available"] != false || later["opens_later"] == nil {
		t.Fatalf("search_templates %v", later)
	}
	found := call("search_templates", map[string]any{"query": "GO"})
	if data := found["data"].([]any); len(data) != 2 || data[0].(map[string]any)["id"] != "go" || data[1].(map[string]any)["id"] != "next-go-api" {
		t.Fatalf("search_templates go: %v", found)
	}
	if none := call("search_templates", map[string]any{"query": "cobol"}); len(none["data"].([]any)) != 0 {
		t.Fatalf("search_templates cobol: %v", none)
	}
	if one := call("describe_template", map[string]any{"template": "next-go-api"}); one["object"] != "deploy_template" || one["id"] != "next-go-api" ||
		len(one["services"].([]any)) != 2 || one["services"].([]any)[0].(map[string]any)["start"] != "npm start" {
		t.Fatalf("describe_template %v", one)
	}
	if e := fails("describe_template", map[string]any{"template": "cobol"}); e["code"] != "not_found" || !strings.Contains(e["detail"].(string), "search_templates") {
		t.Fatalf("describe_template cobol: %v", e)
	}
	if p := call("deploy_template", map[string]any{"template": "next-go-api", "name": "stack"}); p["object"] != "deploy_project" || p["name"] != "stack" {
		t.Fatalf("deploy_template %v", p)
	}
	if got := sent(http.MethodPost, "/v1/deploy/projects"); got != `{"name":"stack","template":"next-go-api"}` {
		t.Fatalf("%s", got)
	}
	if e := fails("deploy_template", map[string]any{"template": "mysql", "name": "db"}); e["code"] != "invalid_request" {
		t.Fatalf("deploy_template of one that opens later: %v", e)
	}
	if got := s.request(900, "tools/call", map[string]any{"name": "list_deploy_templates", "arguments": map[string]any{}}); got["error"] == nil ||
		got["error"].(map[string]any)["message"] != "Unknown tool: list_deploy_templates" {
		t.Fatalf("the tool that only listed them is gone: %v", got)
	}
	// what code needs and where it comes from, what was done, and what an agent may do
	if guess := call("detect_app", map[string]any{"url": "https://github.com/acme/shop", "branch": "main"}); guess["object"] != "deploy_guess" {
		t.Fatalf("detect_app %v", guess)
	}
	if got := sent(http.MethodPost, "/v1/deployments/detect"); got != `{"source":{"url":"https://github.com/acme/shop"},"branch":"main"}` {
		t.Fatalf("%s", got)
	}
	if repos := call("list_deploy_repositories", map[string]any{}); repos["object"] != "list" {
		t.Fatalf("list_deploy_repositories %v", repos)
	}
	if branches := call("list_deploy_branches", map[string]any{"url": "https://github.com/acme/shop"}); branches["object"] != "list" {
		t.Fatalf("list_deploy_branches %v", branches)
	}
	if seen := call("deploy_activity", map[string]any{"deploy_project": "shop"}); seen["object"] != "list" || len(seen["data"].([]any)) == 0 {
		t.Fatalf("deploy_activity %v", seen)
	}
	if rules := call("get_deploy_rules", map[string]any{}); rules["object"] != "deploy_rules" {
		t.Fatalf("get_deploy_rules %v", rules)
	}
	// what is asked wrongly, told before anything is called
	before := len(f.Requests())
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"get_deploy_project", map[string]any{}},
		{"create_deploy_project", map[string]any{"name": "Not A Name"}},
		{"create_deploy_project", map[string]any{"name": "blank", "template": "nextjs"}},
		{"deploy_template", map[string]any{"name": "site"}},
		{"deploy_template", map[string]any{"template": "nextjs"}},
		{"deploy_template", map[string]any{"template": "nextjs", "name": "Not A Name"}},
		{"describe_template", map[string]any{}},
		{"search_templates", map[string]any{"query": " "}},
		{"change_deploy_project", map[string]any{"deploy_project": "shop"}},
		{"change_deploy_project", map[string]any{"deploy_project": "shop", "per_minute": 150}},
		{"delete_deploy_project", map[string]any{"deploy_project": "shop"}},
		{"set_deploy_alerts", map[string]any{"deploy_project": "shop"}},
		{"set_deploy_alerts", map[string]any{"deploy_project": "shop", "alerts": map[string]any{"loud": true}}},
		{"change_deployment", map[string]any{"deployment": "shop"}},
		{"change_deployment", map[string]any{"deployment": "shop", "auto_roll": true, "stage": true}},
		{"change_deployment", map[string]any{"deployment": "shop", "port": 70000}},
		{"discard_deploy_change", map[string]any{"deploy_project": "shop"}},
		{"deployment_metrics", map[string]any{}},
		{"deployment_metrics", map[string]any{"deployment": "shop", "range": "2h"}},
		{"detect_app", map[string]any{}},
		{"detect_app", map[string]any{"url": "https://github.com/acme/shop", "repo": "acme/shop"}},
		{"list_deploy_branches", map[string]any{}},
		{"check_deploy_name", map[string]any{}},
		{"deploy_activity", map[string]any{"who": "robots"}},
	} {
		if e := fails(c.tool, c.args); e["code"] != "invalid_request" {
			t.Errorf("%s %v: %v", c.tool, c.args, e)
		}
	}
	if after := len(f.Requests()); after != before {
		t.Fatalf("%d calls made for what was asked wrongly", after-before)
	}
}
