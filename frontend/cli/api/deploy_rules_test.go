package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A held call as the API answers it: 202, the request it waits as, and where it is.
const heldAnswer = `{"id":"rq_1","object":"request","kind":"deploy","way":"agent","machine":null,"holder":{"id":"acc_1","name":"Ana","handle":"ana"},` +
	`"receiver":{"id":"acc_1","name":"Ana","handle":"ana"},"asked_by":{"id":"acc_1","name":"Ana","handle":"ana"},"from_team":null,"to_team":null,` +
	`"why":"","state":"waiting","waiting_on":{"who":"person","name":null},"decided_by":null,"decision_why":"","result":null,` +
	`"backup":null,"cpus":null,"failure":null,"restarted":false,"keys_revoked":0,"created_at":"2026-11-14T09:00:00Z",` +
	`"expires_at":"2026-11-15T09:00:00Z","done_at":null,"rule":"prod","what":"Redeploy shop","call":{"method":"POST",` +
	`"path":"/v1/deployments/dep_1/redeploy","body":null,"status":null},"agent":{"name":"Build Helper","kind":"known","logo":null},` +
	`"deployment":"dep_1","deploy_project":"dpj_1"}`

// Each write of a deployment or its domains that the API answers with a request waiting for approval returns it as a
// *WaitingForApproval, with the request; an answer of 202 that is a deployment's run begun is the deployment, as ever.
func TestACallWaitingForApprovalIsTold(t *testing.T) {
	var mu sync.Mutex
	held := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hold := held
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if hold {
			w.Header().Set("Location", "/v1/requests/rq_1")
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, heldAnswer)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"object":"deployment","id":"dep_1","name":"shop","state":"live"}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	calls := map[string]func() error{
		"create":   func() error { _, err := c.CreateDeployment(ctx, DeploymentCreate{Start: "x", Port: 1}); return err },
		"update":   func() error { _, err := c.UpdateDeployment(ctx, "dep_1", DeploymentChange{Port: Ptr(2)}); return err },
		"delete":   func() error { return c.DeleteDeployment(ctx, "dep_1") },
		"redeploy": func() error { _, err := c.Redeploy(ctx, "dep_1"); return err },
		"rollback": func() error { _, err := c.RollbackDeployment(ctx, "dep_1", ""); return err },
		"hook":     func() error { _, err := c.NewDeploymentPushHook(ctx, "dep_1"); return err },
		"add":      func() error { _, err := c.AddDomain(ctx, "dep_1", "shop.example.com"); return err },
		"remove":   func() error { return c.RemoveDomain(ctx, "dep_1", "shop.example.com") },
		"alerts":   func() error { _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{}); return err },
		"chat": func() error {
			_, err := c.UpdateDeployChat(ctx, "dpj_1", "dch_1", DeployChatChange{On: Ptr(false)})
			return err
		},
		"chat gone": func() error { return c.DeleteDeployChat(ctx, "dpj_1", "dch_1") },
		"chat test": func() error { _, err := c.TestDeployChat(ctx, "dpj_1", "dch_1"); return err },
	}
	for name, do := range calls {
		var w *WaitingForApproval
		if err := do(); !errors.As(err, &w) || w.Request.ID != "rq_1" || w.Request.Kind != RequestDeploy || w.Request.Call == nil ||
			w.Request.Call.Path != "/v1/deployments/dep_1/redeploy" || w.Request.Agent == nil || w.Request.Agent.Name != "Build Helper" ||
			w.Request.Rule == nil || *w.Request.Rule != DeployRuleProd || w.Request.StateWords() != "Waiting for approval" {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(w.Error(), "rq_1") {
			t.Fatalf("%s: %v", name, w)
		}
	}
	mu.Lock()
	held = false
	mu.Unlock()
	if d, err := c.Redeploy(ctx, "dep_1"); err != nil || d.ID != "dep_1" || d.State != "live" {
		t.Fatalf("%+v %v", d, err)
	}
}

