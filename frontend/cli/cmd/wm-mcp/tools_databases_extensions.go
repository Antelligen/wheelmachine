package main

import (
	"context"
	"regexp"
	"strings"
)

// An extension of a database turned on or off, as the hosted server's set_extension does it beside list_extensions: an agent turns
// one on or off as a person does, through the extension's own route of the public API - PostGIS, GraphQL and query statistics are
// turned on by the service within 15 seconds, the others at once - and turns it back the same way, which is its own undo.

// The tool that turns a database's extensions on and off, as the hosted server lists it.
func databaseExtensionsTools() []tool {
	return []tool{
		define("set_extension", "Turn an extension on or off",
			"Turns one of a database's extensions on or off, and answers how it stands: on, off, or turning_on. PostGIS, GraphQL "+
				"(pg_graphql) and query statistics are turned on by the service within 15 seconds: read list_extensions again to see one on. Off "+
				"never takes away what uses it: the database refuses while anything does. pg_net turns on with the database's first webhook, "+
				"pg_cron with its first schedule.",
			object([]string{"database", "name", "on"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_-]{1,63}$","description":"The extension's name, as list_extensions gives it: postgis, pg_graphql, vector, uuid-ossp..."}`,
				`"on":{"type":"boolean","description":"true to turn it on, false to turn it off."}`),
			changes, onDatabases(dbSetExtension)),
	}
}

// An extension's name, as the API takes one. The rule is the API's own, and is held here too because the name goes into the
// route as it is: a name of any other shape could name another route.
var dbExtensionName = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)

type dbExtensionArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
	On       *bool  `json:"on"`
}

func (x *dbExtensionArgs) check() error {
	switch {
	case strings.TrimSpace(x.Database) == "":
		return inputf("say which database: its id (db_...) or its name")
	case !dbExtensionName.MatchString(x.Name):
		return inputf("say which extension: its name, as list_extensions gives it")
	case x.On == nil:
		return inputf("say on: true to turn it on, or false to turn it off")
	}
	return nil
}

func dbSetExtension(ctx context.Context, a *dbAPI, x *dbExtensionArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, "PUT", path+"/extensions/"+x.Name, nil, map[string]any{"on": *x.On})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
