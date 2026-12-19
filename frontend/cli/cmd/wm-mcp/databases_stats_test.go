package main

import "testing"

// What took a database's time, through wm-mcp (tools_databases_stats.go): the route's own, what to put first and how many sent
// on as they are said, its answer given on as it came and a refusal in the API's words.
func TestDatabaseToolsStats(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	stats := `{"sort":"total","object":"list","data":[{"query":"select * from orders where id = $1","calls":12,"total_ms":30.50,` +
		`"mean_ms":2.54,"max_ms":9.1,"rows":12,"cached":0.98,"role":"<app> & \"é\""}]}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "query_stats", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/query-stats", 200, stats}},
			asked: []string{"GET " + D + "/query-stats"}},
		{tool: "query_stats", args: obj("database", "shop", "sort", "mean", "limit", 5),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/query-stats", 200, `{"sort":"mean","object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/query-stats?limit=5&sort=mean"}},
		{tool: "query_stats", args: obj("sort", "calls"), refused: "say which database: its id (db_...) or its name"},
	})
}
