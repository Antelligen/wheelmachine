package main

import "testing"

// A database's sandboxes through wm-mcp (tools_databases_sandboxes.go), against the stand-in API: a sandbox is made through its
// database's own route, waited for as long as the hosted server waits for one, with what it is for in one line where that is
// said; and its changes are read, and put back, through the sandbox's own routes - the apply with no body, as the hosted server
// asks it.
func TestDatabaseToolsSandboxes(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	sandbox := f.AddDatabase("shop-sandbox")
	S := "/v1/databases/" + sandbox
	made := `{"object":"database_sandbox","id":"` + sandbox + `","of":"` + shop + `","database":{"name":"shop-sandbox","state":"running"}}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "create_database_sandbox", args: obj("database", "shop", "doing", "  try an index on orders\t"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sandboxes", 201, made}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/sandboxes {"doing":"try an index on orders","wait_s":30}`}},
		// (what it is for, said as nothing, is not sent)
		{tool: "create_database_sandbox", args: obj("database", shop, "doing", " "),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sandboxes", 201, `{"object":"database_sandbox","id":"` + sandbox + `","database":{"state":"creating"}}`}},
			asked: []string{"POST " + D + `/sandboxes {"wait_s":30}`}},
		{tool: "create_database_sandbox", args: obj("doing", "try an index"), refused: "say which database: its id (db_...) or its name"},
		{tool: "database_sandbox_changes", args: obj("database", "shop-sandbox"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/changes", 200, `{"object":"database_changes","data":[{"sql":"create index on orders (total)",` +
				`"command":"CREATE INDEX","rows":0,"by":"agent"}],"said":"create index on orders (total);","complete":true}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + S + "/changes"}},
		{tool: "database_sandbox_changes", args: obj(),
			refused: "say which sandbox: its own database's id (db_...) or its name, as create_database_sandbox answered it"},
		{tool: "apply_database_sandbox", args: obj("database", sandbox),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/apply", 201, `{"applied":true,"migration":{"snapshot":"snap_1","id":"mig_1"},"database":"` + shop + `"}`}},
			asked: []string{"POST " + S + "/apply"}},
		{tool: "apply_database_sandbox", args: obj("database", sandbox),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/apply", 200, `{"applied":false,"error":{"sqlstate":"23505","message":"duplicate key value"}}`}},
			asked: []string{"POST " + S + "/apply"}},
		{tool: "apply_database_sandbox", args: obj("database", " "),
			refused: "say which sandbox: its own database's id (db_...) or its name, as create_database_sandbox answered it"},
	})
}
