package main

import "testing"

// A table's own embeddings through wm-mcp (tools_databases_embeddings.go), as the hosted server's tools make them: turned on by
// their route's PUT, the column they are kept in sent only where it is named; turned off by its DELETE, with nothing sent; read
// as they stand; and the table searched by meaning, its limit sent only where it is given - each answered as the API answered
// it, and each refused before anything is asked where the arguments are not whole.
func TestDatabaseToolsEmbeddings(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	embeddings := "/v1/databases/{database_id}/tables/{schema}/{table}/embeddings"
	docs := `{"object":"table_embeddings","table":"docs","schema":"public","on":true,"from":["title","body"],"column":"embedding",` +
		`"model":"text-embedding-3-small","waiting":40,"done":0,"error":"<b> & é"}`
	nearest := `{"columns":[{"name":"id","type":"int8"},{"name":"body","type":"text"},{"name":"similarity","type":"float8"}],` +
		`"rows":[[7,"<b> & é",0.91]],"truncated":false,"command":"SELECT 1"}`
	runDatabaseCases(t, f, s, []dbCase{
		// (a database named: found first; a table's schema is public where none is said)
		{tool: "set_table_embeddings", args: obj("database", "shop", "table", "docs", "on", true, "from", []string{"title", "body"}),
			tell:  []dbTold{{"PUT " + embeddings, 200, docs}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/tables/public/docs/embeddings {"from":["title","body"]}`}},
		// (the column named, and the names escaped in the route whatever they hold)
		{tool: "set_table_embeddings", args: obj("database", shop, "schema", "kb", "table", "a/b c", "on", true, "from", []string{"body"}, "column", "vec"),
			tell:  []dbTold{{"PUT " + embeddings, 200, `{"object":"table_embeddings","table":"a/b c","schema":"kb","on":true,"column":"vec"}`}},
			asked: []string{"PUT " + D + `/tables/kb/a%2Fb%20c/embeddings {"column":"vec","from":["body"]}`}},
		// (off: the route's DELETE, with nothing sent - the columns given with it are not asked)
		{tool: "set_table_embeddings", args: obj("database", shop, "table", "docs", "on", false, "from", []string{"body"}),
			tell:  []dbTold{{"DELETE " + embeddings, 200, `{"object":"table_embeddings","table":"docs","on":false,"done":40}`}},
			asked: []string{"DELETE " + D + "/tables/public/docs/embeddings"}},
		{tool: "set_table_embeddings", args: obj("table", "docs", "on", true, "from", []string{"body"}),
			refused: "say which database: its id (db_...) or its name"},
		{tool: "set_table_embeddings", args: obj("database", shop, "on", true, "from", []string{"body"}), refused: "name the table"},
		{tool: "set_table_embeddings", args: obj("database", shop, "table", "docs"), refused: "say on: true or false"},
		{tool: "set_table_embeddings", args: obj("database", shop, "table", "docs", "on", true, "from", []string{}),
			refused: "name the columns whose words are embedded (from)"},

		{tool: "get_table_embeddings", args: obj("database", shop, "table", "docs"),
			tell:  []dbTold{{"GET " + embeddings, 200, docs}},
			asked: []string{"GET " + D + "/tables/public/docs/embeddings"}},
		{tool: "get_table_embeddings", args: obj("database", shop, "schema", "kb"), refused: "name the table"},

		{tool: "search_table", args: obj("database", shop, "table", "docs", "text", "green tea"),
			tell:  []dbTold{{"POST " + embeddings + "/search", 200, nearest}},
			asked: []string{"POST " + D + `/tables/public/docs/embeddings/search {"text":"green tea"}`}},
		{tool: "search_table", args: obj("database", "shop", "schema", "kb", "table", "docs", "text", "green tea", "limit", 3),
			tell:  []dbTold{{"POST " + embeddings + "/search", 200, nearest}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/tables/kb/docs/embeddings/search {"limit":3,"text":"green tea"}`}},
		{tool: "search_table", args: obj("database", shop, "table", "docs"), refused: "give the words to search by (text)"},
	})
}
