package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// How a deployment scales is set with only what is asked for sent, and read back from the deployment it answers; a
// deployment that runs as one instance says none; what the API refuses comes back as it said it, a held call as a
// *WaitingForApproval; and an id that cannot be one is refused before anything is asked.
func TestADeploymentsScalingIsSetAndRead(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/deployments/dep_w":
			_, _ = io.WriteString(w, `{"object":"deployment","id":"dep_w","name":"queue","runs_as":"worker","instances":1,"scaling":null}`)
		case r.URL.Path != "/v1/deploy/projects/dpj_1/services/dep_1/scaling" || r.Method != http.MethodPut:
			writeProblem(w, 404, CodeNotFound, "no such deployment", "")
		case string(body) == `{"max":3}`:
			writeProblem(w, 409, CodeConflict, "the person who deployed it is no longer in its team, or their account is on hold, so it can't be "+
				"deployed again: delete it, and deploy it yourself", "")
		case string(body) == `{"budget":500}`:
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, heldAnswer)
		default:
			_, _ = io.WriteString(w, `{"object":"deployment","id":"dep_1","name":"shop","instances":2,"scaling":{"min":1,"max":4,"most":4,`+
				`"budget":20,"spent":3.12,"currency":"GBP","state":"on","words":"Scales by itself from 1 to 4 instances."}}`)
		}
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	one, four, twenty := 1, 4, 20.0
	got, err := c.SetDeployScaling(ctx, "dpj_1", "dep_1", DeployScalingChange{Min: &one, Max: &four, Budget: &twenty})
	if err != nil || got.ID != "dep_1" || got.Scaling == nil || *got.Scaling != (DeployScaling{Min: 1, Max: 4, Most: 4, Budget: 20, Spent: 3.12,
		Currency: "GBP", State: DeployScalingOn, Words: "Scales by itself from 1 to 4 instances."}) {
		t.Fatalf("set: %+v %v", got, err)
	}
	if _, err := c.SetDeployScaling(ctx, "dpj_1", "dep_1", DeployScalingChange{Min: &four}); err != nil {
		t.Fatalf("the fewest alone: %v", err)
	}
	three := 3
	if _, err := c.SetDeployScaling(ctx, "dpj_1", "dep_1", DeployScalingChange{Max: &three}); !IsCode(err, CodeConflict) || StatusOf(err) != 409 {
		t.Fatalf("its person gone from its team: %v", err)
	}
	more := 500.0
	var held *WaitingForApproval
	if _, err := c.SetDeployScaling(ctx, "dpj_1", "dep_1", DeployScalingChange{Budget: &more}); !errors.As(err, &held) || held.Request.ID != "rq_1" {
		t.Fatalf("held: %v", err)
	}
	if _, err := c.SetDeployScaling(ctx, "../x", "dep_1", DeployScalingChange{Min: &one}); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("a project id that cannot be one: %v", err)
	}
	if _, err := c.SetDeployScaling(ctx, "dpj_1", "dep_1/..", DeployScalingChange{Min: &one}); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("a deployment id that cannot be one: %v", err)
	}
	worker, err := c.GetDeployment(ctx, "dep_w")
	if err != nil || worker.Scaling != nil {
		t.Fatalf("a worker runs as one instance: %+v %v", worker, err)
	}
	want := []string{`PUT /v1/deploy/projects/dpj_1/services/dep_1/scaling {"min":1,"max":4,"budget":20}`,
		`PUT /v1/deploy/projects/dpj_1/services/dep_1/scaling {"min":4}`,
		`PUT /v1/deploy/projects/dpj_1/services/dep_1/scaling {"max":3}`,
		`PUT /v1/deploy/projects/dpj_1/services/dep_1/scaling {"budget":500}`,
		`GET /v1/deployments/dep_w `}
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent %q, want %q", sent[i], want[i])
		}
	}
}

// A project's alerts carry scaling_held, read and set like the others; left out, it is not sent.
func TestTheScalingHeldAlertIsReadAndSet(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"deploy_alerts","alerts":{"crash":true,"deploy_fails":true,"busy":true,"errors":true,"agent_asks":true,`+
			`"job_fails":false,"scaling_held":true},"send_to":[]}`)
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	got, err := c.GetDeployAlerts(ctx, "dpj_1")
	if err != nil || !got.Alerts.ScalingHeld || got.Alerts.JobFails {
		t.Fatalf("read: %+v %v", got, err)
	}
	on, off := true, false
	if _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{Alerts: &DeployAlertSwitchesChange{ScalingHeld: &on}}); err != nil {
		t.Fatalf("on: %v", err)
	}
	if _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{Alerts: &DeployAlertSwitchesChange{Busy: &off}}); err != nil {
		t.Fatalf("another: %v", err)
	}
	want := []string{"GET ", `PUT {"alerts":{"scaling_held":true}}`, `PUT {"alerts":{"busy":false}}`}
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent %q, want %q", sent[i], want[i])
		}
	}
	// and the switches are written whole, scaling_held among them
	raw, _ := json.Marshal(DeployAlertSwitches{ScalingHeld: true})
	if string(raw) != `{"crash":false,"deploy_fails":false,"busy":false,"errors":false,"agent_asks":false,"job_fails":false,"scaling_held":true}` {
		t.Fatalf("written: %s", raw)
	}
}
