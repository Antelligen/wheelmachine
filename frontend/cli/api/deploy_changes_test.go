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

// The changes that wait for Deploy are listed - of one environment, when one is given - a change is kept to wait with the
// fields DeploymentChange has and Remove, one is discarded, and Deploy is pressed with an environment or without one; one
// being deployed is not discarded; and an id that cannot be one is refused before anything is asked.
func TestDeployChangesAreListedKeptDiscardedAndDeployed(t *testing.T) {
	var mu sync.Mutex
	var asked, sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		at := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			at += "?" + r.URL.RawQuery
		}
		asked, sent = append(asked, at), append(sent, string(raw))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		change := `{"object":"deploy_change","id":"chg_1","project":"dpj_1","environment":"den_1","service":"dep_1","kind":"settings",` +
			`"field":"port","before":3000,"after":8080,"words":"Port: 3000 → 8080","state":"waiting","run":null,` +
			`"failure":"It did not answer.","replaced":{"after":9000,"by":{"kind":"agent","id":null,"name":"Build Helper","handle":null,` +
			`"logo":"claude"},"created_at":"2026-11-13T09:00:00Z"},"by":{"kind":"person","id":"acc_1","name":"Ana","handle":"ana","logo":null},` +
			`"created_at":"2026-11-13T09:01:00Z"}`
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/deploy/projects/dpj_1/changes", "PATCH /v1/deploy/projects/dpj_1/services/dep_1":
			_, _ = w.Write([]byte(`{"object":"list","data":[` + change + `],"next":null}`))
		case "DELETE /v1/deploy/projects/dpj_1/changes/chg_1":
			w.WriteHeader(204)
		case "DELETE /v1/deploy/projects/dpj_1/changes/chg_2":
			writeProblem(w, 409, CodeConflict, "it is being deployed: wait for its run to end", "")
		case "POST /v1/deploy/projects/dpj_1/deploy":
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"object":"deploy_changes","project":"dpj_1","environment":"den_1","services":[` +
				`{"service":"dep_1","state":"deploying","run":"dpr_1","changes":["chg_1"],"words":"Deploying 1 change"},` +
				`{"service":"dep_2","state":"removed","run":null,"changes":["chg_3"],"words":"Deleted, with all its files"}]}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	list, err := c.ListDeployChanges(ctx, "dpj_1", "")
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	x := list[0]
	if x.ID != "chg_1" || x.Service != "dep_1" || x.Kind != "settings" || x.Field == nil || *x.Field != "port" || x.Before != 3000.0 ||
		x.After != 8080.0 || x.State != "waiting" || x.Run != nil || x.Failure == nil || x.Replaced == nil || x.Replaced.After != 9000.0 ||
		x.Replaced.By.Kind != "agent" || x.Replaced.By.ID != nil || x.By.Kind != "person" || x.By.ID == nil || *x.By.ID != "acc_1" ||
		x.By.Handle == nil || *x.By.Handle != "ana" {
		t.Fatalf("listed: %+v", x)
	}
	if _, err := c.ListDeployChanges(ctx, "dpj_1", "den_1"); err != nil {
		t.Fatal(err)
	}
	staged, err := c.StageDeployChange(ctx, "dpj_1", "dep_1", DeployServiceChange{DeploymentChange: DeploymentChange{Port: Ptr(8080)}, HealthPath: Ptr("/up")})
	if err != nil || len(staged) != 1 || staged[0].ID != "chg_1" {
		t.Fatalf("%+v %v", staged, err)
	}
	if _, err := c.StageDeployChange(ctx, "dpj_1", "dep_1", DeployServiceChange{Remove: Ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := c.DiscardDeployChange(ctx, "dpj_1", "chg_1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DiscardDeployChange(ctx, "dpj_1", "chg_2"); !IsCode(err, CodeConflict) || StatusOf(err) != 409 {
		t.Fatalf("one being deployed: %v", err)
	}
	done, err := c.DeployChanges(ctx, "dpj_1", "den_1")
	if err != nil || done.Object != "deploy_changes" || len(done.Services) != 2 || done.Services[0].State != "deploying" ||
		done.Services[0].Run == nil || *done.Services[0].Run != "dpr_1" || len(done.Services[0].Changes) != 1 || done.Services[1].State != "removed" ||
		done.Services[1].Run != nil {
		t.Fatalf("deployed: %+v %v", done, err)
	}
	if _, err := c.DeployChanges(ctx, "dpj_1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListDeployChanges(ctx, "dpj_2", ""); !IsCode(err, CodeNotFound) {
		t.Fatalf("one there is not: %v", err)
	}
	mu.Lock()
	n := len(asked)
	mu.Unlock()
	for _, bad := range []string{"", "a/b", ".."} {
		if _, err := c.ListDeployChanges(ctx, bad, ""); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
		if _, err := c.StageDeployChange(ctx, "dpj_1", bad, DeployServiceChange{Remove: Ptr(false)}); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
		if err := c.DiscardDeployChange(ctx, "dpj_1", bad); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
		if _, err := c.DeployChanges(ctx, bad, ""); !IsCode(err, CodeInvalidRequest) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"GET /v1/deploy/projects/dpj_1/changes", "GET /v1/deploy/projects/dpj_1/changes?environment=den_1",
		"PATCH /v1/deploy/projects/dpj_1/services/dep_1", "PATCH /v1/deploy/projects/dpj_1/services/dep_1",
		"DELETE /v1/deploy/projects/dpj_1/changes/chg_1", "DELETE /v1/deploy/projects/dpj_1/changes/chg_2",
		"POST /v1/deploy/projects/dpj_1/deploy", "POST /v1/deploy/projects/dpj_1/deploy", "GET /v1/deploy/projects/dpj_2/changes"}
	if len(asked) != n || n != len(want) {
		t.Fatalf("asked %v", asked)
	}
	for i := range want {
		if asked[i] != want[i] {
			t.Fatalf("asked %v", asked)
		}
	}
	// what each call sent: only the fields given; an environment only when one is given
	for i, want := range map[int]map[string]any{2: {"port": 8080.0, "health_path": "/up"}, 3: {"remove": true}, 6: {"environment": "den_1"}} {
		var got map[string]any
		if err := json.Unmarshal([]byte(sent[i]), &got); err != nil || len(got) != len(want) {
			t.Fatalf("%s sent %s %v", asked[i], sent[i], err)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("%s sent %s", asked[i], sent[i])
			}
		}
	}
	if sent[0] != "" || sent[7] != "" {
		t.Fatalf("a list, or Deploy with no environment, sent %q %q", sent[0], sent[7])
	}
}
