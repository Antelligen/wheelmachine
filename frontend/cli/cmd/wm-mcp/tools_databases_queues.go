package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// A database's message queues, as the hosted server's tools of them: an agent lists a database's queues, makes one - with a
// limit to how often a message is taken and a function that does its messages - puts messages in, looks at them, takes them and is done with them, puts back those that
// failed, and drops a queue - after a snapshot that undoes it - as a key that changes databases does, through the queues' routes
// of the public API.

// A queue's name, as its extension takes one: a small letter first, then small letters, digits and _, 47 at the most (its
// tables are q_ and a_ and the name). It is the API's own rule, held to here before a name is put in a route.
var dbQueueName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,46}$`)

// The tools of a database's message queues, as the hosted server lists them.
func databaseQueuesTools() []tool {
	return []tool{
		define("list_queues", "List a database's queues",
			"A database's message queues, each with how many messages wait (length), the ages in seconds of its oldest and newest, and how "+
				"many were ever put in; with a limit, how often a message is taken before it is set aside (tries), the queue those wait in "+
				"(failed_queue) and how many do (failed); with a function, which one does its messages and what it did (worker). on is false "+
				"until its first queue is made.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListQueues)),
		define("create_queue", "Make a queue",
			"Make a durable message queue in the database (its pgmq extension is put in by the first), or change the limit or the function of "+
				"one that is there. unlogged: faster, and emptied by a crash. tries: a message taken this often and never deleted is set aside in the queue "+
				"<name>_failed, so a job that never ends well stops going round (1 to 100; 0: no limit). alert: your person is told as messages "+
				"fail, at most once an hour. function: one of the database's server functions does the messages, so that nobody takes them - "+
				"each is POSTed to it as {queue, id, tries, enqueued_at, message}, deleted once it answers 2xx, and given again later where it "+
				"does not ('': no function). at_once: how many it does at once (1 to 20; 5). What you leave out stays as it was.",
			object([]string{"database", "queue"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"unlogged":{"type":"boolean"}`,
				`"tries":{"type":"integer","minimum":0,"maximum":100}`,
				`"alert":{"type":"boolean"}`,
				`"function":{"type":"string","pattern":"^([A-Za-z][A-Za-z0-9_-]{0,63})?$"}`,
				`"at_once":{"type":"integer","minimum":1,"maximum":20}`),
			makes, onDatabases(dbCreateQueue)),
		define("drop_queue", "Drop a queue",
			"Drop a queue with its messages and archive. A snapshot of the database is taken first, which undoes it: its id is said.",
			object([]string{"database", "queue"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`),
			annotations{DestructiveHint: true}, onDatabases(dbDropQueue)),
		define("send_to_queue", "Put messages in a queue",
			"Put 1 to 100 messages in a queue, each any JSON value, unseen for delay_s first (0 to 86400). Answers their ids.",
			object([]string{"database", "queue", "messages"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"messages":{"type":"array","minItems":1,"maxItems":100,"items":{}}`,
				`"delay_s":{"type":"integer","minimum":0,"maximum":86400}`),
			makes, onDatabases(dbSendToQueue)),
		define("peek_queue", "Look at a queue's messages",
			"Look at a queue's messages, the oldest first, taking none: those taken and hidden too, or the archive's (archived). A failed "+
				"queue's say where they failed, and how often they were taken (failed). limit 1 to 100 (20).",
			object([]string{"database", "queue"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":100}`,
				`"archived":{"type":"boolean"}`),
			reads, onDatabases(dbPeekQueue)),
		define("read_queue", "Take messages from a queue",
			"Take messages from a queue, the oldest first (limit 1 to 100; 1), each hidden from other takers for hide_s (1 to 43200; 30). "+
				"Delete each once done with delete_queue_message, or it shows again for another - and, in a queue with a limit, is set aside "+
				"once it was taken that often.",
			object([]string{"database", "queue"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":100}`,
				`"hide_s":{"type":"integer","minimum":1,"maximum":43200}`),
			makes, onDatabases(dbReadQueue)),
		define("delete_queue_message", "Be done with a queue's message",
			"Delete a message once it is done with, or keep it in the queue's archive (archive).",
			object([]string{"database", "queue", "id"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"id":{"type":"integer","minimum":1}`,
				`"archive":{"type":"boolean"}`),
			annotations{DestructiveHint: true}, onDatabases(dbDeleteQueueMessage)),
		define("put_back_messages", "Put failed messages back",
			"Put messages that failed in a queue with a limit back in it, their count begun anew: those whose ids you give, as they are in "+
				"its failed queue, or all of them, 1000 a call. Answers their ids in the queue, and how many failed ones are left.",
			object([]string{"database", "queue"},
				pDatabase,
				`"queue":{"type":"string","pattern":"^[a-z][a-z0-9_]{0,46}$","description":"The queue's name: a small letter, then small letters, digits and _."}`,
				`"ids":{"type":"array","minItems":1,"maxItems":100,"items":{"type":"integer","minimum":1}}`),
			makes, onDatabases(dbPutBackMessages)),
	}
}

// A queue's tool's arguments: the database and the queue, and what each tool says besides.
type dbQueueArgs struct {
	Database string            `json:"database"`
	Queue    string            `json:"queue"`
	Unlogged bool              `json:"unlogged"`
	Tries    *int              `json:"tries"`
	Alert    *bool             `json:"alert"`
	Function *string           `json:"function"`
	AtOnce   *int              `json:"at_once"`
	IDs      []int64           `json:"ids"`
	Messages []json.RawMessage `json:"messages"`
	DelayS   int               `json:"delay_s"`
	Limit    int               `json:"limit"`
	HideS    int               `json:"hide_s"`
	Archived bool              `json:"archived"`
	ID       int64             `json:"id"`
	Archive  bool              `json:"archive"`
}

func (x *dbQueueArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

// The queue's own path, where the tool names one: its database found first, as the hosted server finds it, and then the queue's
// name held to its rule, so that it is never more than one part of the route.
func (x *dbQueueArgs) path(ctx context.Context, a *dbAPI) (string, error) {
	base, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return "", err
	}
	if !dbQueueName.MatchString(x.Queue) {
		return "", inputf("say which queue: a small letter, then small letters, digits and _")
	}
	return base + "/queues/" + x.Queue, nil
}

func dbListQueues(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/queues", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A queue made, or its limit or function changed: unlogged is sent as it is said, false where it is not, and tries, alert, function
// and at_once only where they are said, a 0, a false and an empty function among them.
func dbCreateQueue(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"unlogged": x.Unlogged}
	if x.Tries != nil {
		body["tries"] = *x.Tries
	}
	if x.Alert != nil {
		body["alert"] = *x.Alert
	}
	if x.Function != nil {
		body["function"] = *x.Function
	}
	if x.AtOnce != nil {
		body["at_once"] = *x.AtOnce
	}
	raw, err := a.send(ctx, http.MethodPut, path, nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// Failed messages put back: those whose ids are said, or, where none are, as many of them as the route puts back in a call.
func dbPutBackMessages(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if len(x.IDs) > 0 {
		body["ids"] = x.IDs
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/put-back", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A queue dropped, said in the tool's own words whatever the route answers: the route takes a snapshot of the database first,
// and says its id in Wheelmachine-Snapshot - which undo_change takes to undo the drop.
func dbDropQueue(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	_, header, err := a.c.RawWithHeader(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return nil, err
	}
	snap := header.Get("Wheelmachine-Snapshot")
	return map[string]any{"dropped": x.Queue, "snapshot": snap,
		"undo": "undo_change with snapshot " + snap + " brings the database back to just before the drop"}, nil
}

// Messages put in as they are given, each any JSON value, and delay_s always sent: 0, unseen for no time, where it is not said.
func dbSendToQueue(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/messages", nil, map[string]any{"messages": x.Messages, "delay_s": x.DelayS})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A queue's messages looked at, none taken: the limit and the archive in the query only where they are said, the route's own
// default standing where they are not.
func dbPeekQueue(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.Limit > 0 {
		q.Set("limit", strconv.Itoa(x.Limit))
	}
	if x.Archived {
		q.Set("archived", "true")
	}
	raw, err := a.get(ctx, path+"/messages", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// Messages taken: how many, and for how long they are hidden from other takers, where they are said; the route's own defaults
// where they are not.
func dbReadQueue(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if x.Limit > 0 {
		body["limit"] = x.Limit
	}
	if x.HideS > 0 {
		body["hide_s"] = x.HideS
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/read", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A message done with: deleted, or kept in the queue's archive, and said so in the tool's own words.
func dbDeleteQueueMessage(ctx context.Context, a *dbAPI, x *dbQueueArgs) (any, error) {
	path, err := x.path(ctx, a)
	if err != nil {
		return nil, err
	}
	if x.ID < 1 {
		return nil, inputf("say which message: its id")
	}
	var q url.Values
	if x.Archive {
		q = url.Values{"archive": {"true"}}
	}
	if _, err := a.send(ctx, http.MethodDelete, path+"/messages/"+strconv.FormatInt(x.ID, 10), q, nil); err != nil {
		return nil, err
	}
	done := "deleted"
	if x.Archive {
		done = "archived"
	}
	return map[string]any{done: x.ID, "queue": x.Queue}, nil
}
