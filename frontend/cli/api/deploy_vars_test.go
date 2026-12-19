package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// A project's variables are listed - of one environment, when one is given - one is added with what it is and which
// deployments get it, changed, and removed from all or from one deployment; each answer is the variable's changes, and a
// secret is named, never given a value; a name that cannot be a path's part is refused before anything is asked.
func TestDeployVarsAreListedAddedChangedAndRemoved(t *testing.T) {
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
		change := `{"object":"deploy_change","id":"chg_1","project":"dpj_1","environment":"den_1","service":"dep_1","kind":"var",` +
			`"field":"LOG_LEVEL","before":null,"after":{"value":"debug"},"words":"Variable LOG_LEVEL is added","state":"waiting","run":null,` +
			`"failure":null,"replaced":null,"by":{"kind":"person","id":"acc_1","name":"Ana","handle":"ana","logo":null},"created_at":"2026-11-14T09:01:00Z"}`
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/deploy/projects/dpj_1/vars":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_var","name":"STRIPE_KEY","environment":"den_1","value":null,` +
				`"secret":true,"from_secrets":true,"set_by":null,"used_by":["dep_1"],"change":null,"changed_at":null,"changed_by":null},` +
				`{"object":"deploy_var","name":"LOG_LEVEL","environment":"den_1","value":"debug","secret":false,"from_secrets":false,"set_by":null,` +
				`"used_by":["dep_1","dep_2"],"change":{"kind":"add","state":"waiting","changes":["chg_1","chg_2"]},"changed_at":"2026-11-14T09:01:00Z",` +
				`"changed_by":{"kind":"person","id":"acc_1","name":"Ana","handle":"ana","logo":null,"you":true}}],"next":null}`))
		case "POST /v1/deploy/projects/dpj_1/vars", "PATCH /v1/deploy/projects/dpj_1/vars/LOG_LEVEL", "DELETE /v1/deploy/projects/dpj_1/vars/LOG_LEVEL":
			_, _ = w.Write([]byte(`{"object":"list","data":[` + change + `],"next":null}`))
		default:
			writeProblem(w, 404, CodeNotFound, "no such variable", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	list, err := c.ListDeployVars(ctx, "dpj_1", "den_1")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	s, l := list[0], list[1]
	if s.Value != nil || !s.Secret || !s.FromSecrets || s.ChangedBy != nil || s.Change != nil ||
		l.Value == nil || *l.Value != "debug" || len(l.UsedBy) != 2 || l.Change == nil || l.Change.Kind != "add" || len(l.Change.Changes) != 2 ||
		l.ChangedAt == nil || l.ChangedBy == nil || !l.ChangedBy.You || l.ChangedBy.Name != "Ana" || l.ChangedBy.Kind != "person" {
		t.Fatalf("listed: %+v %+v", s, l)
	}
	added, err := c.AddDeployVar(ctx, "dpj_1", DeployVarSet{Name: "LOG_LEVEL", Value: Ptr("debug"), UsedBy: []string{"dep_1"}})
	if err != nil || len(added) != 1 || added[0].Kind != "var" || *added[0].Field != "LOG_LEVEL" || added[0].After.(map[string]any)["value"] != "debug" {
		t.Fatalf("%+v %v", added, err)
	}
	if _, err := c.AddDeployVar(ctx, "dpj_1", DeployVarSet{Name: "STRIPE_KEY", FromSecrets: true, UsedBy: []string{"dep_1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ChangeDeployVar(ctx, "dpj_1", "LOG_LEVEL", DeployVarSet{Value: Ptr("")}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RemoveDeployVar(ctx, "dpj_1", "LOG_LEVEL", "", "dep_2"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RemoveDeployVar(ctx, "dpj_1", "NOPE", "", ""); !IsCode(err, CodeNotFound) {
		t.Fatalf("no such variable: %v", err)
	}
	if _, err := c.ChangeDeployVar(ctx, "dpj_1", "A/B", DeployVarSet{Value: Ptr("x")}); err == nil {
		t.Fatal("a name that is no path's part was sent")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"GET /v1/deploy/projects/dpj_1/vars?environment=den_1", "POST /v1/deploy/projects/dpj_1/vars", "POST /v1/deploy/projects/dpj_1/vars",
		"PATCH /v1/deploy/projects/dpj_1/vars/LOG_LEVEL", "DELETE /v1/deploy/projects/dpj_1/vars/LOG_LEVEL?service=dep_2",
		"DELETE /v1/deploy/projects/dpj_1/vars/NOPE"}
	if len(asked) != len(want) {
		t.Fatalf("asked %q", asked)
	}
	for i := range want {
		if asked[i] != want[i] {
			t.Fatalf("asked %q", asked)
		}
	}
	if sent[1] != `{"name":"LOG_LEVEL","value":"debug","used_by":["dep_1"]}` || sent[2] != `{"name":"STRIPE_KEY","from_secrets":true,"used_by":["dep_1"]}` ||
		sent[3] != `{"value":""}` {
		t.Fatalf("sent %q", sent)
	}
}
