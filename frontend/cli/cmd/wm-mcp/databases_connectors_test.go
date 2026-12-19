package main

import (
	"strings"
	"testing"
)

// A database's connectors through wm-mcp (tools_databases_connectors.go), as the hosted server's tools make them: listed; added -
// kind always sent, replace where it is true, the table, the token, the secret, a WhatsApp number's ids and a live copy's source, its
// tables and its schema where they are said, signed where it is said, false among them
// - a step held for the person's OK answered with where it waits; removed by an id as the API makes them, its nothing said in the
// tool's own words. A connector named by anything but such an id is refused before its route is asked; the senders' words in an
// answer come through as the API said them.
func TestDatabaseToolsConnectors(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	cn := "cn_00000000000000000000000001"
	listed := `{"object":"list","data":[{"id":"` + cn + `","kind":"telegram","table":"public.telegram_messages","state":"on","received":3,` +
		`"last_error":"<b> & \"é\""}]}`
	added := `{"object":"connector","id":"` + cn + `","kind":"webhook","table":"public.webhook_events","state":"on",` +
		`"address":"https://shop.example/v1/inbound/made-up","secret":"made-up"}`
	request := `{"object":"request","id":"rq_00000000000000000000000004","kind":"database","state":"waiting","database":"` + shop +
		`","call":{"tool":"add_connector"}}`
	note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request rq_00000000000000000000000004 waits for them to approve or decline it with one press: " +
		"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
		"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
	which := "say which connector: its id (cn_...)"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_connectors", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/connectors", 200, listed}},
			asked: []string{"GET " + D + "/connectors"}},
		{tool: "list_connectors", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/connectors", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/connectors"}},
		{tool: "list_connectors", args: obj(), refused: "say which database: its id (db_...) or its name"},

		{tool: "add_connector", args: obj("database", shop, "kind", "webhook"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/connectors", 201, added}},
			asked: []string{"POST " + D + `/connectors {"kind":"webhook"}`}},
		{tool: "add_connector", args: obj("database", shop, "kind", "webhook", "table", "app.calls", "secret", "whsec_made_up", "signed", false),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/connectors", 201, added}},
			asked: []string{"POST " + D + `/connectors {"kind":"webhook","secret":"whsec_made_up","signed":false,"table":"app.calls"}`}},
		{tool: "add_connector", args: obj("database", shop, "kind", "telegram", "token", "123:made-up", "replace", true),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/connectors", 202, request}},
			asked: []string{"POST " + D + `/connectors {"kind":"telegram","replace":true,"token":"123:made-up"}`, "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
		{tool: "add_connector", args: obj("database", shop, "kind", "whatsapp", "token", "EAAmadeup", "secret", "app-made-up",
			"phone_number_id", "100000000000001", "business_account_id", "200000000000002"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/connectors", 201, added}},
			asked: []string{"POST " + D + `/connectors {"business_account_id":"200000000000002","kind":"whatsapp",` +
				`"phone_number_id":"100000000000001","secret":"app-made-up","token":"EAAmadeup"}`}},
		{tool: "add_connector", args: obj("database", shop, "kind", "postgres", "url", "postgresql://copier:made-up@db.example.com:5432/shop",
			"tables", []any{"public.orders", "items"}, "schema", "copied"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/connectors", 201, added}},
			asked: []string{"POST " + D + `/connectors {"kind":"postgres","schema":"copied","tables":["public.orders","items"],` +
				`"url":"postgresql://copier:made-up@db.example.com:5432/shop"}`}},
		{tool: "add_connector", args: obj("database", shop, "kind", "mysql", "url", "mysql://copier:made-up@db.example.com:3306/shop",
			"ca", "-----BEGIN CERTIFICATE-----\nmade-up\n-----END CERTIFICATE-----\n"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/connectors", 201, added}},
			asked: []string{"POST " + D + `/connectors {"ca":"-----BEGIN CERTIFICATE-----\nmade-up\n-----END CERTIFICATE-----\n",` +
				`"kind":"mysql","url":"mysql://copier:made-up@db.example.com:3306/shop"}`}},
		{tool: "add_connector", args: obj("kind", "telegram"), refused: "say which database: its id (db_...) or its name"},

		{tool: "remove_connector", args: obj("database", shop, "connector", cn),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/connectors/{connector_id}", 204, ""}},
			asked: []string{"DELETE " + D + "/connectors/" + cn},
			want:  `{"connector":"` + cn + `","removed":true}`},
		{tool: "remove_connector", args: obj("database", shop), refused: which},
		{tool: "remove_connector", args: obj("database", shop, "connector", "cn_0000000000000000000000/../"), refused: which},
		{tool: "remove_connector", args: obj("database", shop, "connector", "wh_00000000000000000000000001"), refused: which},
		{tool: "remove_connector", args: obj("connector", cn), refused: "say which database: its id (db_...) or its name"},
	})
}
