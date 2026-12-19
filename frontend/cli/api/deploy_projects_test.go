package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// A deployment says the deploy project it is a service of and its environment there; the projects are listed - without
// what one project alone is given - and one is read whole; one there is not is not found, and an id that cannot be one is
// refused before anything is asked.
func TestDeployProjectsAreListedAndReadWhole(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/deployments/dep_1":
			_, _ = w.Write([]byte(`{"object":"deployment","id":"dep_1","name":"shop","project":"prj_1","deploy_project":"dpj_1","environment":"den_1",` +
				`"kind":"production","source":{"kind":"url"},"port":3000,"secrets":[],"state":"live","created_at":"2026-11-13T09:00:00Z",` +
				`"updated_at":"2026-11-13T09:00:00Z","live_run":"dpr_1","asleep":true,"restarts_24h":2,"restarted_at":"2026-11-13T10:00:00Z",` +
				`"run":{"object":"deploy_run","id":"dpr_1","why":"push","state":"live","step":"open","live":true,"build_s":38,` +
				`"who":{"kind":"person","id":null,"name":"ana-gh","handle":null,"logo":"github"},"created_at":"2026-11-13T09:00:00Z"}}`))
		case "/v1/deploy/projects":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1","place":null,` +
				`"state":"live","url":"https://shop.run.wheelmachine.ai","address":"https://shop.run.wheelmachine.ai",` +
				`"last_deploy":{"run":"dpr_1","service":"dep_1","why":"push","state":"live",` +
				`"by":{"id":"acc_1","name":"Ana","handle":"ana"},"pushed_by":"ana-gh","at":"2026-11-13T09:00:00Z","progress":null},"month_usd":0.04,` +
				`"created_at":"2026-11-13T09:00:00Z","services":[{"object":"deploy_service","id":"dep_1","name":"shop","kind":"production",` +
				`"state":"live","asleep":true}]}],"next":null}`))
		case "/v1/deploy/projects/dpj_1":
			_, _ = w.Write([]byte(`{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1","place":"helsinki","state":"live",` +
				`"url":null,"address":"https://shop.run.wheelmachine.ai","last_deploy":null,"month_usd":0,"created_at":"2026-11-13T09:00:00Z",` +
				`"environments":[` +
				`{"object":"deploy_environment","id":"den_1","name":"production","kind":"production","pull_request":null,"created_at":"2026-11-13T09:00:00Z"},` +
				`{"object":"deploy_environment","id":"den_2","name":"pr-7","kind":"preview","pull_request":{"number":7,` +
				`"url":"https://github.com/acme/shop/pull/7"},"created_at":"2026-11-13T09:05:00Z"}],` +
				`"services":[{"object":"deployment","id":"dep_1","deploy_project":"dpj_1","environment":"den_1"}],` +
				`"instances":[{"object":"deploy_instance","service":"dep_1","number":1,"kind":"first","created_at":"2026-11-13T09:00:00Z"}]}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	d, err := c.GetDeployment(ctx, "dep_1")
	if err != nil || d.DeployProject == nil || *d.DeployProject != "dpj_1" || d.Environment == nil || *d.Environment != "den_1" ||
		d.LiveRun == nil || *d.LiveRun != "dpr_1" || d.Asleep == nil || !*d.Asleep || d.Restarts24h == nil || *d.Restarts24h != 2 ||
		d.RestartedAt == nil || d.RestartedAt.Hour() != 10 || d.Run == nil || !d.Run.Live || d.Run.BuildS == nil || *d.Run.BuildS != 38 ||
		d.Run.Who.Name != "ana-gh" || d.Run.Who.Logo == nil || *d.Run.Who.Logo != "github" {
		t.Fatalf("%+v %v", d, err)
	}
	list, err := c.ListDeployProjects(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	p := list[0]
	if p.ID != "dpj_1" || p.Name != "shop" || p.Place != nil || p.State == nil || *p.State != "live" || p.MonthUSD != 0.04 || p.LastDeploy == nil ||
		p.LastDeploy.By == nil || p.LastDeploy.By.Handle != "ana" || p.LastDeploy.PushedBy == nil || *p.LastDeploy.PushedBy != "ana-gh" ||
		p.LastDeploy.Progress != nil || len(p.Services) != 1 || p.Services[0].Object != "deploy_service" || p.Services[0].ID != "dep_1" ||
		p.Services[0].State != "live" || p.Services[0].Asleep == nil || !*p.Services[0].Asleep ||
		p.Environments != nil || p.Instances != nil || p.URL == nil || *p.URL != "https://shop.run.wheelmachine.ai" ||
		p.Address == nil || *p.Address != *p.URL {
		t.Fatalf("listed: %+v", p)
	}
	one, err := c.GetDeployProject(ctx, "dpj_1")
	if err != nil || len(one.Environments) != 2 || one.Environments[1].PullRequest == nil || one.Environments[1].PullRequest.Number != 7 ||
		len(one.Services) != 1 || one.Services[0].Environment == nil || *one.Services[0].Environment != "den_1" || len(one.Instances) != 1 ||
		one.Instances[0].Service != "dep_1" || one.Instances[0].Number != 1 || one.Instances[0].Kind != "first" || one.LastDeploy != nil ||
		one.Place == nil || *one.Place != "helsinki" ||
		one.URL != nil || one.Address == nil || *one.Address != "https://shop.run.wheelmachine.ai" {
		t.Fatalf("whole: %+v %v", one, err)
	}
	if _, err := c.GetDeployProject(ctx, "dpj_2"); !IsCode(err, CodeNotFound) || StatusOf(err) != 404 {
		t.Fatalf("one there is not: %v", err)
	}
	mu.Lock()
	n := len(asked)
	mu.Unlock()
	for _, bad := range []string{"", "a/b", ".."} {
		if _, err := c.GetDeployProject(ctx, bad); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != n || n != 4 || asked[1] != "GET /v1/deploy/projects" || asked[2] != "GET /v1/deploy/projects/dpj_1" {
		t.Fatalf("asked %v", asked)
	}
}

// A deployment's running time and its secrets name it as a deployment: the month's usage has its lines beside the
// machines', each with its deploy project; an entry of the credit for its running time names it, a deleted one's too,
// with no machine; and a secret says the deployments given it.
func TestADeploymentsUsageCreditAndSecretsNameIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/usage":
			_, _ = w.Write([]byte(`{"object":"usage","month":"2026-11","currency":"USD","total":0.75,"total_usd":0.75,"machines":[` +
				`{"machine":"m_1","name":"box","project":"prj_1","made_by":null,"held_by":null,"running_seconds":60,"amount":0.25,"usd":0.25}],` +
				`"deployments":[{"deployment":"dep_1","name":"shop","project":"prj_1","deploy_project":"dpj_1","made_by":null,"held_by":null,` +
				`"running_seconds":120,"amount":0.5,"usd":0.5}]}`))
		case "/v1/credit":
			_, _ = w.Write([]byte(`{"object":"credit","currency":"USD","balance":4,"balance_usd":4,"buy":{"open":false,"amounts":[]},"data":[` +
				`{"id":"ce_2","object":"credit_entry","kind":"machine_time","amount":-0.5,"amount_usd":-0.5,"reason":"Running time",` +
				`"machine":null,"machine_name":null,"deployment":"dep_1","deployment_name":"shop","at":"2026-11-13T00:00:00Z",` +
				`"updated_at":"2026-11-13T09:00:00Z"},` +
				`{"id":"ce_1","object":"credit_entry","kind":"machine_time","amount":-0.25,"amount_usd":-0.25,"reason":"Running time",` +
				`"machine":"m_1","machine_name":"box","deployment":null,"deployment_name":null,"at":"2026-11-13T00:00:00Z",` +
				`"updated_at":"2026-11-13T09:00:00Z"}],"next":null}`))
		case "/v1/secrets":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"secret","name":"DATABASE_URL","machines":["m_1"],"deployments":["dep_1"],` +
				`"outside":null,"every_machine":false,"created_at":"2026-11-13T09:00:00Z","updated_at":"2026-11-13T09:00:00Z"}]}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such thing", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	u, err := c.Usage(ctx, UsageParams{})
	if err != nil || len(u.Machines) != 1 || len(u.Deployments) != 1 || u.Total != 0.75 {
		t.Fatalf("usage: %+v %v", u, err)
	}
	if l := u.Deployments[0]; l.Deployment != "dep_1" || l.Name != "shop" || l.Project != "prj_1" || l.DeployProject == nil ||
		*l.DeployProject != "dpj_1" || l.MadeBy != nil || l.HeldBy != nil || l.RunningSeconds != 120 || l.Amount != 0.5 || l.USD != 0.5 {
		t.Fatalf("a deployment's line: %+v", l)
	}
	cr, err := c.Credit(ctx, ListParams{})
	if err != nil || len(cr.Data) != 2 {
		t.Fatalf("credit: %+v %v", cr, err)
	}
	if d := cr.Data[0]; d.Kind != EntryMachineTime || d.Machine != nil || d.MachineName != nil || d.Deployment == nil || *d.Deployment != "dep_1" ||
		d.DeploymentName == nil || *d.DeploymentName != "shop" {
		t.Fatalf("a deployment's entry: %+v", d)
	}
	if m := cr.Data[1]; m.Machine == nil || *m.Machine != "m_1" || m.Deployment != nil || m.DeploymentName != nil {
		t.Fatalf("a machine's entry: %+v", m)
	}
	secrets, err := c.Secrets(ctx)
	if err != nil || len(secrets) != 1 || !slices.Equal(secrets[0].Machines, []string{"m_1"}) || !slices.Equal(secrets[0].Deployments, []string{"dep_1"}) {
		t.Fatalf("secrets: %+v %v", secrets, err)
	}
}

// An empty project is made with its name, place and team - once, however often the call is tried again - and deleted whole;
// whether a name is free is asked by the name as it is; a project is found by its name; and a word that cannot be an id or a
// name is refused before anything is asked.
func TestADeployProjectIsMadeEmptyDeletedWholeAndANameLookedAt(t *testing.T) {
	var mu sync.Mutex
	var asked, bodies, keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked, bodies, keys = append(asked, r.Method+" "+r.URL.Path), append(bodies, string(raw)), append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/deploy/projects":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1","place":"helsinki","state":null,` +
				`"url":null,"address":"https://shop.run.wheelmachine.ai","last_deploy":null,"month_usd":0,"created_at":"2026-11-14T09:00:00Z",` +
				`"environments":[{"object":"deploy_environment","id":"den_1","name":"production","kind":"production","pull_request":null,` +
				`"created_at":"2026-11-14T09:00:00Z"}],"services":[],"instances":[]}`))
		case "GET /v1/deploy/projects":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1",` +
				`"place":"helsinki","state":null,"url":null,"address":"https://shop.run.wheelmachine.ai","last_deploy":null,"month_usd":0,` +
				`"created_at":"2026-11-14T09:00:00Z"}],"next":null}`))
		case "DELETE /v1/deploy/projects/dpj_1":
			w.WriteHeader(204)
		case "GET /v1/deploy/names/shop":
			_, _ = w.Write([]byte(`{"object":"deploy_name","label":"shop","free":false,"why":"That name is taken.","address":null}`))
		case "GET /v1/deploy/names/shop-2":
			_, _ = w.Write([]byte(`{"object":"deploy_name","label":"shop-2","free":true,"why":null,"address":"https://shop-2.run.wheelmachine.ai"}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	p, err := c.CreateDeployProject(ctx, DeployProjectCreate{Name: "shop", Place: "helsinki", Project: "prj_1"})
	if err != nil || p.ID != "dpj_1" || p.State != nil || p.Address == nil || *p.Address != "https://shop.run.wheelmachine.ai" ||
		len(p.Environments) != 1 || p.Environments[0].Kind != "production" || len(p.Services) != 0 {
		t.Fatalf("made: %+v %v", p, err)
	}
	if id, err := c.FindDeployProject(ctx, "shop"); err != nil || id != "dpj_1" {
		t.Fatalf("found by its name: %q %v", id, err)
	}
	if err := c.DeleteDeployProject(ctx, "dpj_1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDeployProject(ctx, "dpj_2"); !IsCode(err, CodeNotFound) {
		t.Fatalf("one there is not: %v", err)
	}
	taken, err := c.GetDeployName(ctx, "shop")
	if err != nil || taken.Free || taken.Why == nil || *taken.Why != "That name is taken." || taken.Address != nil {
		t.Fatalf("taken: %+v %v", taken, err)
	}
	free, err := c.GetDeployName(ctx, "shop-2")
	if err != nil || !free.Free || free.Why != nil || free.Address == nil || *free.Address != "https://shop-2.run.wheelmachine.ai" {
		t.Fatalf("free: %+v %v", free, err)
	}
	mu.Lock()
	n := len(asked)
	mu.Unlock()
	for _, bad := range []string{"", "a/b", ".."} {
		if _, err := c.GetDeployName(ctx, bad); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("name %q: %v", bad, err)
		}
		if err := c.DeleteDeployProject(ctx, bad); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("project %q: %v", bad, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != n || asked[0] != "POST /v1/deploy/projects" || bodies[0] != `{"name":"shop","place":"helsinki","project":"prj_1"}` || keys[0] == "" ||
		asked[1] != "GET /v1/deploy/projects" || asked[2] != "DELETE /v1/deploy/projects/dpj_1" || asked[4] != "GET /v1/deploy/names/shop" {
		t.Fatalf("asked %v %q %q", asked, bodies, keys)
	}
}

// A project of blocks is asked for as the API takes it - each block's kind, and its template, name and instances only where
// given - and an empty block comes back waiting for its code, saying what it needs.
func TestAProjectOfBlocksIsAskedForAsTheAPITakesIt(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1","place":null,"state":"building",` +
			`"url":null,"address":"https://shop.run.wheelmachine.ai","last_deploy":null,"month_usd":0,"created_at":"2026-11-21T09:00:00Z",` +
			`"environments":[],"services":[{"object":"deployment","id":"dep_1","name":"web","state":"building","needs":null},` +
			`{"object":"deployment","id":"dep_2","name":"api","state":"waiting_for_code","needs":"Send its files and it deploys them."}],"instances":[]}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	p, err := c.CreateDeployProject(context.Background(), DeployProjectCreate{Name: "shop", Blocks: []DeployBlock{
		{Kind: DeployBlockFrontend, Template: "nextjs", Instances: 2}, {Kind: DeployBlockBackend}}})
	if err != nil || body != `{"name":"shop","blocks":[{"kind":"frontend","template":"nextjs","instances":2},{"kind":"backend"}]}` {
		t.Fatalf("asked %s: %v", body, err)
	}
	if len(p.Services) != 2 || p.Services[0].Needs != nil || p.Services[1].State != DeployWaitingForCode || p.Services[1].Needs == nil ||
		*p.Services[1].Needs != "Send its files and it deploys them." {
		t.Fatalf("made: %+v", p.Services)
	}
}
