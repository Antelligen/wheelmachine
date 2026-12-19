package main

import "testing"

// A forecast through wm-mcp (tools_databases_forecast.go), as the hosted server's forecast asks it: the database's forecast
// route, sent the query and each number that is given - a nought among them, as the route reads each again and says what is
// wrong in its own words - and answered as the API answered it.
func TestDatabaseToolsForecast(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	forecast := "POST /v1/databases/{database_id}/forecast"
	sales := "SELECT day, sum(total) FROM orders GROUP BY 1"
	ahead := `{"object":"forecast","step":"1 day","season":7,"series":[{"name":null,"forecast":[{"at":"2026-12-06T00:00:00Z","value":10.5,` +
		`"low":9.5,"high":11.5}]}],"note":"<b> & é"}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "forecast", args: obj("database", "shop", "sql", sales),
			tell:  []dbTold{{forecast, 200, ahead}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/forecast {"sql":"SELECT day, sum(total) FROM orders GROUP BY 1"}`}},
		{tool: "forecast", args: obj("database", shop, "sql", sales, "horizon", 14, "confidence", 0.95, "season", 0, "history", 0),
			tell: []dbTold{{forecast, 200, ahead}},
			asked: []string{"POST " + D + `/forecast {"confidence":0.95,"history":0,"horizon":14,"season":0,` +
				`"sql":"SELECT day, sum(total) FROM orders GROUP BY 1"}`}},
		// (each number column a series of its own: sent as it is given, the route turning the query into one series a column)
		{tool: "forecast", args: obj("database", shop, "sql", "SELECT day, count(*) AS sign_ups, count(*) FILTER (WHERE trial) AS trials FROM accounts GROUP BY 1",
			"each_column", true),
			tell: []dbTold{{forecast, 200, ahead}},
			asked: []string{"POST " + D + `/forecast {"each_column":true,` +
				`"sql":"SELECT day, count(*) AS sign_ups, count(*) FILTER (WHERE trial) AS trials FROM accounts GROUP BY 1"}`}},
		{tool: "forecast", args: obj("sql", sales), refused: "say which database: its id (db_...) or its name"},
		{tool: "forecast", args: obj("database", shop), refused: "give sql: a query that answers a time and a number for each row"},
	})
}
