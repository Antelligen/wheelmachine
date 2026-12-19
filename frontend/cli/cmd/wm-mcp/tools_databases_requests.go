package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// A database's request log, as the hosted server's tool of it: an agent reads what a database's own address answered - each
// request's method, path, status, time and caller - to find what fails, what is slow and who calls, as a person reads the
// database's Logs in the dashboard. It is made of the log's route of the public API.

// The tool of a database's request log, as the hosted server lists it.
func databaseRequestsTools() []tool {
	return []tool{
		define("get_request_logs", "Read a database's request log",
			"The requests a database's own address answered - its REST API, sign-in, storage, GraphQL and live updates - the newest first: "+
				"when, the method, the path (never its query), the status, how long it took in milliseconds, who called (public key, secret key, "+
				"user or none - or secret key from a browser, refused) and from which address. Kept 7 days. Filter by status (4xx, 5xx...) or a "+
				"path's start.",
			object([]string{"database"},
				pDatabase,
				`"limit":{"type":"integer","minimum":1,"maximum":500,"default":100,"description":"How many, the newest first."}`,
				`"status":{"type":"string","description":"2xx, 3xx, 4xx, 5xx, or one status such as 404."}`,
				`"path":{"type":"string","maxLength":200,"description":"Only the paths that begin with this, such as /rest/v1/orders."}`,
				`"before":{"type":"integer","minimum":1,"description":"next_before of the page before, for older requests."}`),
			reads, onDatabases(dbGetRequestLogs)),
	}
}

type dbRequestLogArgs struct {
	Database string `json:"database"`
	Limit    int    `json:"limit"`
	Status   string `json:"status"`
	Path     string `json:"path"`
	Before   int64  `json:"before"`
}

func (x *dbRequestLogArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

// The log as its route gives it, filtered in the route's query by what the tool is told: a filter not said, or a 0, is left out,
// so that the route's own default stands.
func dbGetRequestLogs(ctx context.Context, a *dbAPI, x *dbRequestLogArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.Limit > 0 {
		q.Set("limit", strconv.Itoa(x.Limit))
	}
	if x.Status != "" {
		q.Set("status", x.Status)
	}
	if x.Path != "" {
		q.Set("path", x.Path)
	}
	if x.Before > 0 {
		q.Set("before", strconv.FormatInt(x.Before, 10))
	}
	raw, err := a.get(ctx, path+"/requests", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
