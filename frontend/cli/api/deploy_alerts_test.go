package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A deploy project's alerts are read, and set with only what is asked for sent - where they go as a list, an empty one
// sending them nowhere; an id that cannot be one is refused before anything is asked, and what the API refuses comes back
// as it said it.
func TestADeployProjectsAlertsAreReadAndSet(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/deploy/projects/dpj_1/alerts" {
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
			return
		}
		if r.Method == http.MethodPut && string(body) == `{"send_to":[{"kind":"email","to":"someone@example.com","on":true}]}` {
			writeProblem(w, 400, CodeInvalidRequest, "someone@example.com is not the e-mail of someone here who sees this project", "")
			return
		}
		_, _ = w.Write([]byte(`{"object":"deploy_alerts","alerts":{"crash":true,"deploy_fails":true,"busy":false,"errors":true,"agent_asks":true},` +
			`"send_to":[{"kind":"email","to":"asha@example.com","on":true}]}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	got, err := c.GetDeployAlerts(ctx, "dpj_1")
	if err != nil || got.Object != "deploy_alerts" || !got.Alerts.Crash || got.Alerts.Busy || !got.Alerts.AgentAsks || len(got.SendTo) != 1 ||
		got.SendTo[0] != (DeployAlertTo{Kind: "email", To: "asha@example.com", On: true}) {
		t.Fatalf("read: %+v %v", got, err)
	}
	off, on := false, true
	to := []DeployAlertTo{{Kind: "email", To: "asha@example.com", On: false}}
	if _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{Alerts: &DeployAlertSwitchesChange{Busy: &off, AgentAsks: &on}, SendTo: &to}); err != nil {
		t.Fatalf("set: %v", err)
	}
	none := []DeployAlertTo{}
	if _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{SendTo: &none}); err != nil {
		t.Fatalf("sent nowhere: %v", err)
	}
	someone := []DeployAlertTo{{Kind: "email", To: "someone@example.com", On: true}}
	if _, err := c.SetDeployAlerts(ctx, "dpj_1", DeployAlertsChange{SendTo: &someone}); !IsCode(err, CodeInvalidRequest) || StatusOf(err) != 400 {
		t.Fatalf("refused: %v", err)
	}
	if _, err := c.SetDeployAlerts(ctx, "../x", DeployAlertsChange{}); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("an id that cannot be one: %v", err)
	}
	if _, err := c.GetDeployAlerts(ctx, "../x"); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("an id that cannot be one, read: %v", err)
	}
	want := []string{"GET /v1/deploy/projects/dpj_1/alerts ",
		`PUT /v1/deploy/projects/dpj_1/alerts {"alerts":{"busy":false,"agent_asks":true},"send_to":[{"kind":"email","to":"asha@example.com","on":false}]}`,
		`PUT /v1/deploy/projects/dpj_1/alerts {"send_to":[]}`,
		`PUT /v1/deploy/projects/dpj_1/alerts {"send_to":[{"kind":"email","to":"someone@example.com","on":true}]}`}
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent %q, want %q", sent[i], want[i])
		}
	}
}
