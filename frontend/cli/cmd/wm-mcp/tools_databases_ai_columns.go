package main

import (
	"context"
	"net/http"
	"net/url"
)

// A table's AI columns, as the hosted server's tools turn them on and off and read them: set_ai_column, get_ai_column and
// list_ai_columns. Each is made of the column's own route of the public API, so that it does what the key may do and no more.
// The answers kept in a column are asked of a model by the database itself, on the account's own key: a tool only says what to
// ask, and reads how it stands.

// The tools of a table's AI columns, as the hosted server lists them.
func databaseAIColumnsTools() []tool {
	return []tool{
		define("set_ai_column", "Turn an AI column on or off",
			"Turn an AI column of a table on: every row's value in it is a model's answer to the words given about that row - the prompt "+
				"names the row's columns in braces, such as \"Is this review positive, negative or neutral? {body}\" - and the database keeps each "+
				"answer as the row changes, by the account's own Anthropic key (the secret ANTHROPIC_API_KEY). choices hold every answer to one "+
				"of them. A changed prompt asks again only the rows that change after it, unless again is true: every row's answer is asked "+
				"again, each on the account's own key. The table needs a primary key of one column. on false turns it off, the column and its "+
				"answers kept. Then SQL reads the column as any other.",
			object([]string{"database", "table", "column", "on"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"column":{"type":"string","minLength":1,"description":"The column the answers are kept in: made, as text, where it is not there."}`,
				`"on":{"type":"boolean","description":"On or off."}`,
				`"prompt":{"type":"string","minLength":1,"maxLength":4000,"description":"The words each row is asked with, its columns named in braces (with on true)."}`,
				`"model":{"type":"string","enum":["claude-sonnet-5-5","claude-haiku-5-5","claude-opus-5-5"],"default":"claude-sonnet-5-5","description":"The model that answers."}`,
				`"choices":{"type":"array","items":{"type":"string"},"minItems":2,"maxItems":50,"description":"The answers each row's is one of."}`,
				`"again":{"type":"boolean","default":false,"description":"Ask every row again, not only the rows that change from now."}`),
			annotations{IdempotentHint: true, OpenWorldHint: true}, onDatabases(dbSetAIColumn)),
		define("get_ai_column", "An AI column",
			"How an AI column stands: on or off, its prompt, the columns it names, its model and choices, how many rows wait for their "+
				"answer, how many were answered, and why the last turn failed, if it did. Read only.",
			object([]string{"database", "table", "column"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"column":{"type":"string","minLength":1,"description":"The column the answers are kept in: made, as text, where it is not there."}`),
			reads, onDatabases(dbGetAIColumn)),
		define("list_ai_columns", "A database's AI columns",
			"Every AI column of a database: its table, its prompt, its model, how many rows were answered and why the last turn failed, if "+
				"it did. Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListAIColumns)),
	}
}

// --- a table, as the tools of its AI columns and of its embeddings name it ---------------------------------------------------------

// A table of a database: its database, its schema and its name. The hosted server's tools of AI columns and of embeddings both
// name a table so, and so do these (tools_databases_embeddings.go).
type dbTableArgs struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
	Table    string `json:"table"`
}

// The route of the table's own embeddings: its database found by its id or its name, then its schema - public where none is
// said - and its name, each escaped as one part of the route whatever it holds, for the route to check again.
func (x *dbTableArgs) path(ctx context.Context, a *dbAPI) (string, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return "", err
	}
	schema := x.Schema
	if schema == "" {
		schema = "public"
	}
	return path + "/tables/" + url.PathEscape(schema) + "/" + url.PathEscape(x.Table) + "/embeddings", nil
}

// A database and a table must be named before anything is asked; what the names may be is the route's to say.
func (x *dbTableArgs) checkTable() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Table == "" {
		return inputf("name the table")
	}
	return nil
}

// --- AI columns ------------------------------------------------------------------------------------------------------------------

// An AI column: its table, and the column its answers are kept in.
type dbAIColumnArgs struct {
	dbTableArgs
	Column string `json:"column"`
}

// The route of the AI column: its table's, as its embeddings' is made, with the column's name escaped at its end.
func (x *dbAIColumnArgs) path(ctx context.Context, a *dbAPI) (string, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return "", err
	}
	schema := x.Schema
	if schema == "" {
		schema = "public"
	}
	return path + "/tables/" + url.PathEscape(schema) + "/" + url.PathEscape(x.Table) + "/ai-columns/" + url.PathEscape(x.Column), nil
}

func (x *dbAIColumnArgs) checkColumn() error {
	if err := x.checkTable(); err != nil {
		return err
	}
	if x.Column == "" {
		return inputf("name the column the answers are kept in")
	}
	return nil
}

type dbSetAIColumnArgs struct {
	dbAIColumnArgs
	On      *bool    `json:"on"`
	Prompt  string   `json:"prompt"`
	Model   string   `json:"model"`
	Choices []string `json:"choices"`
	Again   bool     `json:"again"`
}

func (x *dbSetAIColumnArgs) check() error {
	if err := x.checkColumn(); err != nil {
		return err
	}
	if x.On == nil {
		return inputf("say on: true or false")
	}
	if *x.On && x.Prompt == "" {
		return inputf("give the words each row is asked with (prompt), naming its columns in braces, such as {body}")
	}
	return nil
}

// On is the column's PUT, sent only what is given, so that the route's own defaults stand for the rest; off is its DELETE, which
// keeps the column and the answers in it.
func dbSetAIColumn(ctx context.Context, a *dbAPI, x *dbSetAIColumnArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	if !*x.On {
		raw, err := a.send(ctx, http.MethodDelete, path, nil, nil)
		if err != nil {
			return nil, err
		}
		return dbPlain(raw, false)
	}
	ask := map[string]any{"prompt": x.Prompt}
	if x.Model != "" {
		ask["model"] = x.Model
	}
	if len(x.Choices) > 0 {
		ask["choices"] = x.Choices
	}
	if x.Again {
		ask["again"] = true
	}
	raw, err := a.send(ctx, http.MethodPut, path, nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbGetAIColumnArgs struct{ dbAIColumnArgs }

func (x *dbGetAIColumnArgs) check() error { return x.checkColumn() }

func dbGetAIColumn(ctx context.Context, a *dbAPI, x *dbGetAIColumnArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path, url.Values{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbListAIColumnsArgs struct {
	Database string `json:"database"`
}

func (x *dbListAIColumnsArgs) check() error { return dbWhichDatabase(x.Database) }

func dbListAIColumns(ctx context.Context, a *dbAPI, x *dbListAIColumnsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/ai-columns", url.Values{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
