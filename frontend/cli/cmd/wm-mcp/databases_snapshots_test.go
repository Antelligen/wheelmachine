package main

import "testing"

// A database's snapshots through wm-mcp (tools_databases_snapshots.go): those kept, and undo_change, which brings the whole
// database back to one of them - each the route's own, its answer given on as it came and a refusal in the API's words; a
// snapshot's id that would name another route is refused before anything is asked.
func TestDatabaseToolsSnapshots(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	snapshot := "dbs_00000000000000000000000001"
	kept := `{"object":"list","data":[{"id":"` + snapshot + `","made_at":"2026-12-05T09:00:00Z","why":"sql","by":"agent",` +
		`"sql":"delete from notes -- <b> & \"é\""}]}`
	restored := `{"restored":"` + snapshot + `","object":"database_restore","before":"dbs_00000000000000000000000002",` +
		`"lost":{"since":"2026-12-05T09:00:00Z"}}`
	which := "say which snapshot to bring the database back to: its id (dbs_...), from list_snapshots"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_snapshots", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/snapshots", 200, kept}},
			asked: []string{"GET " + D + "/snapshots"}},
		// (by its name, found as the API finds it)
		{tool: "list_snapshots", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/snapshots", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/snapshots"}},
		{tool: "list_snapshots", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "undo_change", args: obj("database", shop, "snapshot", snapshot),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/snapshots/{snapshot_id}/restore", 200, restored}},
			asked: []string{"POST " + D + "/snapshots/" + snapshot + "/restore {}"}},
		{tool: "undo_change", args: obj("database", "shop", "snapshot", snapshot),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/snapshots/{snapshot_id}/restore", 200, restored}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + "/snapshots/" + snapshot + "/restore {}"}},
		{tool: "undo_change", args: obj("database", shop), refused: which},
		{tool: "undo_change", args: obj("database", shop, "snapshot", "  "), refused: which},
		{tool: "undo_change", args: obj("database", shop, "snapshot", "../keys"), refused: `"../keys" is not a snapshot id`},
		{tool: "undo_change", args: obj("snapshot", snapshot), refused: "say which database: its id (db_...) or its name"},
	})
}
