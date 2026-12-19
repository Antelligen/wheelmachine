package main

import "testing"

// What a database shares with other accounts, and what other accounts share with the key's, through wm-mcp
// (tools_databases_shares.go), against the stand-in API: each list as it came; and SQL that reads a share, sent to the share's own
// route once its id has a share's id's shape - anything else is refused before anything is asked.
func TestDatabaseToolsShares(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	share := "dsh_00000000000000000000000001"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_database_shares", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/shares", 200, `{"object":"list","data":[{"object":"database_share","id":"` + share + `",` +
				`"name":"partners","tables":["public.orders"],"with":{"name":"Other & Co","account":"acc_other"},"reads":3}]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/shares"}},
		{tool: "list_database_shares", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "list_shares", args: obj(),
			tell: []dbTold{{"GET /v1/databases/shared", 200, `{"object":"list","data":[{"object":"share","id":"` + share + `","name":"partners",` +
				`"from":{"name":"Other & Co","account":"acc_other"},"database":"shop","tables":["public.orders"]}]}`}},
			asked: []string{"GET /v1/databases/shared"}},
		{tool: "query_share", args: obj("share", share, "sql", "SELECT * FROM public.orders WHERE total > 0 LIMIT 10"),
			tell:  []dbTold{{"POST /v1/databases/shared/{share_id}/sql", 200, `{"columns":[{"name":"id","type":"int8"}],"rows":[[1]],"truncated":false}`}},
			asked: []string{"POST /v1/databases/shared/" + share + `/sql {"sql":"SELECT * FROM public.orders WHERE total > 0 LIMIT 10"}`}},
		{tool: "query_share", args: obj("share", "dsh_partners", "sql", "SELECT 1"),
			refused: "share is a share's id, dsh_ and 26 letters and digits, as list_shares gives it"},
		{tool: "query_share", args: obj("share", "dsh_0000000000000000000000000A", "sql", "SELECT 1"),
			refused: "share is a share's id, dsh_ and 26 letters and digits, as list_shares gives it"},
		{tool: "query_share", args: obj("share", "dsh_000000000000000000000/../1", "sql", "SELECT 1"),
			refused: "share is a share's id, dsh_ and 26 letters and digits, as list_shares gives it"},
		// (nor one of letters the API's ids never hold - i, l, o and u - which the hosted server refuses as it does any other)
		{tool: "query_share", args: obj("share", "dsh_0000000000000000000000ilou", "sql", "SELECT 1"),
			refused: "share is a share's id, dsh_ and 26 letters and digits, as list_shares gives it"},
		{tool: "query_share", args: obj("share", share), refused: "give sql: SQL that reads the share's tables"},
	})
}
