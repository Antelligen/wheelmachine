package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// A database's catalog, as the hosted server's tools: get_catalog and set_catalog. Each is made of its route with the key this
// server runs with, and held to what that key may do: get_catalog reads; set_catalog changes the catalog - describe, tag, own and
// mask more an agent does alone, and taking a mask off, or showing more of a column, is refused it (403) in words that say to ask
// the person. Their words say plainly that a masked column comes back to an agent masked, whatever reads it, and that the database
// enforces it.

// The tools of a database's catalog, as the hosted server lists them.
func databaseCatalogTools() []tool {
	return []tool{
		define("get_catalog", "Get a database's catalog",
			"What each table, view and column of a database is: its description, owner and tags (short words such as pii, email, financial), "+
				"and each column's mask - email (a***@***.com), partial (first and last two characters), hash (the same value always the same "+
				"mask, so joins and counts work), redact (***), null or none. Columns whose names say what they hold (an e-mail, a phone, a card "+
				"number, a password...) are masked by themselves; found lists those masked since the catalog was last read. A masked column "+
				"comes back masked to you, an agent, on every read - run_sql, the other tools, Code Mode and the analytics engine - as the "+
				"database itself enforces it; a person reads it as it is. Answers "+
				"{\"object\":\"catalog\",\"data\":[table...],\"found\":[...],\"next\":...}: give next as after for the page after. Read only.",
			object([]string{"database"},
				pDatabase,
				`"after":{"type":"string","description":"The next of the page before: schema.table."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":500,"default":100,"description":"How many tables."}`),
			reads, onDatabases(dbGetCatalog)),
		define("set_catalog", "Change a database's catalog",
			"Change one table's catalog: its description (kept as the database's own comment), owner (a person of its team, by id), tags, "+
				"and its columns' descriptions, tags and masks. Each field given is set, each left out kept. You may mask a column, or mask it "+
				"more (none, then email or partial, hash, redact, null); taking a mask off, or changing it to one that shows more, is a person's "+
				"and is refused you (403) - ask the person. A masked column comes back masked to you on every read, as the database enforces it. "+
				"Answers the table as it is now, with undo: the change that puts back what this one changed. Needs a key that may change "+
				"databases; in an organisation, one of someone who governs its team.",
			object([]string{"database", "table"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's, or the view's, name."}`,
				`"description":{"type":["string","null"],"maxLength":2000,"description":"What it holds; null or empty takes it away."}`,
				`"owner":{"type":["string","null"],"description":"A person of its team who owns it, by id; null takes it away."}`,
				`"tags":{"type":"array","items":{"type":"string","pattern":"^[a-z0-9](?:[a-z0-9_-]{0,30}[a-z0-9])?$"},"maxItems":20,"description":"Its tags, in place of those it has."}`,
				`"columns":{"type":"object","description":"Each column to change, by name.","additionalProperties":{"type":"object","properties":{"description":{"type":["string","null"],"maxLength":2000},"tags":{"type":"array","items":{"type":"string","pattern":"^[a-z0-9](?:[a-z0-9_-]{0,30}[a-z0-9])?$"},"maxItems":20},"mask":{"type":"string","enum":["email","partial","hash","redact","null","none"]}},"additionalProperties":false}}`),
			changes, onDatabases(dbSetCatalog)),
	}
}

// How many tables a page of the catalog holds at most: the API's own rule, held here so that a limit past it is put right before
// it is sent.
const dbCatalogMost = 500

type dbGetCatalogArgs struct {
	Database string `json:"database"`
	After    string `json:"after"`
	Limit    *int   `json:"limit"`
}

func (x *dbGetCatalogArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Limit != nil && (*x.Limit < 1 || *x.Limit > dbCatalogMost) {
		return inputf("limit is 1 to %d", dbCatalogMost)
	}
	return nil
}

func dbGetCatalog(ctx context.Context, a *dbAPI, x *dbGetCatalogArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.After != "" {
		q.Set("after", x.After)
	}
	if x.Limit != nil {
		q.Set("limit", strconv.Itoa(*x.Limit))
	}
	raw, err := a.get(ctx, path+"/catalog", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbSetCatalogArgs struct {
	Database    string          `json:"database"`
	Schema      string          `json:"schema"`
	Table       string          `json:"table"`
	Description json.RawMessage `json:"description"`
	Owner       json.RawMessage `json:"owner"`
	Tags        json.RawMessage `json:"tags"`
	Columns     json.RawMessage `json:"columns"`
}

func (x *dbSetCatalogArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if _, err := dbIdent("table", x.Table); err != nil {
		return err
	}
	if _, err := dbSchemaOf(x.Schema); err != nil {
		return err
	}
	if len(x.Description) == 0 && len(x.Owner) == 0 && len(x.Tags) == 0 && len(x.Columns) == 0 {
		return inputf("say what changes: description, owner, tags or columns")
	}
	return nil
}

// The route's own: the change goes as it came - a null as a null, which takes a description or an owner away - and the route
// holds it to its rules; the table's names go in its path, escaped.
func dbSetCatalog(ctx context.Context, a *dbAPI, x *dbSetCatalogArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	body := map[string]json.RawMessage{}
	for name, v := range map[string]json.RawMessage{"description": x.Description, "owner": x.Owner, "tags": x.Tags, "columns": x.Columns} {
		if len(v) > 0 {
			body[name] = v
		}
	}
	raw, err := a.send(ctx, http.MethodPatch, path+"/catalog/"+url.PathEscape(schema)+"/"+url.PathEscape(x.Table), nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
