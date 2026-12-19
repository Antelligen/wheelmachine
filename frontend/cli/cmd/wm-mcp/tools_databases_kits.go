package main

import (
	"context"
	"net/http"
)

// A database's kits, as the hosted server's tools list them and add one: list_kits and add_kit, each made of the database's kits
// route of the public API, so that each is held to what the key may do.

// The tools of a database's kits, as the hosted server lists them.
func databaseKitsTools() []tool {
	return []tool{
		define("list_kits", "List kits",
			"The ready parts of an app a database can be given in one call - a shop, a SaaS's teams, a CRM, bookings, an app's events, a "+
				"cache - each with the tables and functions it puts in, whether it is in this database (added), and the names of it that are "+
				"taken there (taken). Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListKits)),
		define("add_kit", "Add a kit",
			"Put a ready part of an app in a database, in one call: shop (products, carts, orders that hold their stock), saas "+
				"(organisations, members and roles, invitations, plans, usage), crm (companies, contacts, deals, activities), bookings "+
				"(services, staff and their hours, never two bookings at once), events (what people do in an app, with funnels and retention) or "+
				"cache (values kept for a while by a key, counters and rate limits). Its tables have their row rules, its functions are there "+
				"and its dashboard is made - all private from the start: strangers and new users read nothing. It goes in as one migration, a "+
				"snapshot taken first (undo_change takes it out), and takes no name that is taken. Answers what it put in and what is to do "+
				"next, a line each. One that is there already is answered as it is. Needs a key that may change databases.",
			object([]string{"database", "kit"},
				pDatabase,
				`"kit":{"type":"string","enum":["shop","saas","crm","bookings","events","cache"],"description":"Which kit."}`),
			changes, onDatabases(dbAddKit)),
	}
}

type dbListKitsArgs struct {
	Database string `json:"database"`
}

func (x *dbListKitsArgs) check() error { return dbWhichDatabase(x.Database) }

func dbListKits(ctx context.Context, a *dbAPI, x *dbListKitsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodGet, path+"/kits", nil, nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbAddKitArgs struct {
	Database string `json:"database"`
	Kit      string `json:"kit"`
}

func (x *dbAddKitArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Kit == "" {
		return inputf("say which kit: shop, saas, crm, bookings or events")
	}
	return nil
}

// The route's own: it says what the kit put in, or that it is there already, and refuses a kit it does not know in its own words.
func dbAddKit(ctx context.Context, a *dbAPI, x *dbAddKitArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/kits", nil, map[string]any{"kit": x.Kit})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
