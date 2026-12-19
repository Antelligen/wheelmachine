package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// A database's dashboards, as the hosted server's tools: list_dashboards, make_dashboard - a whole dashboard in one call -
// run_dashboard, remove_dashboard and restore_dashboard, which an agent does alone: the person sees each dashboard in the console,
// and a removal is undone with restore_dashboard for 7 days. Each is made of its route with the key this server runs with, and held
// to what that key may do: a key that may not change databases lists and runs dashboards, and is refused the rest (403 forbidden).

// The tools of a database's dashboards, as the hosted server lists them.
func databaseDashboardsTools() []tool {
	return []tool{
		define("list_dashboards", "List a database's dashboards",
			"The dashboards of a database, by name, each with how many tiles it has (tile_count), who changed it last (by: an agent or a "+
				"person) and when. The person sees each one in the console, in the database's Dashboards. Answers "+
				"{\"object\":\"list\",\"database\":...,\"data\":[{name,tile_count,by,changed_at}...]}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListDashboards)),
		define("make_dashboard", "Make a dashboard",
			"Make a dashboard of charts from SQL in one call - or replace the one of its name, with all its tiles - which the person sees in "+
				"the console, in the database's Dashboards, run again by itself every 5 minutes while it is open: no other tool to buy or "+
				"connect. Up to 24 tiles, each a title and SQL that reads. A tile's kind is number, line, bar, table or map; left out, it is "+
				"picked from its columns at each run - one row of one number, a number; columns named lat and lon (or latitude, longitude), a "+
				"map, each row a pin as big as its number; a date or time column with numbers, a line; a text column with numbers, bars; "+
				"anything else, a table - and so are x and y. A map said of a column of city or country names places them itself. Nothing runs "+
				"as it is made: run_dashboard runs it, and shows what each tile draws. At most 100 dashboards a database. Needs a key that may "+
				"change databases. Answers the dashboard.",
			object([]string{"database", "name", "tiles"},
				pDatabase,
				`"name":{"type":"string","minLength":1,"maxLength":80,"description":"The dashboard's name: one in its database, whatever its capitals; no slash."}`,
				`"tiles":{"type":"array","maxItems":24,"description":"Its tiles, in their order: all of them, as the dashboard is made or replaced whole.","items":{"type":"object","properties":{"title":{"type":"string","maxLength":120,"description":"What it shows; its SQL's first line when left out."},"sql":{"type":"string","minLength":1,"maxLength":102400,"description":"SQL that reads: its last statement's rows are drawn."},"engine":{"type":"string","enum":["database","analytics"],"default":"database","description":"Where it runs: the database itself, or the column copies of the tables whose analytics are on - one SELECT."},"kind":{"type":"string","enum":["number","line","bar","table","map"],"description":"What it is drawn as; picked from its columns at each run when left out."},"x":{"type":"string","description":"The column a line or bars go along: dates or times, or words. Picked when left out."},"y":{"type":"string","description":"The column of numbers drawn. Picked when left out."}},"required":["sql"],"additionalProperties":false}}`),
			changes, onDatabases(dbMakeDashboard)),
		define("run_dashboard", "Run a dashboard",
			"Run every tile of a dashboard as the console does, and see what each draws: its kind, x and y, its columns, its first 20 rows "+
				"(row_count says how many came, more whether there were more than 5,000) and when it ran - or its error: a tile that fails, or "+
				"whose SQL writes, fails alone. Each tile only reads, for 20 seconds at most; a run counts as one of run_sql's 60 asks a minute.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","minLength":1,"maxLength":80,"description":"The dashboard's name: one in its database, whatever its capitals; no slash."}`),
			reads, onDatabases(dbRunDashboard)),
		define("remove_dashboard", "Remove a dashboard",
			"Remove a dashboard: the person no longer sees it in the console. It is kept 7 days, and restore_dashboard brings it back as it "+
				"was - that is how a removal is undone. Needs a key that may change databases. Answers until when it is kept.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","minLength":1,"maxLength":80,"description":"The dashboard's name: one in its database, whatever its capitals; no slash."}`),
			annotations{DestructiveHint: true}, onDatabases(dbRemoveDashboard)),
		define("restore_dashboard", "Bring a dashboard back",
			"Bring back a dashboard removed in the last 7 days, as it was, for the person to see in the console again: the undo of "+
				"remove_dashboard. Needs a key that may change databases. Answers the dashboard.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","minLength":1,"maxLength":80,"description":"The dashboard's name: one in its database, whatever its capitals; no slash."}`),
			makes, onDatabases(dbRestoreDashboard)),
	}
}

// The rows of each tile a run's answer gives an agent: enough to see what it draws, as the console draws all of them.
const dbDashboardRowsShown = 20

// The most tiles a dashboard has: the API's own rule, said here as the hosted server says it when no tiles are given.
const dbDashboardTilesMost = 24

func dbListDashboards(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/dashboards", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A dashboard named, of a database: what run_dashboard, remove_dashboard and restore_dashboard are given.
type dbDashboardArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
}

func (x *dbDashboardArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Name) == "" {
		return inputf("say which dashboard: its name, from list_dashboards")
	}
	return nil
}

// The route of the dashboard named, of the database named.
func dbDashboardPath(ctx context.Context, a *dbAPI, database, name string) (string, error) {
	path, err := a.databasePath(ctx, database)
	if err != nil {
		return "", err
	}
	return path + "/dashboards/" + url.PathEscape(strings.TrimSpace(name)), nil
}

// A tile as a dashboard is made of it, sent as the hosted server sends one: every field, those left out as an empty title and
// engine and a null kind, x and y, for the API to fill in.
type dbDashboardTile struct {
	Title  string  `json:"title"`
	SQL    string  `json:"sql"`
	Engine string  `json:"engine"`
	Kind   *string `json:"kind"`
	X      *string `json:"x"`
	Y      *string `json:"y"`
}

type dbMakeDashboardArgs struct {
	Database string            `json:"database"`
	Name     string            `json:"name"`
	Tiles    []dbDashboardTile `json:"tiles"`
}

func (x *dbMakeDashboardArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Name) == "" {
		return inputf("give the dashboard a name")
	}
	if x.Tiles == nil {
		return inputf("give its tiles: at most %d, each the SQL it draws and its title", dbDashboardTilesMost)
	}
	return nil
}

func dbMakeDashboard(ctx context.Context, a *dbAPI, x *dbMakeDashboardArgs) (any, error) {
	path, err := dbDashboardPath(ctx, a, x.Database, x.Name)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPut, path, nil, map[string]any{"tiles": x.Tiles})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A run of a dashboard as the API answers it: when it began, how long it took, and each tile's result in the dashboard's order.
// Read into these fields alone, as the hosted server reads it, so that the answer says what a run is and nothing else. These types
// carry the names of the hosted server's own, as do their fields: a run that cannot be read fails in words that name them, and so
// in the hosted server's words.
type DatabaseDashboardRun struct {
	Object   string                     `json:"object"`
	Database string                     `json:"database"`
	Name     string                     `json:"name"`
	RanAt    string                     `json:"ran_at"`
	MS       float64                    `json:"ms"`
	Tiles    []DatabaseDashboardTileRun `json:"tiles"`
}

// A tile's run: its title, what it is drawn as and along which columns, its columns and its first rows, how long it took in the
// database and when it ran; or its error, which leaves the other tiles as they ran.
type DatabaseDashboardTileRun struct {
	Title   string                      `json:"title"`
	Engine  string                      `json:"engine"`
	Kind    string                      `json:"kind"`
	X       *string                     `json:"x"`
	Y       *string                     `json:"y"`
	Columns []DatabaseSQLColumn         `json:"columns"`
	Rows    []json.RawMessage           `json:"rows"`
	More    bool                        `json:"more"`
	MS      float64                     `json:"ms"`
	RanAt   *string                     `json:"ran_at"`
	Error   *DatabaseDashboardTileError `json:"error"`
}

// A column of a tile's result: its name and its type.
type DatabaseSQLColumn struct {
	Name string  `json:"name"`
	Type *string `json:"type"`
}

// Why a tile did not run: the database's error - its words, its SQLSTATE, the character of the SQL it points at, its detail and its
// hint - or the service's own words, with no SQLSTATE.
type DatabaseDashboardTileError struct {
	Message  string  `json:"message"`
	SQLState *string `json:"sqlstate"`
	Position *int    `json:"position"`
	Detail   *string `json:"detail"`
	Hint     *string `json:"hint"`
}

// A tile's run as run_dashboard gives it: its first rows alone, and how many came.
type dbDashboardTileSeen struct {
	DatabaseDashboardTileRun
	RowCount int `json:"row_count"`
}

func dbRunDashboard(ctx context.Context, a *dbAPI, x *dbDashboardArgs) (any, error) {
	path, err := dbDashboardPath(ctx, a, x.Database, x.Name)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/run", nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	var run DatabaseDashboardRun
	if err := json.Unmarshal(raw, &run); err != nil {
		return nil, fmt.Errorf("the dashboard's run could not be read: %w", err)
	}
	tiles := make([]dbDashboardTileSeen, 0, len(run.Tiles))
	for _, t := range run.Tiles {
		seen := dbDashboardTileSeen{DatabaseDashboardTileRun: t, RowCount: len(t.Rows)}
		if len(seen.Rows) > dbDashboardRowsShown {
			seen.Rows = seen.Rows[:dbDashboardRowsShown]
		}
		tiles = append(tiles, seen)
	}
	return map[string]any{"object": run.Object, "database": run.Database, "name": run.Name, "ran_at": run.RanAt, "ms": run.MS, "tiles": tiles}, nil
}

func dbRemoveDashboard(ctx context.Context, a *dbAPI, x *dbDashboardArgs) (any, error) {
	path, err := dbDashboardPath(ctx, a, x.Database, x.Name)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbRestoreDashboard(ctx context.Context, a *dbAPI, x *dbDashboardArgs) (any, error) {
	path, err := dbDashboardPath(ctx, a, x.Database, x.Name)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/restore", nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