// The rules are read; agents' calls are listed with kind deploy, the rest without; a request is read by its id; and a decision
// sends its words, and is refused with a key in the API's own.
func TestTheRulesAndTheCallsWaitingAreAskedAsTheAPITakesThem(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		sent = append(sent, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/deploy/rules":
			_, _ = io.WriteString(w, `{"object":"deploy_rules","rules":{"preview":"alone","prod":"ask","rollback":"alone","scale":"alone",`+
				`"limit":"ask","services":"ask","delete":"never","terminal":"never"}}`)
		case r.URL.Path == "/v1/requests":
			_, _ = io.WriteString(w, `{"object":"list","data":[`+heldAnswer+`],"next":null}`)
		case r.URL.Path == "/v1/requests/rq_1":
			_, _ = io.WriteString(w, heldAnswer)
		default:
			writeProblem(w, 403, CodeForbidden, "this is done signed in to the dashboard, not with a key", "")
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	rules, err := c.GetDeployRules(ctx)
	if err != nil || rules.Object != "deploy_rules" || rules.Rules.Prod != AgentsAsk || rules.Rules.Delete != AgentsNever ||
		rules.Rules.Of(DeployRuleRollback) != AgentsAlone || rules.Rules.Of(DeployRuleTerminal) != AgentsNever || rules.Rules.Of("nothing") != "" {
		t.Fatalf("%+v %v", rules, err)
	}
	if list, err := c.ListDeployRequests(ctx, true, ListParams{Limit: 5}); err != nil || len(list.Data) != 1 || list.Data[0].What == nil ||
		*list.Data[0].What != "Redeploy shop" || list.Data[0].Deployment == nil || *list.Data[0].DeployProject != "dpj_1" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := c.ListRequests(ctx, false, ListParams{}); err != nil {
		t.Fatal(err)
	}
	if q, err := c.GetRequest(ctx, "rq_1"); err != nil || q.ID != "rq_1" || q.Call.Status != nil || string(q.Call.Body) != "null" {
		t.Fatalf("%+v %v", q, err)
	}
	if _, err := c.GetRequest(ctx, "rq_1/approve"); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("%v", err)
	}
	if _, err := c.ApproveRequest(ctx, "rq_1", RequestDecision{Why: "fine"}); !IsCode(err, CodeForbidden) || !strings.Contains(err.Error(), "signed in") {
		t.Fatalf("%v", err)
	}
	if _, err := c.DeclineRequest(ctx, "rq_1", RequestDecision{}); !IsCode(err, CodeForbidden) {
		t.Fatalf("%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"GET /v1/deploy/rules", "GET /v1/requests?kind=deploy&limit=5&open=true", "GET /v1/requests", "GET /v1/requests/rq_1",
		"POST /v1/requests/rq_1/approve", "POST /v1/requests/rq_1/decline"}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Fatalf("asked:\n%s", strings.Join(asked, "\n"))
	}
	if sent[4] != `{"why":"fine"}` || sent[5] != `{}` {
		t.Fatalf("%q", sent)
	}
}

// Deploy's activity says how an agent's call went past its rule, and its first page what waits for the reader.
func TestDeployActivitySaysTheRuleAndWhatWaits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"object":"deploy_event","id":"9","at":"2026-11-13T09:00:00Z","action":"request.decline",`+
			`"what":"Redeploy shop","who":{"kind":"agent","id":null,"name":"Build Helper","handle":null,"logo":null},"project":{"id":"dpj_1","name":"shop"},`+
			`"service":{"id":"dep_1","name":"shop"},"run":null,"result":{"state":"not_done","progress":null,"words":"Not done"},"rule":"prod",`+
			`"approval":{"state":"declined","words":"Declined by you"},"request":"rq_1"}],"next":null,"waiting":[`+heldAnswer+`]}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	page, err := c.DeployActivity(context.Background(), DeployActivityQuery{})
	if err != nil || len(page.Data) != 1 || page.After() != "" || len(page.Waiting) != 1 || page.Waiting[0].ID != "rq_1" {
		t.Fatalf("%+v %v", page, err)
	}
	e := page.Data[0]
	if e.Rule == nil || *e.Rule != "prod" || e.Approval == nil || e.Approval.State != "declined" || e.Approval.Words != "Declined by you" ||
		e.Request == nil || *e.Request != "rq_1" || e.Result.State != "not_done" {
		t.Fatalf("%+v", e)
	}
	// (and as wm and the docs print it)
	if b, _ := json.Marshal(e); !strings.Contains(string(b), `"approval":{"state":"declined","words":"Declined by you"}`) {
		t.Fatalf("%s", b)
	}
}
