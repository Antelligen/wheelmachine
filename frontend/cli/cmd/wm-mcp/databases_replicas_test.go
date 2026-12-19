package main

import "testing"

// A database's read replicas through wm-mcp (tools_databases_replicas.go): one made through the route's own rules, waited for
// up to a minute as a fork is, and named as a fork is where a name is said; and those there are, listed as the route gives them.

func TestDatabaseToolsReplicas(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	replica := `{"id":"db_00000000000000000000000081","object":"database","name":"shop-replica-1","replica_of":"` + shop + `","state":"running"}`
	names := "a database's name is small letters, digits and single dashes, at most 40, beginning with a letter and ending with a letter or a digit"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "make_database_replica", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/replicas", 201, replica}},
			asked: []string{"POST " + D + `/replicas {"wait_s":60}`}},
		{tool: "make_database_replica", args: obj("database", "shop", "name", "shop-reads"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/replicas", 201, `{"name":"shop-reads","id":"db_00000000000000000000000082","state":"creating"}`}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/replicas {"name":"shop-reads","wait_s":60}`}},
		{tool: "make_database_replica", args: obj("database", shop, "name", "Shop Reads"), refused: names},
		{tool: "make_database_replica", args: obj("database", shop, "name", "shop--reads"), refused: names},
		{tool: "make_database_replica", args: obj("name", "shop-reads"), refused: "say which database: its id (db_...) or its name"},

		{tool: "list_database_replicas", args: obj("database", shop),
			tell: []dbTold{{"GET /v1/databases/{database_id}/replicas", 200,
				`{"object":"list","data":[{"name":"shop-replica-1","lag_bytes":0,"id":"db_00000000000000000000000081","replayed_at":"2026-12-05T10:00:00Z"}]}`}},
			asked: []string{"GET " + D + "/replicas"}},
		{tool: "list_database_replicas", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/replicas", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/replicas"}},
		{tool: "list_database_replicas", args: obj("database", ""), refused: "say which database: its id (db_...) or its name"},
	})
}
