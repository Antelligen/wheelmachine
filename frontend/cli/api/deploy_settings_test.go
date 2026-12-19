package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A deploy project's settings are read with it, and changed with only what is asked for sent; an id that cannot be one is
// refused before anything is asked, and what the API refuses comes back as it said it.
func TestADeployProjectsSettingsAreReadAndChanged(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v1/deploy/projects/dpj_1" {
			writeProblem(w, 404, CodeNotFound, "no such deploy project", "")
			return
		}
		if r.Method == http.MethodPatch && string(body) == `{"protection":{"per_minute":150}}` {
			writeProblem(w, 400, CodeInvalidRequest, "per_minute is how many requests a minute one address may make: 100 to 10,000, in steps of 100", "")
			return
		}
		_, _ = w.Write([]byte(`{"object":"deploy_project","id":"dpj_1","name":"shop","project":"prj_1","place":null,"state":"live","url":null,` +
			`"address":null,"last_deploy":null,"month_usd":0,"created_at":"2026-11-13T09:00:00Z","environments":[],"services":[],"instances":[],` +
			`"protection":{"on":false,"per_minute":1200,"under_attack":true,"slowed_today":1284,"addresses_today":3},"pushes":{"deploy_on_push":true,"previews":false}}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	one, err := c.GetDeployProject(ctx, "dpj_1")
	if err != nil || one.Protection == nil || one.Protection.On || one.Protection.PerMinute != 1200 || !one.Protection.UnderAttack ||
		one.Protection.SlowedToday != 1284 || one.Protection.AddressesToday != 3 || one.Pushes == nil || !one.Pushes.DeployOnPush || one.Pushes.Previews {
		t.Fatalf("read: %+v %v", one, err)
	}
	off, limit, push := false, 1200, true
	got, err := c.UpdateDeployProject(ctx, "dpj_1", DeployProjectChange{Protection: &DeployProtectionChange{On: &off, PerMinute: &limit,
		UnderAttack: &off}, Pushes: &DeployPushesChange{DeployOnPush: &push}})
	if err != nil || got.Protection == nil || got.Protection.PerMinute != 1200 {
		t.Fatalf("changed: %+v %v", got, err)
	}
	bad := 150
	if _, err := c.UpdateDeployProject(ctx, "dpj_1", DeployProjectChange{Protection: &DeployProtectionChange{PerMinute: &bad}}); !IsCode(err, CodeInvalidRequest) ||
		StatusOf(err) != 400 {
		t.Fatalf("refused: %v", err)
	}
	if _, err := c.UpdateDeployProject(ctx, "../x", DeployProjectChange{}); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("an id that cannot be one: %v", err)
	}
	want := []string{"GET /v1/deploy/projects/dpj_1 ",
		`PATCH /v1/deploy/projects/dpj_1 {"protection":{"on":false,"per_minute":1200,"under_attack":false},"pushes":{"deploy_on_push":true}}`,
		`PATCH /v1/deploy/projects/dpj_1 {"protection":{"per_minute":150}}`}
	if len(sent) != len(want) {
		t.Fatalf("sent %q", sent)
	}
	for i := range want {
		if sent[i] != want[i] {
			t.Fatalf("sent %q, want %q", sent[i], want[i])
		}
	}
}
