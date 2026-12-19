package main

import (
	"strings"
	"testing"
)

// The tools that write with SQL through wm-mcp (tools_databases_sql.go): execute_sql, apply_migration, propose_migration and
// list_migrations - each its route's own, sent what the hosted server sends (confirm_destructive among it, as callers from before
// send it), its answer given on as it came, the snapshot taken first among it, and a refusal in the API's words.
func TestDatabaseToolsSQL(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	ran := `{"snapshot":"dbs_00000000000000000000000001","would_destroy":[{"table":"notes","rows":3}],"command":"DROP TABLE",` +
		`"columns":[],"rows":[]}`
	migrated := `{"version":"20261205090000","object":"migration","name":"add_orders_table","snapshot":"dbs_00000000000000000000000002"}`
	proposed := `{"result":"applied","summary":"Adds the table orders <b> & \"é\".","diff":[{"what":"table","name":"orders","change":"added"}],` +
		`"snapshot":"dbs_00000000000000000000000003"}`
	named := "name the migration in small letters, digits and underscores, at most 100: add_orders_table"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "execute_sql", args: obj("database", shop, "sql", "drop table notes"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/execute", 200, ran}},
			asked: []string{"POST " + D + `/execute {"confirm_destructive":false,"sql":"drop table notes"}`}},
		// (confirm_destructive is sent on as it is said, and an engine where one is said)
		{tool: "execute_sql", args: obj("database", "shop", "sql", "select count(*) from events", "engine", "analytics", "confirm_destructive", true),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/execute", 200, `{"columns":[{"name":"count","type":"int8"}],"rows":[[7]]}`}},
			asked: []string{"GET /v1/databases?limit=200", "POST " + D + `/execute {"confirm_destructive":true,"engine":"analytics","sql":"select count(*) from events"}`}},
		{tool: "execute_sql", args: obj("database", shop, "sql", "insert into notes values (1)", "engine", "database"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/execute", 200, `{"command":"INSERT 0 1","columns":[],"rows":[]}`}},
			asked: []string{"POST " + D + `/execute {"confirm_destructive":false,"engine":"database","sql":"insert into notes values (1)"}`}},
		// (a write's own id, sent on as it is said)
		{tool: "execute_sql", args: obj("database", shop, "sql", "insert into notes values (1)", "write_id", "0190f3a2-7c1e-7e1a-9d5b-2f6c1b8e4a10"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/execute", 200, `{"command":"INSERT 0 1","columns":[],"rows":[],"write_id":"0190f3a2-7c1e-7e1a-9d5b-2f6c1b8e4a10"}`}},
			asked: []string{"POST " + D + `/execute {"confirm_destructive":false,"sql":"insert into notes values (1)","write_id":"0190f3a2-7c1e-7e1a-9d5b-2f6c1b8e4a10"}`}},
		{tool: "execute_sql", args: obj("database", shop, "sql", "select 1", "engine", "warehouse"), refused: "engine is database or analytics"},
		{tool: "execute_sql", args: obj("database", shop, "sql", " "), refused: "give the SQL to run as sql"},
		{tool: "execute_sql", args: obj("sql", "select 1"), refused: "say which database: its id (db_...) or its name"},

		{tool: "apply_migration", args: obj("database", shop, "name", "add_orders_table", "sql", "create table orders (id bigint primary key)"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/migrations", 201, migrated}},
			asked: []string{"POST " + D + `/migrations {"confirm_destructive":false,"name":"add_orders_table","sql":"create table orders (id bigint primary key)"}`}},
		{tool: "apply_migration", args: obj("database", shop, "name", "drop_notes", "sql", "drop table notes", "confirm_destructive", true),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/migrations", 201, migrated}},
			asked: []string{"POST " + D + `/migrations {"confirm_destructive":true,"name":"drop_notes","sql":"drop table notes"}`}},
		{tool: "apply_migration", args: obj("database", shop, "name", "Add-Orders", "sql", "select 1"), refused: named},
		{tool: "apply_migration", args: obj("database", shop, "name", strings.Repeat("a", 101), "sql", "select 1"), refused: named},
		{tool: "apply_migration", args: obj("database", shop, "name", "add_orders_table", "sql", "\n"), refused: "give the SQL of the migration as sql"},
		{tool: "apply_migration", args: obj("name", "add_orders_table", "sql", "select 1"), refused: "say which database: its id (db_...) or its name"},

		{tool: "propose_migration", args: obj("database", shop, "name", "add_orders_table", "sql", "create table orders (id bigint primary key)"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/migrations/propose", 200, proposed}},
			asked: []string{"POST " + D + `/migrations/propose {"name":"add_orders_table","sql":"create table orders (id bigint primary key)"}`}},
		// (apply false stops after the try on a copy: sent on as it is said)
		{tool: "propose_migration", args: obj("database", shop, "name", "add_orders_table", "sql", "create table orders (id bigint primary key)", "apply", false),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/migrations/propose", 200, `{"result":"tried","summary":"Adds the table orders.","diff":[]}`}},
			asked: []string{"POST " + D + `/migrations/propose {"apply":false,"name":"add_orders_table","sql":"create table orders (id bigint primary key)"}`}},
		{tool: "propose_migration", args: obj("database", shop, "name", "", "sql", "select 1"), refused: named},
		{tool: "propose_migration", args: obj("database", shop, "name", "add_orders_table"), refused: "give the SQL of the migration as sql"},

		{tool: "list_migrations", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/migrations", 200, `{"object":"list","data":[{"version":"20261205090000","name":"add_orders_table"}]}`}},
			asked: []string{"GET " + D + "/migrations"}},
		{tool: "list_migrations", args: obj("database", ""), refused: "say which database: its id (db_...) or its name"},
	})
}
