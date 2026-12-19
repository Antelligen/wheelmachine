package main

import (
	"context"
	"net/http"
	"strings"
)

// A database's sandboxes, as the hosted server's tools of them: create_database_sandbox, database_sandbox_changes and
// apply_database_sandbox, which an agent does alone - its Undo is the snapshot its apply takes (undo_change), and a sandbox it does
// not want is left as any fork, deleted as one. Each is made of its route of the public API, held to what the key may do.

// The tools of a database's sandboxes, as the hosted server lists them.
func databaseSandboxesTools() []tool {
	return []tool{
		define("create_database_sandbox", "Make a sandbox of a database",
			"Make a sandbox of a database in seconds: a copy of it as it is now, a database of its own, where you do anything - make and "+
				"change tables, load and change rows, run migrations - and nothing in the database changes. Work in it with run_sql, execute_sql "+
				"and apply_migration on the sandbox's id; a key or an agent reads its private columns through their masks there too. Every SQL "+
				"that writes and ends well is kept in order: database_sandbox_changes says them, and apply_database_sandbox puts them on the "+
				"database. Made only where the database's forks for agents are on. Answers the sandbox: its own database's id (id), what it was "+
				"made from (of), and its database.",
			object([]string{"database"},
				pDatabase,
				`"doing":{"type":"string","maxLength":200,"description":"What it is for, in one line: the person sees it beside the sandbox."}`),
			makes, onDatabases(dbCreateDatabaseSandbox)),
		define("database_sandbox_changes", "See a sandbox's changes",
			"What a sandbox keeps to put back, in the order it ran: each SQL that wrote, its last statement's command (INSERT 0 5) and rows, "+
				"who ran it and when; and all of it in a line (said). complete is false once it holds more than one apply takes.",
			object([]string{"database"},
				`"database":{"type":"string","minLength":1,"description":"The sandbox's own database: its id (db_...) or its name, as create_database_sandbox answered it."}`),
			reads, onDatabases(dbDatabaseSandboxChanges)),
		define("apply_database_sandbox", "Put a sandbox's changes back",
			"Put a sandbox's changes on the database it was made from, as one migration: all of it or none, held to the database's rules and "+
				"to its masks, a snapshot of the database taken first - migration.snapshot, which undo_change brings back: the Undo. Then the "+
				"sandbox is deleted (kept 7 days). Its SQL runs again there, so SQL that reads what the database changed since the sandbox was "+
				"made may come out otherwise. Answers whether it was applied, the migration, or PostgreSQL's error with nothing kept.",
			object([]string{"database"},
				`"database":{"type":"string","minLength":1,"description":"The sandbox's own database: its id (db_...) or its name, as create_database_sandbox answered it."}`),
			annotations{DestructiveHint: true}, onDatabases(dbApplyDatabaseSandbox)),
	}
}

// How long a sandbox's making is waited for before it is answered as on its way, as the hosted server waits for it.
const dbSandboxWaitS = 30

type dbCreateDatabaseSandboxArgs struct {
	Database string `json:"database"`
	Doing    string `json:"doing"`
}

func (x *dbCreateDatabaseSandboxArgs) check() error { return dbWhichDatabase(x.Database) }

// What the sandbox is for goes in one line, without the spaces about it, and only where something is said: the person sees it
// beside the sandbox.
func dbCreateDatabaseSandbox(ctx context.Context, a *dbAPI, x *dbCreateDatabaseSandboxArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"wait_s": dbSandboxWaitS}
	if doing := strings.TrimSpace(x.Doing); doing != "" {
		body["doing"] = doing
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/sandboxes", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A sandbox named: what database_sandbox_changes and apply_database_sandbox are given.
type dbDatabaseSandboxArgs struct {
	Database string `json:"database"`
}

func (x *dbDatabaseSandboxArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which sandbox: its own database's id (db_...) or its name, as create_database_sandbox answered it")
	}
	return nil
}

func dbDatabaseSandboxChanges(ctx context.Context, a *dbAPI, x *dbDatabaseSandboxArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/changes", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// The apply is asked with no body, as the hosted server asks it: the sandbox named in its route is all it takes.
func dbApplyDatabaseSandbox(ctx context.Context, a *dbAPI, x *dbDatabaseSandboxArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/apply", nil, nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
