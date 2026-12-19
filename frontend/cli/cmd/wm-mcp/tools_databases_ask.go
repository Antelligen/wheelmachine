package main

import (
	"context"
	"net/http"
	"strings"
)

// Asking a database in words, as the hosted server's tool does it: ask_database, made of the database's own route (POST
// /v1/databases/{id}/ask) with the key this server runs with, so that it is held to what that key may do - the scope that reads
// databases, and the masks an agent reads through - and answering what the route answers, as it came.

// The tool of asking a database in words, as the hosted server lists it.
func databaseAskTools() []tool {
	return []tool{
		define("ask_database", "Ask a database in words",
			"Ask a database a question in words and get the answer: the question is turned into ONE SQL query that only reads, by the "+
				"account's own Anthropic key (the secret ANTHROPIC_API_KEY), from the question and the names and column types of the database's "+
				"tables alone - never a row - and the query runs as run_sql runs a read, masked columns masked for you. Answers the SQL it ran, "+
				"one sentence of what it reads, and its result as run_sql gives one. Where you can write the SQL yourself, run_sql is quicker; "+
				"use this for a person's question in their own words. Without a key it says how to add one.",
			object([]string{"database", "question"},
				pDatabase,
				`"question":{"type":"string","minLength":1,"maxLength":2000,"description":"The question, in words."}`),
			annotations{ReadOnlyHint: true, OpenWorldHint: true}, onDatabases(dbAskDatabase)),
	}
}

// The most of a question, in bytes: the API's own rule, held here so that a question too long is put right before it is sent.
const dbAskQuestionMost = 2000

type dbAskDatabaseArgs struct {
	Database string `json:"database"`
	Question string `json:"question"`
}

func (x *dbAskDatabaseArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Question) == "" {
		return inputf("give the question to ask as question")
	}
	if len(x.Question) > dbAskQuestionMost {
		return inputf("a question is at most %d bytes", dbAskQuestionMost)
	}
	return nil
}

// The route's own answer, as it gives it.
func dbAskDatabase(ctx context.Context, a *dbAPI, x *dbAskDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/ask", nil, map[string]any{"question": x.Question})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
