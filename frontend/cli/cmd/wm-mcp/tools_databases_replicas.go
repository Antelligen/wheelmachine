package main

import (
	"context"
	"net/http"
	"net/url"
)

// A database's read replicas, as the hosted server's tools of them: make_database_replica and list_database_replicas, each made
// of its route of the public API, so that it may do what the key may.

// The tools of a database's read replicas, as the hosted server lists them.
func databaseReplicasTools() []tool {
	return []tool{
		define("make_database_replica", "Make a read replica",
			"Make a read replica of a database: a copy at an address of its own that follows it, about a minute behind, for reads alone - an "+
				"app's reads, reports and questions - so that they take none of the database's own time. It has the database's size and costs as "+
				"a database of that size; its sign-in, files, live updates and functions stay the database's. Waits up to a minute for it to run.",
			object([]string{"database"},
				pDatabase,
				`"name":{"type":"string","description":"Its name; else the database's with -replica-<n> after it."}`),
			makes, onDatabases(dbMakeDatabaseReplica)),
		define("list_database_replicas", "A database's read replicas",
			"A database's read replicas: each one's id, name, address and state, the time of the last change it replayed, and how many bytes "+
				"of the database's changes it has still to replay (0 or close: caught up). Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListDatabaseReplicas)),
	}
}

// A replica made through the route's own rules, its name held to a fork's where one is said, and waited for up to a minute as a
// fork is: the arguments are a fork's, and checked as a fork's are.
func dbMakeDatabaseReplica(ctx context.Context, a *dbAPI, x *dbForkDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	ask := map[string]any{"wait_s": 60}
	if x.Name != "" {
		ask["name"] = x.Name
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/replicas", nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbListDatabaseReplicas(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/replicas", url.Values{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
