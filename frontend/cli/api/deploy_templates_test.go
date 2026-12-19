package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// The templates are read, those that open later with why and nothing to deploy; a deployment made from one sends its id and
// nothing of a source, a command or a port it was not given - the template says those - and one made from a repository
// sends what it always did; a deployment and a guess say what their code is built with.
func TestTemplatesAreListedAndADeploymentIsMadeFromOne(t *testing.T) {
	var mu sync.Mutex
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/deploy/templates":
			_, _ = w.Write([]byte(`{"object":"list","data":[` +
				`{"object":"deploy_template","id":"nextjs","name":"Next.js","category":"Frontend","kinds":["web"],"marks":["next"],"available":true,` +
				`"opens_later":null,"framework":"next","runtime":"node","build":"npm install && npm run build","start":"npm start","port":3000,` +
				`"default_name":"next-app","files":[".gitignore","app/page.js","package.json"]},` +
				`{"object":"deploy_template","id":"mysql","name":"MySQL","category":"Data","kinds":["mysql"],"marks":["mysql"],"available":false,` +
				`"opens_later":"Needs a private network between services","framework":null,"runtime":null,"build":null,"start":null,"port":null,` +
				`"default_name":null,"dockerfile":null,"files":[]}],"next":null}`))
		case "POST /v1/deployments":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			sent = append(sent, body)
			mu.Unlock()
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"object":"deployment","id":"dep_1","name":"shop","kind":"production","source":{"kind":"upload"},"template":"nextjs",` +
				`"framework":"next","port":3000,"secrets":[],"state":"building","created_at":"2026-11-14T09:00:00Z","updated_at":"2026-11-14T09:00:00Z"}`))
		case "POST /v1/deployments/detect":
			_, _ = w.Write([]byte(`{"object":"deploy_guess","runtime":"python","framework":"django","build":"x","start":"y","port":8000,"note":null}`))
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
	next, later := list[0], list[1]
	if next.ID != "nextjs" || !next.Available || next.OpensLater != nil || next.Framework == nil || *next.Framework != "next" ||
		next.Runtime == nil || *next.Runtime != "node" || next.Build == nil || *next.Build != "npm install && npm run build" ||
		next.Port == nil || *next.Port != 3000 || next.DefaultName == nil || *next.DefaultName != "next-app" || len(next.Files) != 3 ||
		next.Category != "Frontend" || len(next.Kinds) != 1 || next.Marks[0] != "next" {
		t.Fatalf("%+v", next)
	}
	if later.Available || later.OpensLater == nil || *later.OpensLater != "Needs a private network between services" || later.Build != nil || later.Port != nil ||
		later.Framework != nil || later.Files == nil || len(later.Files) != 0 {
		t.Fatalf("%+v", later)
	}
	d, err := c.CreateDeployment(ctx, DeploymentCreate{Template: "nextjs", Name: "shop"})
	if err != nil || d.Template == nil || *d.Template != "nextjs" || d.Framework == nil || *d.Framework != "next" || d.Source.Kind != "upload" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := c.CreateDeployment(ctx, DeploymentCreate{Source: DeploySourceCreate{URL: "https://github.com/acme/shop"}, Start: "npm start", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || len(sent[0]) != 2 || sent[0]["template"] != "nextjs" || sent[0]["name"] != "shop" {
		t.Fatalf("a template's deployment sent %v", sent)
	}
	if src, _ := sent[1]["source"].(map[string]any); src["url"] != "https://github.com/acme/shop" || sent[1]["start"] != "npm start" ||
		sent[1]["port"] != 3000.0 || sent[1]["template"] != nil {
		t.Fatalf("a repository's deployment sent %v", sent[1])
	}
	guess, err := c.DetectDeployment(ctx, DeployDetect{Source: &DeploySourceCreate{URL: "https://github.com/acme/site"}})
	if err != nil || guess.Framework == nil || *guess.Framework != "django" {
		t.Fatalf("%+v %v", guess, err)
	}
}
