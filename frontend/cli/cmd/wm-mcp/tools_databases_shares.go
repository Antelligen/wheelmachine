package main

import (
	"context"
	"net/http"
	"net/url"
)

// Sharing a database's tables with other accounts, as the hosted server's tools of it: list_database_shares, what a database shares
// with other accounts; list_shares, what other accounts share with this one; and query_share, SQL that reads one. Each is made of
// its route of the public API, held to what the key may do. A share is made and taken away by its database's person alone, signed
// in: no tool does it.

// The tools of a database's shares, as the hosted server lists them.
func databaseSharesTools() []tool {
	return []tool{
		define("list_database_shares", "List a database's shares",
			"The tables a database shares with other accounts, by share: each share's name, its tables, the account it is given to, and how "+
				"often and when it was last read. Shares are made and taken away by the database's person, signed in to the console. Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListDatabaseShares)),
		define("list_shares", "List what is shared with you",
			"The tables other accounts share with yours: each share's id, its name, whose it is, its database and its tables. Read them with "+
				"query_share. Read only.",
			object(nil),
			reads, onDatabases(dbListShares)),
		define("query_share", "Read a share",
			"Run SQL that reads a share another account gave yours: its tables, named schema.table as list_shares gives them, and nothing "+
				"else of its database. It runs in a transaction that only reads, as the share alone may read, with run_sql's limits; its rows "+
				"come back as run_sql gives them, at most 1,000.",
			object([]string{"share", "sql"},
				`"share":{"type":"string","minLength":1,"description":"The share's id (dsh_...), from list_shares."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"SQL that reads the share's tables: SELECT * FROM public.orders LIMIT 10."}`),
			reads, onDatabases(dbQueryShare)),
	}
}

// The prefix of a share's id, as the API makes one: dsh_ and 26 letters and digits.
const dbSharePrefix = "dsh_"

func dbListDatabaseShares(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/shares", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbListShares(ctx context.Context, a *dbAPI, _ *dbNoArgs) (any, error) {
	raw, err := a.get(ctx, "/v1/databases/shared", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbQueryShareArgs struct {
	Share string `json:"share"`
	SQL   string `json:"sql"`
}

func (x *dbQueryShareArgs) check() error {
	if !dbValidID(x.Share, dbSharePrefix) {
		return inputf("share is a share's id, dsh_ and 26 letters and digits, as list_shares gives it")
	}
	if x.SQL == "" {
		return inputf("give sql: SQL that reads the share's tables")
	}
	return nil
}

// The share's own route: its id, of a share's id's shape and so never another route, goes in the path escaped as any part of one.
func dbQueryShare(ctx context.Context, a *dbAPI, x *dbQueryShareArgs) (any, error) {
	raw, err := a.send(ctx, http.MethodPost, "/v1/databases/shared/"+url.PathEscape(x.Share)+"/sql", nil, map[string]any{"sql": x.SQL})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
