package main

import (
	"encoding/json"
	"testing"
)

// A table's rows through wm-mcp (tools_databases_tables.go): read with filters, added, changed and removed by their keys - each
// the table editor's rows route, the table's names escaped in it, sent what the hosted server sends, its answer given on as it
// came and a refusal in the API's words; what a call asks held to the API's own rules before anything is asked.
func TestDatabaseToolsTables(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	R := D + "/tables/public/orders/rows"
	page := `{"columns":[{"name":"id","type":"int8"},{"name":"note","type":"text"}],"rows":[{"note":"<b> & \"é\"","id":1}],"total":1,"estimated":false}`
	filtered := "a filter is {column, op, value}, op one of eq, neq, lt, lte, gt, gte, like, ilike, in, is_null and not_null"
	valued := "the filter on total needs a value: use is_null for a null"
	keyed := "keys are 1 to 500 objects, each a row's whole primary key"
	set := "set is an object of the new values: {column: value}"
	var tablesFilters21, tablesRows501 []any
	for i := range 501 {
		if i < 21 {
			tablesFilters21 = append(tablesFilters21, obj("column", "id", "op", "neq", "value", i))
		}
		tablesRows501 = append(tablesRows501, obj("id", i))
	}
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "read_rows", args: obj("database", shop, "table", "orders"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables/{schema}/{table}/rows", 200, page}},
			asked: []string{"GET " + R}},
		// (each filter as the route takes it in its query - a string's value as its text, any other as its JSON, an object's keys in
		// the order given, and none for is_null - the names escaped in the path, and the order, how many and from where as they are
		// said)
		{tool: "read_rows", args: obj("database", "shop", "schema", "shop", "table", "a/b c", "order", "made_at.desc", "limit", 50, "offset", 100,
			"filters", []any{
				obj("column", "total", "op", "gt", "value", 10),
				obj("column", "note", "op", "ilike", "value", "%tea%"),
				obj("column", "id", "op", "in", "value", []int{1, 2}),
				obj("column", "meta", "op", "eq", "value", json.RawMessage(`{"z":1,"a":[true,null]}`)),
				obj("column", "paid_at", "op", "is_null"),
			}),
			tell: []dbTold{{"GET /v1/databases/{database_id}/tables/{schema}/{table}/rows", 200, `{"columns":[],"rows":[],"total":null,"estimated":true}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/tables/shop/a%2Fb%20c/rows?filter=total.gt.10&filter=note.ilike.%25tea%25&" +
				"filter=id.in.%5B1%2C2%5D&filter=meta.eq.%7B%22z%22%3A1%2C%22a%22%3A%5Btrue%2Cnull%5D%7D&filter=paid_at.is_null&limit=50&offset=100&order=made_at.desc"}},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "filters", []any{obj("column", "total", "op", "between", "value", 1)}), refused: filtered},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "filters", []any{obj("column", "", "op", "eq", "value", 1)}), refused: filtered},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "filters", tablesFilters21), refused: "filters are at most 20"},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "limit", 501), refused: "limit is 1 to 500"},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "limit", 0), refused: "limit is 1 to 500"},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "offset", -1), refused: "offset is 0 or more"},
		{tool: "read_rows", args: obj("database", shop, "table", "a\\b"), refused: "table must be a name of 1 to 63 characters, with no control character and no backslash"},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "schema", "a\\b"),
			refused: "schema must be a name of 1 to 63 characters, with no control character and no backslash"},
		// (a comparison with no value, or a null one, is refused: is_null is how a null is asked for)
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "filters", []any{obj("column", "total", "op", "eq")}), refused: valued},
		{tool: "read_rows", args: obj("database", shop, "table", "orders", "filters", []any{obj("column", "total", "op", "lt", "value", nil)}), refused: valued},

		{tool: "add_rows", args: obj("database", shop, "table", "orders", "rows", []any{obj("note", "tea", "id", 7)}),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/tables/{schema}/{table}/rows", 201, `{"rows":[{"note":"tea","id":7}],"count":1}`}},
			asked: []string{"POST " + R + ` {"overriding":false,"rows":[{"id":7,"note":"tea"}]}`}},
		{tool: "add_rows", args: obj("database", shop, "schema", "shop", "table", "orders", "rows", []any{obj("id", 7), obj("id", 8)}, "overriding", true),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/tables/{schema}/{table}/rows", 201, `{"rows":[{"id":7},{"id":8}],"count":2}`}},
			asked: []string{"POST " + D + `/tables/shop/orders/rows {"overriding":true,"rows":[{"id":7},{"id":8}]}`}},
		{tool: "add_rows", args: obj("database", shop, "table", "orders", "rows", []any{}), refused: "rows are 1 to 500 objects, each {column: value}"},
		{tool: "add_rows", args: obj("database", shop, "table", "orders", "rows", tablesRows501), refused: "rows are 1 to 500 objects, each {column: value}"},

		{tool: "change_rows", args: obj("database", shop, "table", "orders", "keys", []any{obj("id", 7)}, "set", obj("note", "green tea")),
			tell: []dbTold{{"PATCH /v1/databases/{database_id}/tables/{schema}/{table}/rows", 200,
				`{"rows":[{"note":"green tea","id":7}],"before":[{"note":"tea","id":7}],"count":1}`}},
			asked: []string{"PATCH " + R + ` {"keys":[{"id":7}],"set":{"note":"green tea"}}`}},
		{tool: "change_rows", args: obj("database", shop, "table", "orders", "keys", []any{}, "set", obj("note", "x")), refused: keyed},
		{tool: "change_rows", args: obj("database", shop, "table", "orders", "keys", tablesRows501, "set", obj("note", "x")), refused: keyed},
		{tool: "change_rows", args: obj("database", shop, "table", "orders", "keys", []any{obj("id", 7)}), refused: set},
		{tool: "change_rows", args: obj("database", shop, "table", "orders", "keys", []any{obj("id", 7)}, "set", []any{"note"}), refused: set},

		{tool: "remove_rows", args: obj("database", shop, "table", "orders", "keys", []any{obj("id", 7), obj("id", 8)}),
			tell: []dbTold{{"DELETE /v1/databases/{database_id}/tables/{schema}/{table}/rows", 200,
				`{"count":2,"rows":[{"note":"tea","id":7},{"note":"<b> & é","id":8}]}`}},
			asked: []string{"DELETE " + R + ` {"keys":[{"id":7},{"id":8}]}`}},
		{tool: "remove_rows", args: obj("database", shop, "table", "orders"), refused: keyed},
		{tool: "remove_rows", args: obj("table", "orders", "keys", []any{obj("id", 7)}), refused: "say which database: its id (db_...) or its name"},
	})
}
