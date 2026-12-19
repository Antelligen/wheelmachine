package main

import (
	"context"
	"net/url"
	"strconv"
)

// What took a database's time, as the hosted server's query_stats: its route of the public API, read as the key reads. What to
// put first and how many are sent on as they are said, where they are, for the route to hold to its own rules.

// The tool of what took a database's time, as the hosted server lists it.
func databaseStatsTools() []tool {
	return []tool{
		define("query_stats", "What took a database's time",
			"The statements a database ran that took the most time, by total (in all), mean (each time), max (at most) or calls (how often): "+
				"each with its calls, its times in milliseconds, the rows it gave or changed, how much of what it read was in memory, and the "+
				"role it ran as. Constants are written $1 and the like, so no value of a row is in them. Use it to find what to index: a "+
				"statement that reads many rows slowly and often is the first to look at. Read only.",
			object([]string{"database"},
				pDatabase,
				`"sort":{"type":"string","enum":["total","mean","max","calls"],"default":"total","description":"What to put first."}`,
				`"limit":{"type":"integer","minimum":1,"maximum":100,"default":20,"description":"How many statements."}`),
			reads, onDatabases(dbQueryStats)),
	}
}

type dbQueryStatsArgs struct {
	Database string `json:"database"`
	Sort     string `json:"sort"`
	Limit    *int   `json:"limit"`
}

func (x *dbQueryStatsArgs) check() error { return dbWhichDatabase(x.Database) }

func dbQueryStats(ctx context.Context, a *dbAPI, x *dbQueryStatsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if x.Sort != "" {
		q.Set("sort", x.Sort)
	}
	if x.Limit != nil {
		q.Set("limit", strconv.Itoa(*x.Limit))
	}
	raw, err := a.get(ctx, path+"/query-stats", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
