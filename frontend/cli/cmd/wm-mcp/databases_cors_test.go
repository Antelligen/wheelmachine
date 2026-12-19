package main

import (
	"fmt"
	"testing"
)

// The web pages that may call a database's API from a browser (tools_databases_cors.go): read, and set as a whole list - an
// empty one among them, which lets any page call - each origin as it was given, for the route to read again. No list, or one
// longer than the route takes, is put right first.
func TestDatabaseToolsCors(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	origins := `{"object":"database_cors","database":"` + shop + `","origins":["https://app.example.com"],"note":"<b> & é"}`
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("https://app%d.example.com", i)
	}
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_database_cors", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/cors", 200, origins}},
			asked: []string{"GET " + D + "/cors"}},
		{tool: "get_database_cors", args: obj("database", " "), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_database_cors", args: obj("database", shop, "origins", []string{"https://app.example.com", "http://localhost:3000"}),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/cors", 200, origins}},
			asked: []string{"PUT " + D + `/cors {"origins":["https://app.example.com","http://localhost:3000"]}`}},
		{tool: "set_database_cors", args: obj("database", "shop", "origins", []string{}),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/cors", 200, `{"object":"database_cors","database":"` + shop + `","origins":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/cors {"origins":[]}`}},
		{tool: "set_database_cors", args: obj("database", shop, "origins", many[:50]),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/cors", 200, origins}},
			asked: []string{"PUT " + D + `/cors {"origins":` + compact(many[:50]) + `}`}},
		{tool: "set_database_cors", args: obj("database", shop, "origins", nil), refused: "give origins as a list of origins; an empty list lets any origin call"},
		{tool: "set_database_cors", args: obj("database", shop), refused: "give origins as a list of origins; an empty list lets any origin call"},
		{tool: "set_database_cors", args: obj("database", shop, "origins", many), refused: "at most 50 origins are listed"},
		{tool: "set_database_cors", args: obj("origins", []string{}), refused: "say which database: its id (db_...) or its name"},
	})
}
