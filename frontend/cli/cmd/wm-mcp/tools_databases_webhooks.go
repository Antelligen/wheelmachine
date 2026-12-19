package main

import (
	"context"
	"strings"
)

// A database's webhooks, as the hosted server's tools of them: an agent reads them - what each watches, where it calls, its last
// call's answer - and a webhook's last calls, each through its route of the public API. Making one, or taking one away, is a
// person's step, signed in: a webhook sends the database's rows anywhere, so no tool here makes one, and the routes refuse an
// agent's call to.

// The tools of a database's webhooks, as the hosted server lists them.
func databaseWebhooksTools() []tool {
	return []tool{
		define("list_webhooks", "List a database's webhooks",
			"A database's webhooks: the table and changes each watches, the https address it calls, and its last call's answer. Making or "+
				"taking one away is the person's step, in the dashboard: ask them.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListWebhooks)),
		define("get_webhook_calls", "Read a webhook's last calls",
			"A webhook's last 20 calls, the newest first: when each was asked, and its address's answer - a status, or why it was not "+
				"reached.",
			object([]string{"database", "webhook"},
				pDatabase,
				`"webhook":{"type":"string","description":"The webhook's id (wh_...)."}`),
			reads, onDatabases(dbGetWebhookCalls)),
	}
}

// What a webhook's id begins with, as the API makes them.
const dbWebhookPrefix = "wh_"

func dbListWebhooks(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/webhooks", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbWebhookArgs struct {
	Database string `json:"database"`
	Webhook  string `json:"webhook"`
}

func (x *dbWebhookArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

// The webhook goes in the route by its id alone, held to the shape of one, so that nothing given names another route.
func dbGetWebhookCalls(ctx context.Context, a *dbAPI, x *dbWebhookArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if !dbValidID(x.Webhook, dbWebhookPrefix) {
		// (an id given that is not one is said so, rather than asked for again, as the hosted server says it)
		if strings.TrimSpace(x.Webhook) != "" {
			return nil, inputf("that is not a webhook's id: one is wh_ and 26 small letters and digits, as list_webhooks gives it")
		}
		return nil, inputf("say which webhook: its id (wh_...), as list_webhooks gives it")
	}
	raw, err := a.get(ctx, path+"/webhooks/"+x.Webhook+"/calls", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
