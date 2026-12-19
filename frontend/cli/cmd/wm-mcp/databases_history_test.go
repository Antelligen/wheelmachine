package main

import "testing"

// A database's history through wm-mcp (tools_databases_history.go), as the hosted server's tools read it and bring a database
// back: get_history reads the window it can be brought back over, and restore_to_moment sends the moment as it is said, the
// spaces around it taken off - each answered as the API answered it, and refused before anything is asked where no moment, or
// no database, is said.
func TestDatabaseToolsHistory(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_history", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/history", 200, `{"object":"database_history","kept":true,"from":"2026-11-28T09:00:00Z",` +
				`"to":"2026-12-05T08:59:58Z","copies":[],"saved_at":"2026-12-05T08:59:58Z","fault":"<b> & é"}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/history"}},
		{tool: "get_history", args: obj("database", ""), refused: "say which database: its id (db_...) or its name"},

		{tool: "restore_to_moment", args: obj("database", shop, "to", " 2026-11-30T08:00:00Z\n"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/history/restore", 200, `{"object":"database_restore","to":"2026-11-30T08:00:00Z",` +
				`"before":"dbs_00000000000000000000000001","lost":{"since":"2026-11-30T08:00:00Z","said":"<b> & é"}}`}},
			asked: []string{"POST " + D + `/history/restore {"to":"2026-11-30T08:00:00Z"}`}},
		{tool: "restore_to_moment", args: obj("database", shop, "to", " \t"),
			refused: "say the moment to bring the database back to (to), as 2026-11-30T08:00:00Z: get_history says which moments it can be"},
		{tool: "restore_to_moment", args: obj("to", "2026-11-30T08:00:00Z"), refused: "say which database: its id (db_...) or its name"},
	})
}
