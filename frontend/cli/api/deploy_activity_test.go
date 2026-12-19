package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// Deploy's activity is read a page at a time, each asked for after the one before, with what narrows it; an event says who
// did it - an agent by its name and logo - and how it went, or nothing where that is no longer known.
func TestDeployActivityIsWalkedPageAfterPage(t *testing.T) {
	var mu sync.Mutex
	var asked []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/deploy/activity" {
			writeProblem(w, 404, CodeNotFound, "no such route", "")
			return
		}
		mu.Lock()
		asked = append(asked, r.URL.Query())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("after") == "" {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_event","id":"9","at":"2026-11-13T09:00:00Z","action":"deploy.rollback",` +
				`"what":"Rolled shop back to an earlier version","who":{"kind":"agent","id":null,"name":"Build Helper","handle":null,"logo":"helper"},` +
				`"project":{"id":"dpj_1","name":"shop"},"service":{"id":"dep_1","name":"shop"},"run":"dpr_1",` +
				`"result":{"state":"deploying","progress":42,"words":"Deploying 42%"}}],"next":"9"}`))
			return
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[{"object":"deploy_event","id":"3","at":"2026-11-12T09:00:00Z","action":"deploy.create",` +
			`"what":"Deployed shop","who":{"kind":"person","id":"acc_1","name":"Ana","handle":"ana","logo":null},"project":null,` +
			`"service":{"id":"dep_0","name":"shop"},"run":null,"result":null}],"next":null}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	var got []DeployEvent
	for e, err := range c.AllDeployActivity(context.Background(), DeployActivityQuery{Who: "agents", Search: "shop", Project: "dpj_1", Limit: 1}) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, e)
	}
	if len(asked) != 2 || asked[0].Encode() != "limit=1&project=dpj_1&search=shop&who=agents" ||
		asked[1].Encode() != "after=9&limit=1&project=dpj_1&search=shop&who=agents" {
		t.Fatalf("asked %v", asked)
	}
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	a, b := got[0], got[1]
	if a.Who.Kind != "agent" || a.Who.Name != "Build Helper" || a.Who.ID != nil || a.Who.Logo == nil || *a.Who.Logo != "helper" ||
		a.Project == nil || a.Project.Name == nil || *a.Project.Name != "shop" || a.Run == nil || *a.Run != "dpr_1" ||
		a.Result == nil || a.Result.Progress == nil || *a.Result.Progress != 42 || a.Result.Words != "Deploying 42%" || a.At.IsZero() {
		t.Fatalf("the first: %+v", a)
	}
	if b.Who.ID == nil || *b.Who.ID != "acc_1" || b.Who.Handle == nil || *b.Who.Handle != "ana" || b.Project != nil || b.Result != nil ||
		b.Service.ID != "dep_0" {
		t.Fatalf("the second: %+v", b)
	}
}
