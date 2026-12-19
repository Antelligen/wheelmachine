package main

import (
	"context"
	"net/http"
)

// A forecast of what a query's numbers will be next, as the hosted server's forecast tool asks it: of the database's forecast
// route of the public API, which reads what the key reads and changes no row.

// The tool of a database's forecasts, as the hosted server lists it.
func databaseForecastTools() []tool {
	return []tool{
		define("forecast", "Forecast a series",
			"Forecast what a query's numbers will be next: daily sales, signups an hour, stock a week. Give a query that answers a time and "+
				"a number for each row - and a third column naming the series each row is of, such as a store, where there are several (at most "+
				"100). Each series is fitted by itself (Holt-Winters with a damped trend, its step and its season read from its times) and "+
				"forecast horizon steps on, each point with the low and high it falls between with the chance confidence (0.9). history adds its "+
				"last steps as fitted, for a chart. Rows of one time are added together; a step with no row is filled in. With each_column, "+
				"a query of a time and then one number or more - sign-ups and trials a day - has each number column forecast as a series of its "+
				"own, named by its column. Read only: it runs as your key reads, with run_sql's limits. In the database's own SQL it is "+
				"SELECT * FROM wheelbase.forecast('<query>', <horizon>).",
			object([]string{"database", "sql"},
				pDatabase,
				`"sql":{"type":"string","minLength":1,"maxLength":100000,"description":"A query answering a time, a number, and optionally a series' name - or, with each_column, a time and its numbers: SELECT day, sum(total) FROM orders GROUP BY 1."}`,
				`"horizon":{"type":"integer","minimum":1,"maximum":1000,"default":30,"description":"How many steps ahead."}`,
				`"confidence":{"type":"number","minimum":0.5,"maximum":0.999,"default":0.9,"description":"The chance each forecast point is between its low and high."}`,
				`"season":{"type":"integer","minimum":0,"maximum":1000,"description":"The steps of one season (7 for days in a week); 0 for none. Read from the step where not given."}`,
				`"history":{"type":"integer","minimum":0,"maximum":1000,"default":0,"description":"How many of its last steps to give back as fitted."}`,
				`"each_column":{"type":"boolean","default":false,"description":"Each number column after the time a series of its own, named by its column - two of one name by their order, count and count 2: SELECT day, count(*) AS sign_ups, count(*) FILTER (WHERE trial) AS trials FROM accounts GROUP BY 1."}`),
			reads, onDatabases(dbForecast)),
	}
}

type dbForecastArgs struct {
	Database   string   `json:"database"`
	SQL        string   `json:"sql"`
	Horizon    *int     `json:"horizon"`
	Confidence *float64 `json:"confidence"`
	Season     *int     `json:"season"`
	History    *int     `json:"history"`
	EachColumn *bool    `json:"each_column"`
}

func (x *dbForecastArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.SQL == "" {
		return inputf("give sql: a query that answers a time and a number for each row")
	}
	return nil
}

// The route's own: it reads each value again and says what is wrong in words, so each one given is sent as it is - a nought
// among them - and none that is not.
func dbForecast(ctx context.Context, a *dbAPI, x *dbForecastArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"sql": x.SQL}
	if x.Horizon != nil {
		body["horizon"] = *x.Horizon
	}
	if x.Confidence != nil {
		body["confidence"] = *x.Confidence
	}
	if x.Season != nil {
		body["season"] = *x.Season
	}
	if x.History != nil {
		body["history"] = *x.History
	}
	if x.EachColumn != nil {
		body["each_column"] = *x.EachColumn
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/forecast", nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
