package main

import (
	"context"
	"strings"
)

// A database's security check, as the hosted server's tool of it: an agent asks what in a database lets the callers of its API past
// its row rules - each risk with its reason, the thing it names and the one line that ends it - as a person reads the same list,
// through the route of the public API that gives it, and runs none of the fixes but as the person asks.

// The tool of a database's security, as the hosted server lists it.
func databaseSecurityTools() []tool {
	return []tool{
		define("check_database_security", "Check a database's security",
			"What in a database lets callers of its API past its row rules, each risk with a plain reason, the thing it is in and the one "+
				"line that fixes it: a table with row level security off that the public key or signed-in users may read or write; a policy that "+
				"lets them add, change or delete any row; a SECURITY DEFINER function with no fixed search_path; a public bucket; and the secret "+
				"key sent from a browser in the last 7 days. It only reads: run a fix only as the person asks. An empty list says nothing was "+
				"found.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbCheckDatabaseSecurity)),
	}
}

type dbDatabaseSecurityArgs struct {
	Database string `json:"database"`
}

func (x *dbDatabaseSecurityArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

func dbCheckDatabaseSecurity(ctx context.Context, a *dbAPI, x *dbDatabaseSecurityArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/security", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
