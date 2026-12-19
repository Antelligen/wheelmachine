package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// What an agent remembers in a database, as the hosted server's tools: remember, recall, list_memories and forget. Each is made of
// a route of its own with the key this server runs with, so that each is held to what that key may do: recall and list_memories
// read, remember and forget change the database, and an agent does all four alone. Their words say plainly where the memories are
// kept - in the person's own database, private to them - and how they are found: by their words and by their meaning.

// The tools of what an agent remembers in a database, as the hosted server lists them.
func databaseMemoryTools() []tool {
	return []tool{
		define("remember", "Remember",
			"Remember something for later: one memory, kept in the person's own database - private to them, never served by the database's "+
				"public API - and found again with recall, by its words and by its meaning. Give its text (up to 32 KB), and as you like tags "+
				"(up to 20 short words, to recall or forget by), meta (a JSON object of up to 8 KB), an embedding you made of the text (numbers, "+
				"at most 4,096: every memory of a database has the size its first one had) and ttl_s (it is forgotten by itself after that many "+
				"seconds). Nothing to set up: the first memory sets the database's memory up. Answers the memory, with its id. Needs a key that "+
				"may change databases.",
			object([]string{"database", "text"},
				pDatabase,
				`"text":{"type":"string","minLength":1,"maxLength":32768,"description":"What to remember."}`,
				`"tags":{"type":"array","items":{"type":"string","minLength":1,"maxLength":64},"maxItems":20,"description":"Short words to recall or forget it by."}`,
				`"meta":{"type":"object","description":"Anything else to keep with it, as JSON."}`,
				`"embedding":{"type":"array","items":{"type":"number"},"minItems":1,"maxItems":4096,"description":"An embedding you made of the text, to recall it by meaning."}`,
				`"ttl_s":{"type":"integer","minimum":1,"maximum":315360000,"description":"Forget it by itself after this many seconds."}`),
			makes, onDatabases(dbRemember)),
		define("recall", "Recall",
			"Recall memories kept in the person's own database: the best matches of a query by its words - misspelled words too - and, with "+
				"an embedding you made of the query, by meaning; best first, each with its score (0 to 1) and what it matched by (words, meaning "+
				"or both). Tags narrow it: a memory must have every tag given. At most 50 (10 unless you say). Read only.",
			object([]string{"database"},
				pDatabase,
				`"query":{"type":"string","maxLength":4096,"description":"What to recall, in words."}`,
				`"tags":{"type":"array","items":{"type":"string","minLength":1,"maxLength":64},"maxItems":20,"description":"Only memories with every one of these tags."}`,
				`"embedding":{"type":"array","items":{"type":"number"},"minItems":1,"maxItems":4096,"description":"An embedding of the query, of the size the database's memories have."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":50,"default":10,"description":"How many."}`),
			reads, onDatabases(dbRecall)),
		define("list_memories", "List memories",
			"The newest memories kept in the person's own database, newest first, each with its text, tags, meta, who made it and when; with "+
				"a tag, those with it alone. Answers {\"object\":\"list\",\"data\":[memory...],\"next\":...}: give next as after for the page after. "+
				"Read only.",
			object([]string{"database"},
				pDatabase,
				`"tag":{"type":"string","minLength":1,"maxLength":64,"description":"Only memories with this tag."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"How many."}`,
				`"after":{"type":"string","description":"The next of the page before."}`),
			reads, onDatabases(dbListMemories)),
		define("forget", "Forget",
			"Forget memories kept in the person's own database: one by its id (memory), or every one with a tag (tag) - at once, asking "+
				"nobody. Answers how many were forgotten. The database's Undo and its restore to a time bring them back. Needs a key that may "+
				"change databases.",
			object([]string{"database"},
				pDatabase,
				`"memory":{"type":"string","minLength":1,"description":"The memory's id (mem_...)."}`,
				`"tag":{"type":"string","minLength":1,"maxLength":64,"description":"Forget every memory with this tag."}`),
			destroys, onDatabases(dbForget)),
	}
}

type dbRememberArgs struct {
	Database  string          `json:"database"`
	Text      string          `json:"text"`
	Tags      []string        `json:"tags"`
	Meta      json.RawMessage `json:"meta"`
	Embedding []float64       `json:"embedding"`
	TTLS      *int64          `json:"ttl_s"`
}

func (x *dbRememberArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Text) == "" {
		return inputf("give what to remember as text")
	}
	return nil
}

// The route's own: what is given goes as it came, and the route holds it to its rules.
func dbRemember(ctx context.Context, a *dbAPI, x *dbRememberArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"text": x.Text}
	if len(x.Tags) > 0 {
		body["tags"] = x.Tags
	}
	if len(x.Meta) > 0 && string(x.Meta) != "null" {
		body["meta"] = x.Meta
	}
	if x.Embedding != nil {
		body["embedding"] = x.Embedding
	}
	if x.TTLS != nil {
		body["ttl_s"] = *x.TTLS
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/memory", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbRecallArgs struct {
	Database  string    `json:"database"`
	Query     string    `json:"query"`
	Tags      []string  `json:"tags"`
	Embedding []float64 `json:"embedding"`
	Limit     *int      `json:"limit"`
}

func (x *dbRecallArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.Query) == "" && x.Embedding == nil {
		return inputf("give what to recall: a query, an embedding or both")
	}
	return nil
}

func dbRecall(ctx context.Context, a *dbAPI, x *dbRecallArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if strings.TrimSpace(x.Query) != "" {
		body["query"] = x.Query
	}
	if len(x.Tags) > 0 {
		body["tags"] = x.Tags
	}
	if x.Embedding != nil {
		body["embedding"] = x.Embedding
	}
	if x.Limit != nil {
		body["limit"] = *x.Limit
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/memory/recall", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbListMemoriesArgs struct {
	Database string `json:"database"`
	Tag      string `json:"tag"`
	Limit    *int   `json:"limit"`
	After    string `json:"after"`
}

func (x *dbListMemoriesArgs) check() error {
	return dbWhichDatabase(x.Database)
}

func dbListMemories(ctx context.Context, a *dbAPI, x *dbListMemoriesArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.Tag != "" {
		q.Set("tag", x.Tag)
	}
	if x.Limit != nil {
		q.Set("limit", strconv.Itoa(*x.Limit))
	}
	if x.After != "" {
		q.Set("after", x.After)
	}
	raw, err := a.get(ctx, path+"/memory", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, true)
}

type dbForgetArgs struct {
	Database string `json:"database"`
	Memory   string `json:"memory"`
	Tag      string `json:"tag"`
}

func (x *dbForgetArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if (x.Memory == "") == (x.Tag == "") {
		return inputf("say what to forget: a memory by its id, or every memory with a tag - one of the two")
	}
	return nil
}

// One memory by its id, in the route's path as wm puts one there; or a tag's, as the route's query.
func dbForget(ctx context.Context, a *dbAPI, x *dbForgetArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	target, q := path+"/memory", url.Values{"tag": {x.Tag}}
	if x.Memory != "" {
		id, err := dbSegment("memory", x.Memory)
		if err != nil {
			return nil, err
		}
		target, q = path+"/memory/"+id, nil
	}
	raw, err := a.send(ctx, http.MethodDelete, target, q, nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
