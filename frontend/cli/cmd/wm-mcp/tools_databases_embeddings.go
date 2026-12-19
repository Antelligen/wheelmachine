package main

import (
	"context"
	"net/http"
	"net/url"
)

// A table's own embeddings, as the hosted server's tools turn them on and off, read how they stand and search a table by them:
// set_table_embeddings, get_table_embeddings and search_table. Each is made of the table's embeddings route of the public API, so
// that it does what the key may do and no more. The embeddings are made by the database itself, on the account's own key; a table
// is named as an AI column's is (dbTableArgs, tools_databases_ai_columns.go).

// The tools of a table's own embeddings, as the hosted server lists them.
func databaseEmbeddingsTools() []tool {
	return []tool{
		define("set_table_embeddings", "Turn a table's embeddings on or off",
			"Turn a table's own embeddings on - the columns whose words are embedded (from) and the column they are kept in (column, made "+
				"where it is not there) - and the database keeps every row's embedding as its words change, by the account's own OpenAI key (the "+
				"secret OPENAI_API_KEY). The table needs a primary key of one column. on false turns them off, the column and its vectors kept. "+
				"Then search_table finds rows by meaning.",
			object([]string{"database", "table", "on"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"on":{"type":"boolean","description":"On or off."}`,
				`"from":{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":8,"description":"The columns whose words are embedded (with on true)."}`,
				`"column":{"type":"string","default":"embedding","description":"The column the embeddings are kept in."}`),
			annotations{IdempotentHint: true, OpenWorldHint: true}, onDatabases(dbSetTableEmbeddings)),
		define("get_table_embeddings", "A table's embeddings",
			"How a table's own embeddings stand: on or off, the columns embedded, the column they are kept in, how many rows wait, how many "+
				"were embedded, and why the last turn failed, if it did. Read only.",
			object([]string{"database", "table"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`),
			reads, onDatabases(dbGetTableEmbeddings)),
		define("search_table", "Search a table by meaning",
			"The rows of a table whose words are nearest the words given, by meaning, from its own embeddings (set_table_embeddings): each "+
				"row's key, its words and its similarity (1: the same). Read as the key reads, its rules kept. Read only.",
			object([]string{"database", "table", "text"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"text":{"type":"string","minLength":1,"description":"The words to search by."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":50,"default":10,"description":"How many rows."}`),
			annotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: true}, onDatabases(dbSearchTable)),
	}
}

type dbSetTableEmbeddingsArgs struct {
	dbTableArgs
	On     *bool    `json:"on"`
	From   []string `json:"from"`
	Column string   `json:"column"`
}

func (x *dbSetTableEmbeddingsArgs) check() error {
	if err := x.checkTable(); err != nil {
		return err
	}
	if x.On == nil {
		return inputf("say on: true or false")
	}
	if *x.On && len(x.From) == 0 {
		return inputf("name the columns whose words are embedded (from)")
	}
	return nil
}

// On is the route's PUT, sent the column only where one is named, so that the route's own stands otherwise; off is its DELETE,
// which keeps the column and the vectors in it.
func dbSetTableEmbeddings(ctx context.Context, a *dbAPI, x *dbSetTableEmbeddingsArgs) (any, error) {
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
	ask := map[string]any{"from": x.From}
	if x.Column != "" {
		ask["column"] = x.Column
	}
	raw, err := a.send(ctx, http.MethodPut, path, nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbGetTableEmbeddingsArgs struct{ dbTableArgs }

func (x *dbGetTableEmbeddingsArgs) check() error { return x.checkTable() }

func dbGetTableEmbeddings(ctx context.Context, a *dbAPI, x *dbGetTableEmbeddingsArgs) (any, error) {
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

type dbSearchTableArgs struct {
	dbTableArgs
	Text  string `json:"text"`
	Limit *int   `json:"limit"`
}

func (x *dbSearchTableArgs) check() error {
	if err := x.checkTable(); err != nil {
		return err
	}
	if x.Text == "" {
		return inputf("give the words to search by (text)")
	}
	return nil
}

// The route's own search, read as the key reads: the limit is sent only where it is given, so that the route's own stands
// otherwise.
func dbSearchTable(ctx context.Context, a *dbAPI, x *dbSearchTableArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	ask := map[string]any{"text": x.Text}
	if x.Limit != nil {
		ask["limit"] = *x.Limit
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/search", nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
