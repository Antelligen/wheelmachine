package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/api"
)

// wm deploy --idle-after lets what it deploys sleep once nobody has visited for that long, as --sleep-when-idle does after half
// an hour: sent as keep_awake false with idle_after_s in seconds, read back, and said by wm deployments get. wm deployments set
// --idle-after changes it at once, and lets one that runs all the time sleep after it; a service added with --into takes it as a
// deployment does. A time that is not whole seconds from 5 minutes to a day, one beside --always-on, one for a worker or a job,
// and one kept for wm deployments apply - it never waits - are refused before anything is asked.
func TestADeploymentSleepsAfterTheIdleTimeWmGivesIt(t *testing.T) {
	fastDeploy(t)
	h := newHarness(t)
	h.wm("", "deploy", "https://github.com/acme/blog", "--name", "blog", "--idle-after", "15m").must(t, 0)
	asked := h.api.DeployAsked()
	if len(asked) != 1 || asked[0].KeepAwake == nil || *asked[0].KeepAwake || asked[0].IdleAfterS != 900 {
		t.Fatalf("%+v", asked)
	}
	var d api.Deployment
	if r := h.wm("", "deployments", "get", "blog", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil || d.KeepAwake ||
		d.IdleAfterS == nil || *d.IdleAfterS != 900 {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "get", "blog").must(t, 0); !detailSays(r.stdout, "Sleeps when idle", "after 15m 00s with no visit") {
		t.Fatalf("%s", r.stdout)
	}

	// changed at once: the time it has, and one that runs all the time let sleep after it - and kept awake again, it says none
	id := d.ID
	if r := h.wm("", "deployments", "set", "blog", "--idle-after", "30m", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.IdleAfterS == nil || *d.IdleAfterS != 1800 {
		t.Fatalf("%s", r.stdout)
	}
	if got, _ := h.api.Last(http.MethodPatch, "/v1/deployments/"+id); strings.TrimSpace(string(got.Body)) != `{"keep_awake":false,"idle_after_s":1800}` {
		t.Fatalf("%s", got.Body)
	}
	h.wm("", "deploy", "https://github.com/acme/shop", "--name", "shop").must(t, 0)
	if r := h.wm("", "deployments", "set", "shop", "--idle-after", "1h", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		d.KeepAwake || d.IdleAfterS == nil || *d.IdleAfterS != 3600 {
		t.Fatalf("%s", r.stdout)
	}
	if r := h.wm("", "deployments", "set", "shop", "--always-on", "--json").must(t, 0); json.Unmarshal([]byte(r.stdout), &d) != nil ||
		!d.KeepAwake || d.IdleAfterS != nil {
		t.Fatalf("%s", r.stdout)
	}

	// a service added to a project
	h.wm("", "deployments", "projects", "new", "stack").must(t, 0)
	h.wm("", "deploy", "https://github.com/acme/api", "--into", "stack", "--start", "x", "--port", "1", "--idle-after", "24h").must(t, 0)
	if added := h.api.DeployAdded(); len(added) != 1 || added[0].KeepAwake == nil || *added[0].KeepAwake || added[0].IdleAfterS != 86400 {
		t.Fatalf("%+v", added)
	}

	// refused before anything is asked
	before := len(h.api.Requests())
	for _, x := range []struct {
		args  []string
		words string
	}{
		{[]string{"deploy", "https://github.com/acme/x", "--idle-after", "4m59s"}, "--idle-after is whole seconds from 5m to 24h"},
		{[]string{"deploy", "https://github.com/acme/x", "--idle-after", "24h1s"}, "--idle-after is whole seconds from 5m to 24h"},
		{[]string{"deploy", "https://github.com/acme/x", "--idle-after", "15m500ms"}, "--idle-after is whole seconds from 5m to 24h"},
		{[]string{"deploy", "https://github.com/acme/x", "--idle-after", "15m", "--always-on"}, "--idle-after is for one that sleeps when idle"},
		{[]string{"deploy", "https://github.com/acme/x", "--idle-after", "15m", "--runs-as", "worker"}, "--idle-after is for an app"},
		{[]string{"deploy", "https://github.com/acme/x", "--into", "stack", "--kind", "job", "--start", "x", "--idle-after", "15m"}, "--idle-after is for an app"},
		{[]string{"deployments", "set", "blog", "--idle-after", "4m"}, "--idle-after is whole seconds from 5m to 24h"},
		{[]string{"deployments", "set", "blog", "--idle-after", "15m", "--sleep-when-idle=false"}, "--idle-after is for one that sleeps when idle"},
		{[]string{"deployments", "set", "blog", "--idle-after", "15m", "--stage"}, "--idle-after changes at once"},
	} {
		if r := h.wm("", x.args...).must(t, 2); !strings.Contains(r.stderr, x.words) {
			t.Errorf("%v: %s", x.args, r.stderr)
		}
	}
	if after := len(h.api.Requests()); after != before {
		t.Fatalf("%d requests sent for what was refused", after-before)
	}
}
