package main

import (
	"context"
	"net/http"
	"strings"
)

// A database's snapshots, as the hosted server's tools of them: list_snapshots, and undo_change - the whole database brought back
// to one of them in one step, which an agent does alone: it is the Undo of a change, and the snapshot taken just before it undoes
// it in its turn. Each is made of its route of the public API, and so held to what the key may do: a key that may not change
// databases is refused undo_change, in the API's own words.

// The tools of a database's snapshots, as the hosted server lists them.
func databaseSnapshotsTools() []tool {
	return []tool{
		define("list_snapshots", "List a database's snapshots",
			"The snapshots kept of a database, newest first, each with its id, when it was taken (made_at), why - migration or sql (taken "+
				"just before a change of its schema, or SQL that destroys data: apply_migration and execute_sql name it in their answer), asked, "+
				"or before_restore (taken just before an undo, which undoes it) - who took it (by: an agent or a person), and the first 200 "+
				"characters of the SQL it was taken before. 10 are kept, for 24 hours; past 10, a new one lets go of the oldest of its own kind "+
				"(by an agent, or by a person), and of the other kind only where none of its own is kept. Answers "+
				"{\"object\":\"list\",\"data\":[snapshot...]}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListSnapshots)),
		define("undo_change", "Undo a change to a database",
			"Bring a whole database back to one of its snapshots in one step - the snapshot execute_sql or apply_migration named in its "+
				"answer (snapshot) undoes that change - and everything written to it after the snapshot was taken is gone. A snapshot of it as "+
				"it is now is taken first (before): undo_change with that one undoes this. It stops and starts again in a few seconds, at its "+
				"address, with its keys and settings. Answers what was restored, the snapshot taken before, and what was lost. Needs a key that "+
				"may change databases; in an organisation, one of someone who governs the database's team.",
			object([]string{"database", "snapshot"},
				pDatabase,
				`"snapshot":{"type":"string","minLength":1,"description":"The snapshot's id (dbs_...), from list_snapshots or a change's answer."}`),
			annotations{DestructiveHint: true}, onDatabases(dbUndoChange)),
	}
}

func dbListSnapshots(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/snapshots", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbUndoChangeArgs struct {
	Database string `json:"database"`
	Snapshot string `json:"snapshot"`
}

func (x *dbUndoChangeArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Snapshot) == "" {
		return inputf("say which snapshot to bring the database back to: its id (dbs_...), from list_snapshots")
	}
	return nil
}

// The route's own: the snapshot's id goes in its path as one part, so that it never names another route, and the route finds
// it among the database's own.
func dbUndoChange(ctx context.Context, a *dbAPI, x *dbUndoChangeArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	snapshot, err := dbSegment("snapshot", x.Snapshot)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/snapshots/"+snapshot+"/restore", nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
