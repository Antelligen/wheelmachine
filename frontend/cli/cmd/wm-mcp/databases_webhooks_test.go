package main

import "testing"

// A database's webhooks through wm-mcp (tools_databases_webhooks.go), read alone - what each watches and calls, and a webhook's last
// calls - each the route's own, its answer given on as it came and a refusal in the API's words; a webhook named by anything but
// an id as the API makes them is refused before its route is asked.
func TestDatabaseToolsWebhooks(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	hook := "wh_00000000000000000000000001"
	hooks := `{"object":"list","data":[{"id":"` + hook + `","table":"orders","events":["insert","update"],` +
		`"url":"https://hooks.example.com/orders?a=1&b=<2>","last":{"status":200}}]}`
	calls := `{"object":"list","data":[{"at":"2026-12-05T09:00:00Z","status":null,"why":"no answer from <the address> & \"é\""}]}`
	which := "say which webhook: its id (wh_...), as list_webhooks gives it"
	notOne := "that is not a webhook's id: one is wh_ and 26 small letters and digits, as list_webhooks gives it"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_webhooks", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/webhooks", 200, hooks}},
			asked: []string{"GET " + D + "/webhooks"}},
		{tool: "list_webhooks", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", hook),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/webhooks/{webhook_id}/calls", 200, calls}},
			asked: []string{"GET " + D + "/webhooks/" + hook + "/calls"}},
		{tool: "get_webhook_calls", args: obj("database", "shop", "webhook", hook),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/webhooks/{webhook_id}/calls", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/webhooks/" + hook + "/calls"}},
		{tool: "get_webhook_calls", args: obj("database", shop), refused: which},
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", " "), refused: which},
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", "orders-hook"), refused: notOne},
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", "wh_0000000000000000000000000A"), refused: notOne},
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", "wh_0000000000000000000000/../"), refused: notOne},
		// (nor one of letters the API's ids never hold - i, l, o and u - which the hosted server refuses as it does any other)
		{tool: "get_webhook_calls", args: obj("database", shop, "webhook", "wh_0000000000000000000000ilou"), refused: notOne},
		{tool: "get_webhook_calls", args: obj("webhook", hook), refused: "say which database: its id (db_...) or its name"},
	})
}
