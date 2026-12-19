package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// A table's rows, as the hosted server's tools of them, beside list_tables and describe_table: read_rows, add_rows, change_rows and
// remove_rows. Each is made of the table editor's rows route of the public API, and so held to what the key may do: read_rows
// reads, and the other three change the database - an agent does each alone, in one typed call and with no SQL to write. Their
// words say how each change is undone from its answer alone - rows added by remove_rows with their keys, rows changed by
// change_rows back to before, rows removed by add_rows with overriding - and that a change is held to execute_sql's rules: where
// they take a snapshot first, the answer names it, and undo_change brings the database back to it.

// The tools of a table's rows, as the hosted server lists them.
func databaseTablesTools() []tool {
	return []tool{
		define("read_rows", "Read rows",
			"A page of a table's rows, with no SQL to write: at most 500 (100 unless you say) from offset, in order (a column's name, then "+
				".asc or .desc; the primary key's order unless you say), kept by every filter - each {column, op, value}, op one of eq, neq, lt, "+
				"lte, gt, gte, like and ilike (value a pattern, % for any text), in (value a list), is_null and not_null (no value). Answers the "+
				"columns (name and type), the rows as objects, and total: exact up to 10,000; past it estimated is true, and total the table's "+
				"estimated rows, or null where a filter was given. A bigint past 2^53 and a numeric come as strings. Read only.",
			object([]string{"database", "table"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`,
				`"filters":{"type":"array","maxItems":20,"items":{"type":"object","properties":{"column":{"type":"string","minLength":1},"op":{"type":"string","enum":["eq","neq","lt","lte","gt","gte","like","ilike","in","is_null","not_null"]},"value":{"description":"What the column is compared with: a list for in, left out for is_null and not_null."}},"required":["column","op"],"additionalProperties":false},"description":"Every filter keeps a row."}`,
				`"order":{"type":"string","description":"A column's name, then .asc or .desc: made_at.desc."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":500,"default":100,"description":"How many rows."}`,
				`"offset":{"type":"integer","minimum":0,"default":0,"description":"How many rows to pass over first."}`),
			reads, onDatabases(dbReadRows)),
		define("add_rows", "Add rows",
			"Add rows to a table, with no SQL to write: at most 500 a call, each an object of its values under its columns' names; a column "+
				"a row leaves out takes its default. Answers the rows as they were written: remove_rows with their keys undoes it. With "+
				"overriding, rows are put back as they were - an identity numbered always takes the value given, and a generated column given is "+
				"left for the database to make again; this undoes remove_rows, with the rows it answered. Held to execute_sql's rules: where "+
				"they take a snapshot of the database first, the answer names it (snapshot), and undo_change brings the database back to it. "+
				"Needs a key that may change databases.",
			object([]string{"database", "table", "rows"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`,
				`"rows":{"type":"array","minItems":1,"maxItems":500,"items":{"type":"object"},"description":"The rows: {column: value} each."}`,
				`"overriding":{"type":"boolean","default":false,"description":"Put the rows back as they were, their own keys and all."}`),
			makes, onDatabases(dbAddRows)),
		define("change_rows", "Change rows",
			"Change rows of a table by their primary keys, with no SQL to write: keys, at most 500, each a whole primary key, and set, the "+
				"new values under their columns' names. Answers the rows as they are now (rows) and as they were just before (before, in the "+
				"same order): change_rows each back to its before values undoes it. A table with no primary key is refused: change its rows with "+
				"execute_sql. Held to execute_sql's rules: where they take a snapshot of the database first, the answer names it (snapshot), and "+
				"undo_change brings the database back to it. Needs a key that may change databases.",
			object([]string{"database", "table", "keys", "set"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`,
				`"keys":{"type":"array","minItems":1,"maxItems":500,"items":{"type":"object"},"description":"The rows, each by its whole primary key: {column: value} of every column of the key."}`,
				`"set":{"type":"object","description":"The new values: {column: value}."}`),
			destroys, onDatabases(dbChangeRows)),
		define("remove_rows", "Remove rows",
			"Remove rows of a table by their primary keys, with no SQL to write: keys, at most 500, each a whole primary key. Answers how "+
				"many went (count) and the rows as they were (rows): add_rows them with overriding undoes it. A table with no primary key is "+
				"refused: remove its rows with execute_sql. Held to execute_sql's rules: where they take a snapshot of the database first, the "+
				"answer names it (snapshot), and undo_change brings the database back to it. Needs a key that may change databases.",
			object([]string{"database", "table", "keys"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`,
				`"keys":{"type":"array","minItems":1,"maxItems":500,"items":{"type":"object"},"description":"The rows, each by its whole primary key: {column: value} of every column of the key."}`),
			destroys, onDatabases(dbRemoveRows)),
	}
}

// The most rows a read gives, and the most rows or keys a change takes; and the most filters a read has: as the API takes them.
const (
	dbTableRowsMost    = 500
	dbTableFiltersMost = 20
)

// The ops a filter of a read may have, as the API takes them.
var dbRowsOps = map[string]bool{"eq": true, "neq": true, "lt": true, "lte": true, "gt": true, "gte": true, "like": true, "ilike": true,
	"in": true, "is_null": true, "not_null": true}

// One filter of read_rows: a column, an op, and what the column is compared with.
type dbTableRowsFilter struct {
	Column string          `json:"column"`
	Op     string          `json:"op"`
	Value  json.RawMessage `json:"value"`
}

type dbTableRowsReadArgs struct {
	Database string              `json:"database"`
	Table    string              `json:"table"`
	Schema   string              `json:"schema"`
	Filters  []dbTableRowsFilter `json:"filters"`
	Order    string              `json:"order"`
	Limit    *int                `json:"limit"`
	Offset   *int                `json:"offset"`
}

// The database and the table a tool names, before anything is asked: which database, and names as names may be.
func dbTableNamed(database, table, schema string) error {
	if err := dbWhichDatabase(database); err != nil {
		return err
	}
	if _, err := dbIdent("table", table); err != nil {
		return err
	}
	_, err := dbSchemaOf(schema)
	return err
}

func (x *dbTableRowsReadArgs) check() error {
	if err := dbTableNamed(x.Database, x.Table, x.Schema); err != nil {
		return err
	}
	if len(x.Filters) > dbTableFiltersMost {
		return inputf("filters are at most %d", dbTableFiltersMost)
	}
	for _, f := range x.Filters {
		if !dbRowsOps[f.Op] || f.Column == "" {
			return inputf("a filter is {column, op, value}, op one of eq, neq, lt, lte, gt, gte, like, ilike, in, is_null and not_null")
		}
	}
	if x.Limit != nil && (*x.Limit < 1 || *x.Limit > dbTableRowsMost) {
		return inputf("limit is 1 to %d", dbTableRowsMost)
	}
	if x.Offset != nil && *x.Offset < 0 {
		return inputf("offset is 0 or more")
	}
	return nil
}

// A filter as the route takes it in its query: column.op.value - a string's value as its text, anything else as its JSON - or
// column.op for is_null and not_null.
func dbTableRowsFilterText(f dbTableRowsFilter) (string, error) {
	text := f.Column + "." + f.Op
	if f.Op == "is_null" || f.Op == "not_null" {
		return text, nil
	}
	given := bytes.TrimSpace(f.Value)
	if len(given) == 0 || string(given) == "null" {
		return "", inputf("the filter on %s needs a value: use is_null for a null", dbPrintable(f.Column))
	}
	var s string
	if json.Unmarshal(given, &s) == nil {
		return text + "." + s, nil
	}
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, given); err != nil {
		return "", inputf("the filter on %s has a value that is not JSON", dbPrintable(f.Column))
	}
	return text + "." + compacted.String(), nil
}

// The route of the table a tool names: its database found as the API finds it, and the names in its path, escaped.
func (a *dbAPI) tableRowsPath(ctx context.Context, database, schema, table string) (string, error) {
	path, err := a.databasePath(ctx, database)
	if err != nil {
		return "", err
	}
	schema, _ = dbSchemaOf(schema)
	return path + "/tables/" + url.PathEscape(schema) + "/" + url.PathEscape(table) + "/rows", nil
}

func dbReadRows(ctx context.Context, a *dbAPI, x *dbTableRowsReadArgs) (any, error) {
	path, err := a.tableRowsPath(ctx, x.Database, x.Schema, x.Table)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, f := range x.Filters {
		text, err := dbTableRowsFilterText(f)
		if err != nil {
			return nil, err
		}
		q.Add("filter", text)
	}
	if x.Order != "" {
		q.Set("order", x.Order)
	}
	if x.Limit != nil {
		q.Set("limit", strconv.Itoa(*x.Limit))
	}
	if x.Offset != nil {
		q.Set("offset", strconv.Itoa(*x.Offset))
	}
	raw, err := a.get(ctx, path, q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbTableRowsAddArgs struct {
	Database   string            `json:"database"`
	Table      string            `json:"table"`
	Schema     string            `json:"schema"`
	Rows       []json.RawMessage `json:"rows"`
	Overriding bool              `json:"overriding"`
}

func (x *dbTableRowsAddArgs) check() error {
	if err := dbTableNamed(x.Database, x.Table, x.Schema); err != nil {
		return err
	}
	if len(x.Rows) == 0 || len(x.Rows) > dbTableRowsMost {
		return inputf("rows are 1 to %d objects, each {column: value}", dbTableRowsMost)
	}
	return nil
}

// The route's own: the rows go as they came, and the route holds them to its rules.
func dbAddRows(ctx context.Context, a *dbAPI, x *dbTableRowsAddArgs) (any, error) {
	path, err := a.tableRowsPath(ctx, x.Database, x.Schema, x.Table)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path, nil, map[string]any{"rows": x.Rows, "overriding": x.Overriding})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbTableRowsChangeArgs struct {
	Database string            `json:"database"`
	Table    string            `json:"table"`
	Schema   string            `json:"schema"`
	Keys     []json.RawMessage `json:"keys"`
	Set      json.RawMessage   `json:"set"`
}

func (x *dbTableRowsChangeArgs) check() error {
	if err := dbTableNamed(x.Database, x.Table, x.Schema); err != nil {
		return err
	}
	if len(x.Keys) == 0 || len(x.Keys) > dbTableRowsMost {
		return inputf("keys are 1 to %d objects, each a row's whole primary key", dbTableRowsMost)
	}
	if set := bytes.TrimSpace(x.Set); len(set) == 0 || set[0] != '{' {
		return inputf("set is an object of the new values: {column: value}")
	}
	return nil
}

func dbChangeRows(ctx context.Context, a *dbAPI, x *dbTableRowsChangeArgs) (any, error) {
	path, err := a.tableRowsPath(ctx, x.Database, x.Schema, x.Table)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPatch, path, nil, map[string]any{"keys": x.Keys, "set": x.Set})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbTableRowsRemoveArgs struct {
	Database string            `json:"database"`
	Table    string            `json:"table"`
	Schema   string            `json:"schema"`
	Keys     []json.RawMessage `json:"keys"`
}

func (x *dbTableRowsRemoveArgs) check() error {
	if err := dbTableNamed(x.Database, x.Table, x.Schema); err != nil {
		return err
	}
	if len(x.Keys) == 0 || len(x.Keys) > dbTableRowsMost {
		return inputf("keys are 1 to %d objects, each a row's whole primary key", dbTableRowsMost)
	}
	return nil
}

func dbRemoveRows(ctx context.Context, a *dbAPI, x *dbTableRowsRemoveArgs) (any, error) {
	path, err := a.tableRowsPath(ctx, x.Database, x.Schema, x.Table)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodDelete, path, nil, map[string]any{"keys": x.Keys})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
