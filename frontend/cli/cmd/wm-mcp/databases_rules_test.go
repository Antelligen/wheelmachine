package main

import (
	"strings"
	"testing"
)

// A database's rules through wm-mcp (tools_databases_rules.go), against the stand-in API: each tool asks the rules' own route as the
// hosted server's does and gives back what the API answered as it came; add_rule sends everyone only where it is said; remove_rule
// answers which rule of which database it took out; and a rule's name that is not one is refused before anything is asked.
func TestDatabaseToolsRules(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	rule := `{"name":"no_negative_totals","sql":"select id, total from orders where total < 0","everyone":false,"by":"agent",` +
		`"check":{"result":"held","at":"2026-12-05T10:00:00Z"}}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_rules", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/rules", 200, `{"object":"list","database":"` + shop + `","data":[` + rule + `]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/rules"}},
		{tool: "list_rules", args: obj("database", " "), refused: "say which database: its id (db_...) or its name"},
		{tool: "add_rule", args: obj("database", shop, "name", "no_negative_totals", "sql", "select id, total from orders where total < 0", "everyone", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/rules/{rule}", 201, rule}},
			asked: []string{"PUT " + D + `/rules/no_negative_totals {"everyone":true,"sql":"select id, total from orders where total < 0"}`}},
		{tool: "add_rule", args: obj("database", shop, "name", "no_negative_totals", "sql", "select id from orders where total < 0", "everyone", false),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/rules/{rule}", 200, rule}},
			asked: []string{"PUT " + D + `/rules/no_negative_totals {"everyone":false,"sql":"select id from orders where total < 0"}`}},
		// (everyone left out is not sent: a change keeps whom the rule holds)
		{tool: "add_rule", args: obj("database", shop, "name", "no_negative_totals", "sql", "select id from orders where total < 0"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/rules/{rule}", 200, rule}},
			asked: []string{"PUT " + D + `/rules/no_negative_totals {"sql":"select id from orders where total < 0"}`}},
		{tool: "add_rule", args: obj("database", shop, "name", "No-Negatives", "sql", "select 1"),
			refused: "name the rule in small letters, digits and underscores, at most 63: no_negative_totals"},
		{tool: "add_rule", args: obj("database", shop, "name", strings.Repeat("a", 64), "sql", "select 1"),
			refused: "name the rule in small letters, digits and underscores, at most 63: no_negative_totals"},
		{tool: "add_rule", args: obj("database", shop, "name", "no_negative_totals", "sql", " \n"),
			refused: "give the rule's SELECT as sql: the rows it returns are what breaks the rule"},
		{tool: "add_rule", args: obj("name", "no_negative_totals", "sql", "select 1"), refused: "say which database: its id (db_...) or its name"},
		// (the database named by its name is answered by its id)
		{tool: "remove_rule", args: obj("database", "shop", "name", "no_negative_totals"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/rules/{rule}", 204, ""}},
			asked: []string{"GET /v1/databases?limit=200", "DELETE " + D + "/rules/no_negative_totals"},
			want:  `{"database":"` + shop + `","removed":true,"rule":"no_negative_totals"}`},
		{tool: "remove_rule", args: obj("database", shop, "name", "../tables"), refused: "say which rule: its name, in small letters, digits and underscores"},
		{tool: "remove_rule", args: obj("database", shop), refused: "say which rule: its name, in small letters, digits and underscores"},
		{tool: "check_rules", args: obj("database", shop),
			tell: []dbTold{{"POST /v1/databases/{database_id}/rules/check", 200,
				`{"object":"database_rules_check","held":false,"data":[{"name":"no_negative_totals","result":"broke","rows":[{"total":-5,"id":7}]}]}`}},
			asked: []string{"POST " + D + "/rules/check {}"}},
		{tool: "check_rules", args: obj(), refused: "say which database: its id (db_...) or its name"},
	})
}
