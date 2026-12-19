package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A database's dashboards (tools_databases_dashboards.go): listed, made or replaced whole - every field of each tile sent, those
// left out as empty and null, as the hosted server sends them - run, removed and brought back, the dashboard's name trimmed and
// escaped in the route. A run is answered as the hosted server answers it: each tile with its first 20 rows and how many came, and
// nothing the API said beyond what a run is.
func TestDatabaseToolsDashboards(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	W := D + "/dashboards/Weekly%20sales"
	list := `{"object":"list","database":"` + shop + `","data":[{"object":"dashboard","name":"Weekly sales <b> & é","tile_count":2,` +
		`"by":{"kind":"agent","id":"acc_test","name":"You"},"changed_at":"2026-12-05T10:00:00Z"}]}`
	made := `{"object":"dashboard","database":"` + shop + `","name":"Weekly sales","tiles":[{"title":"Orders <b> & é","sql":"select count(*) from orders",` +
		`"engine":"database","kind":null,"x":null,"y":null}],"by":{"kind":"agent","id":"acc_test","name":"You"},"changed_at":"2026-12-05T10:00:00Z"}`
	removed := `{"object":"dashboard_removed","database":"` + shop + `","name":"Weekly sales","tile_count":2,"kept_until":"2026-12-12T10:00:00Z",` +
		`"restore":"POST ` + W + `/restore"}`

	rows := make([]string, 22)
	for i := range rows {
		rows[i] = fmt.Sprintf("[%d]", i+1)
	}
	run := `{"object":"dashboard_run","database":"` + shop + `","name":"Weekly sales","ran_at":"2026-12-05T10:00:00Z","ms":12.5,"note":"left out","tiles":[` +
		`{"title":"Orders <b> & é","engine":"database","kind":"number","x":null,"y":null,"columns":[{"name":"n","type":"int8","note":"left out"}],` +
		`"rows":[[3]],"more":false,"ms":1.25,"ran_at":"2026-12-05T10:00:00Z","error":null},` +
		`{"title":"By day","engine":"analytics","kind":"line","x":"day","y":"n","columns":[{"name":"day","type":"date"},{"name":"n","type":"int8"}],` +
		`"rows":[` + strings.Join(rows, ",") + `],"more":true,"ms":2,"ran_at":"2026-12-05T10:00:01Z","error":null},` +
		`{"title":"Broken","engine":"database","kind":"table","x":null,"y":null,"columns":null,"rows":null,"more":false,"ms":0,"ran_at":null,` +
		`"error":{"message":"relation \"nowhere\" does not exist","sqlstate":"42P01","position":15,"detail":null,"hint":null}}]}`
	seen := `{"database":"` + shop + `","ms":12.5,"name":"Weekly sales","object":"dashboard_run","ran_at":"2026-12-05T10:00:00Z","tiles":[` +
		`{"title":"Orders <b> & é","engine":"database","kind":"number","x":null,"y":null,"columns":[{"name":"n","type":"int8"}],` +
		`"rows":[[3]],"more":false,"ms":1.25,"ran_at":"2026-12-05T10:00:00Z","error":null,"row_count":1},` +
		`{"title":"By day","engine":"analytics","kind":"line","x":"day","y":"n","columns":[{"name":"day","type":"date"},{"name":"n","type":"int8"}],` +
		`"rows":[` + strings.Join(rows[:20], ",") + `],"more":true,"ms":2,"ran_at":"2026-12-05T10:00:01Z","error":null,"row_count":22},` +
		`{"title":"Broken","engine":"database","kind":"table","x":null,"y":null,"columns":null,"rows":null,"more":false,"ms":0,"ran_at":null,` +
		`"error":{"message":"relation \"nowhere\" does not exist","sqlstate":"42P01","position":15,"detail":null,"hint":null},"row_count":0}]}`
	emptyRun := `{"object":"dashboard_run","database":"` + shop + `","name":"Weekly sales","ran_at":"2026-12-05T10:00:00Z","ms":0.5,"tiles":null}`

	which := "say which dashboard: its name, from list_dashboards"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_dashboards", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/dashboards", 200, list}},
			asked: []string{"GET " + D + "/dashboards"}},
		{tool: "list_dashboards", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "make_dashboard", args: obj("database", shop, "name", " Weekly sales ", "tiles", []any{
			obj("sql", "select count(*) from orders"),
			obj("title", "By day <b> & é", "sql", "select day, n from daily", "engine", "analytics", "kind", "line", "x", "day", "y", "n")}),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/dashboards/{dashboard}", 200, made}},
			asked: []string{"PUT " + W + ` {"tiles":[{"engine":"","kind":null,"sql":"select count(*) from orders","title":"","x":null,"y":null},` +
				`{"engine":"analytics","kind":"line","sql":"select day, n from daily","title":"By day <b> & é","x":"day","y":"n"}]}`}},
		{tool: "make_dashboard", args: obj("database", "shop", "name", "Weekly sales", "tiles", []any{}),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/dashboards/{dashboard}", 200, made}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + W + ` {"tiles":[]}`}},
		{tool: "make_dashboard", args: obj("database", shop, "name", " ", "tiles", []any{}), refused: "give the dashboard a name"},
		{tool: "make_dashboard", args: obj("database", shop, "name", "Weekly sales"),
			refused: "give its tiles: at most 24, each the SQL it draws and its title"},
		{tool: "make_dashboard", args: obj("database", shop, "name", "Weekly sales", "tiles", nil),
			refused: "give its tiles: at most 24, each the SQL it draws and its title"},
		{tool: "make_dashboard", args: obj("name", "Weekly sales", "tiles", []any{}), refused: "say which database: its id (db_...) or its name"},
		{tool: "run_dashboard", args: obj("database", shop, "name", "Weekly sales"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/dashboards/{dashboard}/run", 200, run}},
			asked: []string{"POST " + W + "/run {}"},
			want:  seen},
		// (a run of no tiles: an empty list of them)
		{tool: "run_dashboard", args: obj("database", shop, "name", "Weekly sales"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/dashboards/{dashboard}/run", 200, emptyRun}},
			asked: []string{"POST " + W + "/run {}"},
			want:  `{"database":"` + shop + `","ms":0.5,"name":"Weekly sales","object":"dashboard_run","ran_at":"2026-12-05T10:00:00Z","tiles":[]}`},
		{tool: "run_dashboard", args: obj("database", shop, "name", " "), refused: which},
		{tool: "remove_dashboard", args: obj("database", shop, "name", "Weekly sales "),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/dashboards/{dashboard}", 200, removed}},
			asked: []string{"DELETE " + W}},
		{tool: "remove_dashboard", args: obj("database", shop), refused: which},
		{tool: "restore_dashboard", args: obj("database", shop, "name", "Weekly sales"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/dashboards/{dashboard}/restore", 200, made}},
			asked: []string{"POST " + W + "/restore {}"}},
		{tool: "restore_dashboard", args: obj("database", shop, "name", ""), refused: which},
	})
}

// A run the API answers that cannot be read as one fails as the hosted server fails, in words that name the types of the API's a run
// is read into: wm-mcp reads it into types of the same names, so that it says what the hosted server says.
func TestDatabaseToolsDashboardRunUnread(t *testing.T) {
	f, s, shop := dbFake(t)
	for i, c := range []struct {
		run   string
		names []string
	}{
		{`{"object":"dashboard_run","tiles":"none"}`, []string{"DatabaseDashboardRun", "DatabaseDashboardTileRun"}},
		{`{"object":"dashboard_run","tiles":[{"columns":"none"}]}`, []string{"DatabaseSQLColumn"}},
		{`{"object":"dashboard_run","tiles":[{"error":"none"}]}`, []string{"DatabaseDashboardTileError"}},
	} {
		f.AnswerDatabases("POST /v1/databases/{database_id}/dashboards/{dashboard}/run", 200, c.run)
		failed, said := s.said(10+i, "run_dashboard", obj("database", shop, "name", "Weekly sales"))
		var got struct {
			Error struct{ Code, Detail string } `json:"error"`
		}
		ok := failed && json.Unmarshal([]byte(said), &got) == nil && got.Error.Code == "internal" &&
			strings.HasPrefix(got.Error.Detail, "the dashboard's run could not be read: json: ")
		for _, name := range c.names {
			ok = ok && strings.Contains(got.Error.Detail, name)
		}
		if !ok {
			t.Errorf("run_dashboard answered %s with %v %s; want it failed in the hosted words, naming %v", c.run, failed, said, c.names)
		}
	}
}
