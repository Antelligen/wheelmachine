package main

import (
	"context"
	"net/http"
	"strings"
)

// A database's history, as the hosted server's tools read it and bring a database back to a moment of it: get_history, the
// window it can be brought back over; and restore_to_moment, the whole database brought back to how it was at one moment. An
// agent does that alone, because a snapshot of the database as it is is taken first, and undo_change with that snapshot undoes
// it. Each is made of its route of the public API, and held to what the key may do: a key that may not change databases is
// refused restore_to_moment.

// The tools of a database's history, as the hosted server lists them.
func databaseHistoryTools() []tool {
	return []tool{
		define("get_history", "Get a database's history",
			"When a database can be brought back to: every change to it is kept for 7 days by itself, with nothing to set. Answers whether "+
				"its history is kept (kept), the earliest and the latest moments it can be brought back to (from and to, null where there are "+
				"none yet), its daily copies, when its last change reached its history (saved_at), and what is wrong with it, if anything "+
				"(fault). Answers {\"object\":\"database_history\",...}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetHistory)),
		define("restore_to_moment", "Bring a database back to a moment",
			"Bring a whole database back to how it was at one moment of its history - any moment from get_history's from to its to - in one "+
				"step; everything written to it after that moment is gone. A snapshot of it as it is now is taken first (before): undo_change "+
				"with that snapshot undoes this. It stops and starts again, at its address, with its keys and settings. A moment outside its "+
				"history is refused, and nothing is changed. Answers the moment, the snapshot taken before, and what was lost. Needs a key that "+
				"may change databases; in an organisation, one of someone who governs the database's team.",
			object([]string{"database", "to"},
				pDatabase,
				`"to":{"type":"string","minLength":1,"description":"The moment, as 2026-11-30T08:00:00Z."}`),
			annotations{DestructiveHint: true}, onDatabases(dbRestoreToMoment)),
	}
}

func dbGetHistory(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/history", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbRestoreToMomentArgs struct {
	Database string `json:"database"`
	To       string `json:"to"`
}

func (x *dbRestoreToMomentArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.To) == "" {
		return inputf("say the moment to bring the database back to (to), as 2026-11-30T08:00:00Z: get_history says which moments it can be")
	}
	return nil
}

// The moment is sent as it is said, the spaces around it taken off; the route reads it, and refuses one outside the history in
// its own words.
func dbRestoreToMoment(ctx context.Context, a *dbAPI, x *dbRestoreToMomentArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/history/restore", nil, map[string]any{"to": strings.TrimSpace(x.To)})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
