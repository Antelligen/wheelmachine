package main

import "testing"

// A database's request log through wm-mcp (tools_databases_requests.go): what its own address answered, as the route gives it,
// filtered in the route's query by what the tool is told - and nothing of what it is not.

func TestDatabaseToolsRequests(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	logs := `{"object":"list","data":[{"at":"2026-12-05T10:00:00Z","method":"GET","path":"/rest/v1/orders","status":500,"ms":12,"caller":"public key"}],"next_before":41}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_request_logs", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/requests", 200, logs}},
			asked: []string{"GET " + D + "/requests"}},
		{tool: "get_request_logs", args: obj("database", "shop", "limit", 50, "status", "5xx", "path", "/rest/v1/orders", "before", 42),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/requests", 200, `{"object":"list","data":[],"next_before":null}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/requests?before=42&limit=50&path=%2Frest%2Fv1%2Forders&status=5xx"}},
		// (a 0 is not said: the route's own default stands)
		{tool: "get_request_logs", args: obj("database", shop, "limit", 0, "status", "404", "before", 0),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/requests", 200, logs}},
			asked: []string{"GET " + D + "/requests?status=404"}},
		{tool: "get_request_logs", args: obj("database", " "), refused: "say which database: its id (db_...) or its name"},
	})
}
