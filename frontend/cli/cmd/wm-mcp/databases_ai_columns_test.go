package main

import "testing"

// A table's AI columns through wm-mcp (tools_databases_ai_columns.go), as the hosted server's tools make them: one turned on by
// its route's PUT, with only the words given sent and the names escaped in the route; turned off by its DELETE, with nothing
// sent; read one at a time or all of a database's at once - each answered as the API answered it, and each refused before
// anything is asked where the arguments are not whole.
func TestDatabaseToolsAIColumns(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	column := "/v1/databases/{database_id}/tables/{schema}/{table}/ai-columns/{column}"
	mood := `{"object":"ai_column","table":"reviews","schema":"public","column":"mood","on":true,"prompt":"Is this review positive, negative or neutral? {body}",` +
		`"from":["body"],"model":"claude-sonnet-5-5","choices":null,"waiting":3,"done":0,"error":"<b> & é"}`
	runDatabaseCases(t, f, s, []dbCase{
		// (a database named: found first; a table's schema is public where none is said)
		{tool: "set_ai_column", args: obj("database", "shop", "table", "reviews", "column", "mood", "on", true,
			"prompt", "Is this review positive, negative or neutral? {body}"),
			tell: []dbTold{{"PUT " + column, 200, mood}},
			asked: []string{"GET /v1/databases?limit=200",
				"PUT " + D + `/tables/public/reviews/ai-columns/mood {"prompt":"Is this review positive, negative or neutral? {body}"}`}},
		// (every word given: each sent, and the names escaped in the route whatever they hold)
		{tool: "set_ai_column", args: obj("database", shop, "schema", "app", "table", "a/b c", "column", "my mood", "on", true, "prompt", "Mood? {body}",
			"model", "claude-haiku-5-5", "choices", []string{"good", "bad"}, "again", true),
			tell:  []dbTold{{"PUT " + column, 200, `{"object":"ai_column","table":"a/b c","schema":"app","column":"my mood","on":true}`}},
			asked: []string{"PUT " + D + `/tables/app/a%2Fb%20c/ai-columns/my%20mood {"again":true,"choices":["good","bad"],"model":"claude-haiku-5-5","prompt":"Mood? {body}"}`}},
		// (no choices, and again false: neither is sent)
		{tool: "set_ai_column", args: obj("database", shop, "table", "reviews", "column", "mood", "on", true, "prompt", "Mood? {body}",
			"choices", []string{}, "again", false),
			tell:  []dbTold{{"PUT " + column, 200, mood}},
			asked: []string{"PUT " + D + `/tables/public/reviews/ai-columns/mood {"prompt":"Mood? {body}"}`}},
		// (off: the route's DELETE, with nothing sent - a prompt given with it is not asked)
		{tool: "set_ai_column", args: obj("database", shop, "table", "reviews", "column", "mood", "on", false, "prompt", "Mood? {body}"),
			tell:  []dbTold{{"DELETE " + column, 200, `{"object":"ai_column","table":"reviews","column":"mood","on":false,"done":12}`}},
			asked: []string{"DELETE " + D + "/tables/public/reviews/ai-columns/mood"}},
		{tool: "set_ai_column", args: obj("table", "reviews", "column", "mood", "on", true, "prompt", "Mood? {body}"),
			refused: "say which database: its id (db_...) or its name"},
		{tool: "set_ai_column", args: obj("database", shop, "column", "mood", "on", true, "prompt", "Mood? {body}"), refused: "name the table"},
		{tool: "set_ai_column", args: obj("database", shop, "table", "reviews", "on", true, "prompt", "Mood? {body}"),
			refused: "name the column the answers are kept in"},
		{tool: "set_ai_column", args: obj("database", shop, "table", "reviews", "column", "mood"), refused: "say on: true or false"},
		{tool: "set_ai_column", args: obj("database", shop, "table", "reviews", "column", "mood", "on", true),
			refused: "give the words each row is asked with (prompt), naming its columns in braces, such as {body}"},

		{tool: "get_ai_column", args: obj("database", shop, "table", "reviews", "column", "mood"),
			tell:  []dbTold{{"GET " + column, 200, mood}},
			asked: []string{"GET " + D + "/tables/public/reviews/ai-columns/mood"}},
		{tool: "get_ai_column", args: obj("database", "shop", "schema", "app", "table", "reviews", "column", "mood"),
			tell:  []dbTold{{"GET " + column, 200, `{"object":"ai_column","table":"reviews","schema":"app","on":false,"waiting":null}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/tables/app/reviews/ai-columns/mood"}},
		{tool: "get_ai_column", args: obj("database", shop, "column", "mood"), refused: "name the table"},
		{tool: "get_ai_column", args: obj("database", shop, "table", "reviews"), refused: "name the column the answers are kept in"},

		{tool: "list_ai_columns", args: obj("database", shop),
			tell: []dbTold{{"GET /v1/databases/{database_id}/ai-columns", 200, `{"object":"list","data":[{"table":"reviews","column":"mood",` +
				`"prompt":"Mood? {body}","model":"claude-sonnet-5-5","done":12,"error":"<b> & é"}]}`}},
			asked: []string{"GET " + D + "/ai-columns"}},
		{tool: "list_ai_columns", args: obj("database", " "), refused: "say which database: its id (db_...) or its name"},
	})
}
