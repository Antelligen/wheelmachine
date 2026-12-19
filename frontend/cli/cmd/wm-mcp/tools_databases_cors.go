package main

import (
	"context"
	"net/http"
)

// The web pages that may call a database's API from a browser, as the hosted server's tools: get_database_cors and
// set_database_cors. Each is made of a route of its own with the key this server runs with, so that it is held to what that key
// may do: reading needs the scope that reads databases, setting the one that changes them and, in an organisation, someone who
// governs the database's team. Setting is an agent's own step, and its undo is setting the list back.

// The tools of the origins that may call a database, as the hosted server lists them.
func databaseCorsTools() []tool {
	return []tool{
		define("get_database_cors", "Get the origins that may call a database",
			"The web pages (origins, such as https://app.example.com) that may call a database's API from a browser. An empty list means any "+
				"origin may. Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetDatabaseCors)),
		define("set_database_cors", "Set the origins that may call a database",
			"Set the web pages (origins) that may call a database's API from a browser: each a scheme and a host, such as "+
				"https://app.example.com or http://localhost:3000, with no path and no wildcard; at most 50. The list replaces the one the "+
				"database had, and an empty list lets any origin call, which is how it is made. It reaches the database within about 10 seconds. "+
				"Setting the list back undoes it. Needs a key that may change databases; in an organisation, one of someone who governs the "+
				"database's team.",
			object([]string{"database", "origins"},
				pDatabase,
				`"origins":{"type":"array","maxItems":50,"items":{"type":"string","minLength":1},"description":"The origins that may call; an empty list for any origin."}`),
			changes, onDatabases(dbSetDatabaseCors)),
	}
}

// The most origins a database lists: the API's own rule, held here so that a longer list is put right before it is sent.
const dbCorsMost = 50

func dbGetDatabaseCors(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/cors", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbSetDatabaseCorsArgs struct {
	Database string   `json:"database"`
	Origins  []string `json:"origins"`
}

func (x *dbSetDatabaseCorsArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Origins == nil {
		return inputf("give origins as a list of origins; an empty list lets any origin call")
	}
	if len(x.Origins) > dbCorsMost {
		return inputf("at most %d origins are listed", dbCorsMost)
	}
	return nil
}

// The route's own: it reads each origin again and refuses one that is no origin.
func dbSetDatabaseCors(ctx context.Context, a *dbAPI, x *dbSetDatabaseCorsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/cors", nil, map[string]any{"origins": x.Origins})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
