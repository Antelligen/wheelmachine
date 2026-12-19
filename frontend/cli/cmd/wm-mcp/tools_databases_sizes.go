package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// A database's sizes, as the hosted server's tools of them: list_database_sizes reads the sizes as the account sees them, and
// resize_database asks for a person's step - it costs money and restarts the database - which waits for their OK by default. Each
// is made of routes of the public API. The hosted server holds a size asked for to its own list of the sizes; here that list is
// the one list_database_sizes reads (GET /v1/database-sizes), which gives the same sizes in the same order.

// The tools of a database's sizes, as the hosted server lists them.
func databaseSizesTools() []tool {
	return []tool{
		define("list_database_sizes", "List database sizes",
			"Wheelbase database sizes (not machine sizes): the sizes a database is made at, smallest first, each with its CPUs (shared or "+
				"dedicated), memory, disk speed and IOPS, connections and its price a month and an hour (charged by the minute while the "+
				"database runs), and what the plans include and what use costs. Hobby is for free accounts; Launch and up for paid ones. A size "+
				"with self_serve false (Ultra 16 and above) is by arrangement: never offer it as ready to make - tell the person to contact us.",
			object(nil),
			reads, onDatabases(dbListDatabaseSizes)),
		define("resize_database", "Change a database's size",
			"Change a database's size. A resize costs money and restarts the database, so your person's rules for it decide "+
				"(get_database_agent_rules): by default it waits for their OK - the answer is a request, state waiting, with a link to show "+
				"them; tell them the size and its price from list_database_sizes - and it is done once they approve: wait for that with "+
				"database_request.",
			object([]string{"database", "size"},
				pDatabase,
				`"size":{"type":"string","minLength":1,"description":"The size to change to: an id from list_database_sizes."}`),
			makes, onDatabases(dbResizeDatabase)),
	}
}

// The sizes as the account sees them (GET /v1/database-sizes): its currency's prices, and which sizes it may pick.
func dbListDatabaseSizes(ctx context.Context, a *dbAPI, _ *dbNoArgs) (any, error) {
	raw, err := a.get(ctx, "/v1/database-sizes", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbResizeArgs struct {
	Database string `json:"database"`
	Size     string `json:"size"`
}

func (x *dbResizeArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Size) == "" {
		return inputf("say the size: an id from list_database_sizes")
	}
	return nil
}

// Asked of the API's own route (PATCH with size alone), held there to the database's rule size: by default it waits for the
// person's OK, and a held one is answered with where it waits. The size is held first to the ids list_database_sizes gives, in the
// hosted server's words: where they cannot be read, the API's refusal is the answer, and nothing is asked of the database.
func dbResizeDatabase(ctx context.Context, a *dbAPI, x *dbResizeArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	ids, err := dbSizeIDs(ctx, a)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(ids, x.Size) {
		return nil, inputf("no size %q: the sizes are %s (list_database_sizes)", x.Size, strings.Join(ids, ", "))
	}
	raw, err := a.send(ctx, http.MethodPatch, path, nil, map[string]any{"size": x.Size})
	if err != nil {
		return nil, err
	}
	if held, ok := a.databaseHeldAnswer(ctx, raw); ok {
		return held, nil
	}
	return dbPlain(raw, false)
}

// The ids of the sizes, smallest first, as list_database_sizes gives them.
func dbSizeIDs(ctx context.Context, a *dbAPI) ([]string, error) {
	raw, err := a.get(ctx, "/v1/database-sizes", nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, unreadable(err)
	}
	ids := make([]string, 0, len(list.Data))
	for _, s := range list.Data {
		ids = append(ids, s.ID)
	}
	return ids, nil
}
