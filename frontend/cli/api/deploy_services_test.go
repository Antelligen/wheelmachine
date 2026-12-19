package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// A service is added to a project with what it is asked with alone, once however often the call is tried again: one of a
// folder of a repository waits for Deploy, with its folder, no run and a change of kind add; a name the project has
// already is refused in the API's words; a call an agent's rules hold is a *WaitingForApproval; and an id that cannot be a
// project's is refused before anything is asked.
func TestAServiceIsAddedToAProjectAndWaitsForDeploy(t *testing.T) {
	var mu sync.Mutex
	var asked, bodies, keys []string
	held := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked, bodies, keys = append(asked, r.Method+" "+r.URL.Path), append(bodies, string(raw)), append(keys, r.Header.Get("Idempotency-Key"))
		hold := held
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/deploy/projects/dpj_1/services":
			if hold {
				w.Header().Set("Location", "/v1/requests/rq_1")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, heldAnswer)
				return
			}
			if string(raw) == `{"name":"web","start":"npm start","port":3000}` {
				writeProblem(w, 409, CodeConflict, "This project has a service called web already: give it another name.", "")
				return
			}
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"object":"deployment","id":"dep_2","name":"api","project":"prj_1","deploy_project":"dpj_1","environment":"den_1",` +
				`"kind":"production","source":{"kind":"repo","provider":"github","connection":"code_1","repo":"acme/shop"},"template":null,` +
				`"root":"apps/api","branch":null,"port":8080,"secrets":[],"url":null,"state":"waiting_for_deploy","run":null,` +
				`"created_at":"2026-11-20T09:00:00Z","updated_at":"2026-11-20T09:00:00Z"}`))
		case "GET /v1/deploy/projects/dpj_1/changes":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_change","id":"chg_1","project":"dpj_1","environment":"den_1",` +
				`"service":"dep_2","kind":"add","field":null,"before":null,"after":null,"words":"api is added","state":"waiting","run":null,` +
				`"failure":null,"replaced":null,"by":{"kind":"person","id":"acc_1","name":"Ana","handle":"ana","logo":null},` +
				`"created_at":"2026-11-20T09:00:00Z"}],"next":null}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	d, err := c.AddDeployService(ctx, "dpj_1", DeployServiceCreate{Name: "api", Kind: "app",
		Source: DeploySourceCreate{Connection: "code_1", Repo: "acme/shop"}, Root: "apps/api", Build: "go build -o app .", Start: "./app", Port: 8080})
	if err != nil || d.ID != "dep_2" || d.State != DeployWaitingForDeploy || d.Run != nil || d.Root == nil || *d.Root != "apps/api" ||
		d.DeployProject == nil || *d.DeployProject != "dpj_1" || d.Template != nil || d.URL != nil {
		t.Fatalf("added: %+v %v", d, err)
	}
	changes, err := c.ListDeployChanges(ctx, "dpj_1", "")
	if err != nil || len(changes) != 1 || changes[0].Kind != "add" || changes[0].Field != nil || changes[0].Before != nil ||
		changes[0].After != nil || changes[0].Words != "api is added" || changes[0].Service != "dep_2" {
		t.Fatalf("its change: %+v %v", changes, err)
	}
	_, err = c.AddDeployService(ctx, "dpj_1", DeployServiceCreate{Name: "web", Start: "npm start", Port: 3000})
	var e *Error
	if !errors.As(err, &e) || e.Status != 409 || e.Code != CodeConflict || e.Detail != "This project has a service called web already: give it another name." {
		t.Fatalf("a name taken: %v", err)
	}
	if _, err := c.AddDeployService(ctx, "dpj_2", DeployServiceCreate{Start: "x", Port: 1}); !IsCode(err, CodeNotFound) || StatusOf(err) != 404 {
		t.Fatalf("a project there is not: %v", err)
	}
	mu.Lock()
	held = true
	mu.Unlock()
	var w *WaitingForApproval
	if _, err := c.AddDeployService(ctx, "dpj_1", DeployServiceCreate{Name: "worker", Start: "x", Port: 1}); !errors.As(err, &w) || w.Request.ID != "rq_1" {
		t.Fatalf("held: %v", err)
	}
	mu.Lock()
	n := len(asked)
	mu.Unlock()
	for _, bad := range []string{"", "a/b", ".."} {
		if _, err := c.AddDeployService(ctx, bad, DeployServiceCreate{Start: "x", Port: 1}); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != n || n != 5 || asked[0] != "POST /v1/deploy/projects/dpj_1/services" || asked[1] != "GET /v1/deploy/projects/dpj_1/changes" ||
		bodies[0] != `{"name":"api","kind":"app","source":{"connection":"code_1","repo":"acme/shop"},"root":"apps/api","build":"go build -o app .","start":"./app","port":8080}` ||
		keys[0] == "" || keys[1] != "" || keys[2] == "" || keys[2] == keys[0] {
		t.Fatalf("asked %v %q %q", asked, bodies, keys)
	}
}

// A template of several services lists each of them and has nothing of its own to build, start or name; a project is made
// from it by its id; and a variable whose plain value names another service says what it names and, resolved, what it
// comes to - nothing for one that names none, and nil where what it names cannot be resolved now.
func TestAProjectIsMadeFromATemplateOfSeveralAndAValueNamesAnotherService(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/deploy/templates":
			_, _ = w.Write([]byte(`{"object":"list","data":[` +
				`{"object":"deploy_template","id":"next-go-api","name":"Next.js + Go API","category":"Full stack","kinds":["web","api"],` +
				`"marks":["next","go"],"available":true,"opens_later":null,"framework":null,"runtime":null,"build":null,"start":null,` +
				`"port":null,"default_name":null,"files":[],"services":[` +
				`{"name":"web","framework":"next","runtime":"node","build":"npm install && npm run build","start":"npm start","port":3000,` +
				`"files":["app/page.js","package.json"],"variables":{"API_URL":"${{api.ADDRESS}}"}},` +
				`{"name":"api","framework":"go","runtime":"go","build":"go build -o app .","start":"./app","port":8080,` +
				`"files":["go.mod","main.go"],"variables":{"WEB_ORIGIN":"${{web.ADDRESS}}"}}]},` +
				`{"object":"deploy_template","id":"go","name":"Go","category":"Backend","kinds":["api"],"marks":["go"],"available":true,` +
				`"opens_later":null,"framework":"go","runtime":"go","build":"go build -o app .","start":"./app","port":8080,` +
				`"default_name":"go-app","files":["go.mod","main.go"],"services":[]}],"next":null}`))
		case "POST /v1/deploy/projects":
			mu.Lock()
			bodies = append(bodies, string(raw))
			mu.Unlock()
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"object":"deploy_project","id":"dpj_1","name":"stack","project":"prj_1","place":null,"state":"building",` +
				`"url":null,"address":"https://stack.run.wheelmachine.ai","last_deploy":null,"month_usd":0,"created_at":"2026-11-20T09:00:00Z",` +
				`"services":[{"object":"deployment","id":"dep_1","name":"web","template":"next-go-api/web","state":"building"},` +
				`{"object":"deployment","id":"dep_2","name":"api","template":"next-go-api/api","state":"building"}]}`))
		case "GET /v1/deploy/projects/dpj_1/vars":
			_, _ = w.Write([]byte(`{"object":"list","data":[` +
				`{"object":"deploy_var","name":"API_URL","environment":"den_1","value":"${{api.ADDRESS}}/v1","secret":false,"from_secrets":false,` +
				`"set_by":null,"used_by":["dep_1"],"references":["api.ADDRESS"],"resolved":"https://api-stack.run.wheelmachine.ai/v1",` +
				`"change":null,"changed_at":null,"changed_by":null},` +
				`{"object":"deploy_var","name":"KEY_URL","environment":"den_1","value":"${{api.KEY}}","secret":false,"from_secrets":false,` +
				`"set_by":null,"used_by":["dep_1"],"references":["api.KEY"],"resolved":null,"change":null,"changed_at":null,"changed_by":null},` +
				`{"object":"deploy_var","name":"LOG_LEVEL","environment":"den_1","value":"info","secret":false,"from_secrets":false,` +
				`"set_by":null,"used_by":["dep_2"],"references":[],"resolved":null,"change":null,"changed_at":null,"changed_by":null}],"next":null}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such route", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	list, err := c.DeployTemplates(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	stack, one := list[0], list[1]
	if len(stack.Services) != 2 || stack.Build != nil || stack.Start != nil || stack.Port != nil || stack.DefaultName != nil || len(stack.Files) != 0 {
		t.Fatalf("several: %+v", stack)
	}
	web, api := stack.Services[0], stack.Services[1]
	if web.Name != "web" || web.Framework == nil || *web.Framework != "next" || web.Runtime == nil || *web.Runtime != "node" ||
		web.Build != "npm install && npm run build" || web.Start != "npm start" || web.Port != 3000 || len(web.Files) != 2 ||
		web.Variables["API_URL"] != "${{api.ADDRESS}}" || api.Name != "api" || api.Port != 8080 || api.Variables["WEB_ORIGIN"] != "${{web.ADDRESS}}" {
		t.Fatalf("its services: %+v %+v", web, api)
	}
	if len(one.Services) != 0 || one.DefaultName == nil || *one.DefaultName != "go-app" {
		t.Fatalf("one of one: %+v", one)
	}
	p, err := c.CreateDeployProject(ctx, DeployProjectCreate{Name: "stack", Template: "next-go-api"})
	if err != nil || p.ID != "dpj_1" || len(p.Services) != 2 || p.Services[0].Template == nil || *p.Services[0].Template != "next-go-api/web" ||
		p.Services[1].Name != "api" || p.Services[1].State != DeployBuilding {
		t.Fatalf("made: %+v %v", p, err)
	}
	vars, err := c.ListDeployVars(ctx, "dpj_1", "")
	if err != nil || len(vars) != 3 {
		t.Fatalf("%+v %v", vars, err)
	}
	if v := vars[0]; !slices.Equal(v.References, []string{"api.ADDRESS"}) || v.Resolved == nil || *v.Resolved != "https://api-stack.run.wheelmachine.ai/v1" ||
		v.Value == nil || *v.Value != "${{api.ADDRESS}}/v1" {
		t.Fatalf("resolved: %+v", v)
	}
	if v := vars[1]; !slices.Equal(v.References, []string{"api.KEY"}) || v.Resolved != nil {
		t.Fatalf("not resolved now: %+v", v)
	}
	if v := vars[2]; v.References == nil || len(v.References) != 0 || v.Resolved != nil {
		t.Fatalf("names none: %+v", v)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || bodies[0] != `{"name":"stack","template":"next-go-api"}` {
		t.Fatalf("sent %q", bodies)
	}
}
