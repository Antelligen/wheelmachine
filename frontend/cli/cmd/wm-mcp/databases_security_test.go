package main

import "testing"

// A database's security check through wm-mcp (tools_databases_security.go), against the stand-in API: what the route finds, each
// risk with its reason and its fix as it came, and an empty list where it finds nothing; no fix is run.
func TestDatabaseToolsSecurity(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "check_database_security", args: obj("database", shop),
			tell: []dbTold{{"GET /v1/databases/{database_id}/security", 200, `{"object":"list","data":[{"risk":"rls_off","table":"public.orders",` +
				`"reason":"anyone with the public key reads every row <and> changes it","fix":"alter table public.orders enable row level security;"}]}`}},
			asked: []string{"GET " + D + "/security"}},
		{tool: "check_database_security", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/security", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/security"}},
		{tool: "check_database_security", args: obj("database", "\t"), refused: "say which database: its id (db_...) or its name"},
	})
}
