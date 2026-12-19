package main

import (
	"strings"
	"testing"
)

// Asking a database in words (tools_databases_ask.go): the question goes to the database's own route as it was asked, and what the
// route answers - the SQL it ran, what that reads, and its result - comes back as it came. A question too long for the route, or
// none, is put right before anything is asked.
func TestDatabaseToolsAsk(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	answer := `{"sql":"SELECT count(*) FROM orders","reads":"How many orders there are <b> & é.","columns":[{"name":"count","type":"int8"}],` +
		`"rows":[[3]],"truncated":false}`
	longest := strings.Repeat("a", 2000)
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "ask_database", args: obj("database", shop, "question", "How many orders are there?"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/ask", 200, answer}},
			asked: []string{"POST " + D + `/ask {"question":"How many orders are there?"}`}},
		// (by its name, found as the API finds it; and a question of the most bytes there may be, asked as it is)
		{tool: "ask_database", args: obj("database", "shop", "question", longest),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/ask", 200, answer}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/ask {"question":"` + longest + `"}`}},
		{tool: "ask_database", args: obj("database", shop, "question", " "), refused: "give the question to ask as question"},
		{tool: "ask_database", args: obj("database", shop, "question", strings.Repeat("é", 1001)), refused: "a question is at most 2000 bytes"},
		{tool: "ask_database", args: obj("question", "How many orders are there?"), refused: "say which database: its id (db_...) or its name"},
	})
}
