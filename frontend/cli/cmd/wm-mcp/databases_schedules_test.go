package main

import "testing"

// A database's schedules through wm-mcp (tools_databases_schedules.go), against the stand-in API: each tool asks the schedules' own
// route as the hosted server's does and gives back what the API answered as it came; set_schedule sends only what it is given, its
// sql as it came - one statement, or a list of steps in their order; delete_schedule answers which schedule of which database it
// took out; and a schedule's name that is not one is refused before anything is asked.
func TestDatabaseToolsSchedules(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	schedule := `{"name":"nightly_rollup","when":"0 2 * * *","sql":"refresh materialized view daily_totals","active":true,"by":"agent",` +
		`"next_run_at":"2026-12-06T02:00:00Z"}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_schedules", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/schedules", 200, `{"object":"list","database":"` + shop + `","data":[` + schedule + `]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/schedules"}},
		{tool: "list_schedules", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_schedule", args: obj("database", shop, "name", "nightly_rollup", "when", "0 2 * * *", "sql", "refresh materialized view daily_totals", "active", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/schedules/{schedule}", 201, schedule}},
			asked: []string{"PUT " + D + `/schedules/nightly_rollup {"active":true,"sql":"refresh materialized view daily_totals","when":"0 2 * * *"}`}},
		{tool: "set_schedule", args: obj("database", shop, "name", "nightly_rollup", "when", "@daily",
			"sql", []string{"delete from carts where updated_at < now() - interval '30 days'", "insert into cleanups (at) values (now())"}),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/schedules/{schedule}", 200, schedule}},
			asked: []string{"PUT " + D + `/schedules/nightly_rollup {"sql":["delete from carts where updated_at < now() - interval '30 days'",` +
				`"insert into cleanups (at) values (now())"],"when":"@daily"}`}},
		// (active alone pauses it, and keeps the rest as it is)
		{tool: "set_schedule", args: obj("database", shop, "name", "nightly_rollup", "active", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/schedules/{schedule}", 200, `{"name":"nightly_rollup","active":false}`}},
			asked: []string{"PUT " + D + `/schedules/nightly_rollup {"active":false}`}},
		{tool: "set_schedule", args: obj("database", shop, "name", "nightly_rollup"),
			refused: "give the schedule's when and sql - or, to pause or resume one, active"},
		{tool: "set_schedule", args: obj("database", shop, "name", "Nightly", "when", "@daily", "sql", "select 1"),
			refused: "name the schedule in small letters, digits and underscores, at most 63: nightly_rollup"},
		{tool: "set_schedule", args: obj("name", "nightly_rollup", "when", "@daily"), refused: "say which database: its id (db_...) or its name"},
		// (the database named by its name is answered by its id)
		{tool: "delete_schedule", args: obj("database", "shop", "name", "nightly_rollup"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/schedules/{schedule}", 204, ""}},
			asked: []string{"GET /v1/databases?limit=200", "DELETE " + D + "/schedules/nightly_rollup"},
			want:  `{"database":"` + shop + `","deleted":true,"schedule":"nightly_rollup"}`},
		{tool: "delete_schedule", args: obj("database", shop), refused: "say which schedule: its name, in small letters, digits and underscores"},
		{tool: "get_schedule_runs", args: obj("database", shop, "name", "nightly_rollup"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/schedules/{schedule}/runs", 200,
				`{"object":"list","data":[{"state":"ok","rows":3,"began_at":"2026-12-05T02:00:00Z","took_ms":41}]}`}},
			asked: []string{"GET " + D + "/schedules/nightly_rollup/runs"}},
		{tool: "get_schedule_runs", args: obj("database", shop, "name", "nightly rollup"),
			refused: "say which schedule: its name, in small letters, digits and underscores"},
		{tool: "run_schedule", args: obj("database", shop, "name", "nightly_rollup"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/schedules/{schedule}/run", 200, `{"state":"ok","rows":12,"began_at":"2026-12-05T10:00:00Z"}`}},
			asked: []string{"POST " + D + "/schedules/nightly_rollup/run {}"}},
		{tool: "run_schedule", args: obj("name", "nightly_rollup"), refused: "say which database: its id (db_...) or its name"},
	})
}
