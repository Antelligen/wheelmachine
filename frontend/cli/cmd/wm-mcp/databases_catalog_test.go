package main

import "testing"

// A database's catalog (tools_databases_catalog.go): read a page at a time, from where the page before ended; and one table's
// changed, each field given sent as it came - a null as a null, which takes a description or an owner away - and each left out
// kept, the table's names escaped in the route. A change of nothing, or a name no table could have, is put right first.
func TestDatabaseToolsCatalog(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	catalog := `{"object":"catalog","data":[{"schema":"public","name":"orders","description":"<b> & é","owner":null,"tags":["pii"],` +
		`"columns":[{"name":"email","mask":"email","tags":["email"]}]}],"found":[{"schema":"public","table":"orders","column":"email"}],"next":"public.orders"}`
	table := `{"schema":"public","name":"orders","description":null,"tags":["pii","email"],"undo":{"description":"What it held <b> & é"}}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_catalog", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/catalog", 200, catalog}},
			asked: []string{"GET " + D + "/catalog"}},
		{tool: "get_catalog", args: obj("database", "shop", "after", "public.orders", "limit", 2),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/catalog", 200, `{"object":"catalog","data":[],"found":[],"next":null}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/catalog?after=public.orders&limit=2"}},
		{tool: "get_catalog", args: obj("database", shop, "limit", 500),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/catalog", 200, catalog}},
			asked: []string{"GET " + D + "/catalog?limit=500"}},
		{tool: "get_catalog", args: obj("database", shop, "limit", 501), refused: "limit is 1 to 500"},
		{tool: "get_catalog", args: obj("database", shop, "limit", 0), refused: "limit is 1 to 500"},
		{tool: "get_catalog", args: obj("limit", 5), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_catalog", args: obj("database", shop, "table", "orders", "description", nil, "tags", []string{"pii", "email"},
			"columns", obj("email", obj("mask", "hash", "tags", []string{"pii"}))),
			tell: []dbTold{{"PATCH /v1/databases/{database_id}/catalog/{schema}/{table}", 200, table}},
			asked: []string{"PATCH " + D + `/catalog/public/orders {"columns":{"email":{"mask":"hash","tags":["pii"]}},"description":null,` +
				`"tags":["pii","email"]}`}},
		{tool: "set_catalog", args: obj("database", "shop", "schema", "app", "table", "events log", "owner", "usr_00000000000000000000000001",
			"description", "What happened <b> & é"),
			tell: []dbTold{{"PATCH /v1/databases/{database_id}/catalog/{schema}/{table}", 200, table}},
			asked: []string{"GET /v1/databases?limit=200",
				"PATCH " + D + `/catalog/app/events%20log {"description":"What happened <b> & é","owner":"usr_00000000000000000000000001"}`}},
		{tool: "set_catalog", args: obj("database", shop, "table", "orders", "owner", nil),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}/catalog/{schema}/{table}", 200, table}},
			asked: []string{"PATCH " + D + `/catalog/public/orders {"owner":null}`}},
		{tool: "set_catalog", args: obj("database", shop, "table", "orders"), refused: "say what changes: description, owner, tags or columns"},
		{tool: "set_catalog", args: obj("database", shop, "table", `or\ders`, "tags", []string{"pii"}),
			refused: "table must be a name of 1 to 63 characters, with no control character and no backslash"},
		{tool: "set_catalog", args: obj("database", shop, "schema", `a\b`, "table", "orders", "tags", []string{"pii"}),
			refused: "schema must be a name of 1 to 63 characters, with no control character and no backslash"},
		{tool: "set_catalog", args: obj("table", "orders", "tags", []string{"pii"}), refused: "say which database: its id (db_...) or its name"},
	})
}
