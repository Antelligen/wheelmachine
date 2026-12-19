package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A deployment's metrics and a project's are asked for with their range - and a project's with one service - and read whole:
// a step before the first minute counted says nothing, and one with no reply timed has no reply times. A deployment says
// why it is busy.
func TestDeployMetricsAreAskedForWithTheirRange(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/deployments/dep_1" {
			_, _ = w.Write([]byte(`{"object":"deployment","id":"dep_1","busy":{"cpu_percent":94,"minutes":6,"slower":4}}`))
			return
		}
		_, _ = w.Write([]byte(`{"object":"deploy_metrics","range":"24h","step_s":900,"services":["dep_1"],"kept_since":"2026-11-14T09:30:00Z",` +
			`"points":[{"at":"2026-11-14T09:15:00Z","requests":null,"errors":null,"refused":null,"p50_ms":null,"p95_ms":null,"p99_ms":null,"bytes_out":null,` +
			`"cpu_percent":null,"memory_mb":null},` +
			`{"at":"2026-11-14T09:30:00Z","requests":1240,"errors":3,"refused":2,"p50_ms":13.5,"p95_ms":39,"p99_ms":88,"bytes_out":5302112,` +
			`"answers":{"2xx":1200,"3xx":10,"4xx":24,"5xx":3,"none":1},"error_percent":0.2,` +
			`"cpu_percent":34.2,"memory_mb":610}],"memory_limit_mb":8192,"busy_above_percent":85,` +
			`"versions":[{"at":"2026-11-14T09:41:12Z","service":"dep_1","run":"dpr_1","why":"rollback","commit":null,"beside":false}]}`))
	}))
	defer srv.Close()
	c, _ := newTestClient(t, srv.URL)
	ctx := context.Background()
	m, err := c.DeploymentMetrics(ctx, "dep_1", "24h")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeployProjectMetrics(ctx, "dpj_1", "7d", "dep_1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeployProjectMetrics(ctx, "dpj_1", "", ""); err != nil {
		t.Fatal(err)
	}
	d, err := c.GetDeployment(ctx, "dep_1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/v1/deployments/dep_1/metrics?range=24h", "/v1/deploy/projects/dpj_1/metrics?range=7d&service=dep_1",
		"/v1/deploy/projects/dpj_1/metrics?", "/v1/deployments/dep_1?"}; len(asked) != 4 || asked[0] != want[0] || asked[1] != want[1] ||
		asked[2] != want[2] || asked[3] != want[3] {
		t.Fatalf("asked %q", asked)
	}
	if m.StepS != 900 || len(m.Services) != 1 || m.KeptSince == nil || len(m.Points) != 2 || m.MemoryLimitMB == nil || *m.MemoryLimitMB != 8192 ||
		m.BusyAbovePercent != 85 {
		t.Fatalf("%+v", m)
	}
	before, last := m.Points[0], m.Points[1]
	if before.Requests != nil || before.P95MS != nil || last.Requests == nil || *last.Requests != 1240 || *last.Errors != 3 || *last.Refused != 2 ||
		last.P95MS == nil || *last.P95MS != 39 || *last.BytesOut != 5302112 || before.CPUPercent != nil || last.CPUPercent == nil ||
		*last.CPUPercent != 34.2 || last.MemoryMB == nil || *last.MemoryMB != 610 {
		t.Fatalf("%+v / %+v", before, last)
	}
	// its answers by kind and its errors' share, none before it was counted, and the version that went live, the live one
	// stopped first
	if before.Answers != nil || before.ErrorPercent != nil || last.Answers == nil ||
		*last.Answers != (DeployAnswers{OK: 1200, Redirects: 10, ClientErrors: 24, Errors: 3, None: 1}) || last.ErrorPercent == nil ||
		*last.ErrorPercent != 0.2 {
		t.Fatalf("%+v / %+v", before, last)
	}
	if len(m.Versions) != 1 || m.Versions[0].Why != "rollback" || m.Versions[0].Run != "dpr_1" || m.Versions[0].Commit != nil ||
		m.Versions[0].Beside == nil || *m.Versions[0].Beside || !m.Versions[0].At.Equal(time.Date(2026, 11, 14, 9, 41, 12, 0, time.UTC)) {
		t.Fatalf("%+v", m.Versions)
	}
	if d.Busy == nil || d.Busy.CPUPercent == nil || *d.Busy.CPUPercent != 94 || d.Busy.Minutes != 6 || d.Busy.Slower == nil || *d.Busy.Slower != 4 {
		t.Fatalf("%+v", d.Busy)
	}
	if _, err := c.DeploymentMetrics(ctx, "../dep_1", ""); err == nil {
		t.Fatal("a path in an id")
	}
}
