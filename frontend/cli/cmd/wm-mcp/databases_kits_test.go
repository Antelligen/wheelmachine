package main

import "testing"

// A database's kits through wm-mcp (tools_databases_kits.go), as the hosted server's tools list them and add one: the kits
// route of the database, read, or sent the kit asked for - each answered as the API answered it, an answer of 201 among them,
// and add_kit refused before anything is asked where no kit is said.
func TestDatabaseToolsKits(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_kits", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/kits", 200, `{"object":"list","data":[{"name":"shop","title":"A shop",` +
				`"tables":["products","carts","orders"],"added":false,"taken":[],"about":"<b> & é"}]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/kits"}},
		{tool: "list_kits", args: obj(), refused: "say which database: its id (db_...) or its name"},

		{tool: "add_kit", args: obj("database", shop, "kit", "bookings"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/kits", 201, `{"object":"kit_added","kit":"bookings","snapshot":"dbs_00000000000000000000000001",` +
				`"added":["table services","table staff"],"next":["Open its dashboard: <b> & é"]}`}},
			asked: []string{"POST " + D + `/kits {"kit":"bookings"}`}},
		{tool: "add_kit", args: obj("database", shop), refused: "say which kit: shop, saas, crm, bookings or events"},
		{tool: "add_kit", args: obj("kit", "shop"), refused: "say which database: its id (db_...) or its name"},
	})
}
