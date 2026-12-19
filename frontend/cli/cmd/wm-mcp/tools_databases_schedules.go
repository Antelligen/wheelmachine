package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// A database's schedules, as the hosted server's tools of them: list_schedules, set_schedule, delete_schedule, get_schedule_runs
// and run_schedule. A schedule is SQL that runs by itself, in the database itself, on a schedule - a cron line in UTC, or @hourly
// and its kind - one statement or a list of steps run in order in one transaction; each run is held to the database's rules, and a
// run that would break one is taken back by itself. Each tool is made of its route of the public API, held to what the key may do:
// a key that may not change databases is refused set_schedule, delete_schedule and run_schedule, and an agent changes or takes out
// only the schedules agents set.

// The tools of a database's schedules, as the hosted server lists them.
func databaseSchedulesTools() []tool {
	return []tool{
		define("list_schedules", "List a database's schedules",
			"The database's schedules, by name: each with when it runs (a cron line in UTC, or @hourly, @daily, @weekly, @monthly, @yearly), "+
				"its SQL (one statement, or the list of its steps), whether it runs (active), who set it last (an agent or a person) and when, "+
				"its next run, and its last run - ok with the rows it changed, failed with its error and step, or rolled_back with the rule it "+
				"broke. Every run is held to the database's rules. Answers {\"object\":\"list\",\"data\":[schedule...]}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListSchedules)),
		define("set_schedule", "Set a database's schedule",
			"Add a schedule to a database, or change one: SQL that runs by itself, in the database, as its owner role, when its cron line "+
				"says - in UTC, at most once a minute: \"*/15 * * * *\", \"0 2 * * *\", or @hourly, @daily, @weekly, @monthly, @yearly. sql is one "+
				"statement, or a list of steps run in order; each run is one transaction, held to the database's rules after its SQL: a step "+
				"that fails, or a rule that breaks, takes the whole run back by itself, and the run names the step or the rule. No step may end "+
				"or begin a transaction (VACUUM, CREATE INDEX CONCURRENTLY and their kind cannot run in one). A change keeps what it does not "+
				"give: {\"active\": false} pauses a schedule, {\"active\": true} resumes it. At most 50 schedules a database. A schedule a person "+
				"set is changed by a person alone. Needs a key that may change databases.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The schedule's name, in small letters, digits and underscores: nightly_rollup."}`,
				`"when":{"type":"string","minLength":1,"maxLength":100,"description":"A cron line of five fields in UTC - minute, hour, day of month, month, day of week - or @hourly, @daily, @weekly, @monthly or @yearly."}`,
				`"sql":{"anyOf":[{"type":"string","minLength":1},{"type":"array","minItems":1,"maxItems":20,"items":{"type":"string","minLength":1}}],"description":"One string of SQL, or a list of steps run in order in one transaction: at most 10,000 characters in all."}`,
				`"active":{"type":"boolean","description":"Whether it runs: false pauses it, true resumes it. A schedule added runs unless this says not."}`),
			changes, onDatabases(dbSetSchedule)),
		define("delete_schedule", "Delete a database's schedule",
			"Take a schedule out of a database, with its runs: it runs no more. An agent takes out only the schedules agents set; a person's "+
				"is taken out by a person alone. Needs a key that may change databases.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The schedule's name, in small letters, digits and underscores: nightly_rollup."}`),
			destroys, onDatabases(dbDeleteSchedule)),
		define("get_schedule_runs", "Read a schedule's runs",
			"A schedule's last 100 runs, the newest first: each with when it began and ended, how long it took, and what it came to - ok "+
				"with the rows it changed; failed with its error and, of a list of steps, the step that failed; rolled_back with the rule of the "+
				"database it broke and its first rows; or running. Nothing of a run that did not end ok was kept. Answers "+
				"{\"object\":\"list\",\"data\":[run...]}.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The schedule's name, in small letters, digits and underscores: nightly_rollup."}`),
			reads, onDatabases(dbGetScheduleRuns)),
		define("run_schedule", "Run a database's schedule now",
			"Run a schedule once, now, as its schedule would run it: its SQL in one transaction, held to the database's rules after it - a "+
				"step that fails or a rule that breaks takes the run back by itself - for at most 20 seconds. Answers the run, which is kept "+
				"with its others. A paused schedule runs so too; one that is running already is refused. Needs a key that may change databases.",
			object([]string{"database", "name"},
				pDatabase,
				`"name":{"type":"string","pattern":"^[a-z0-9_]{1,63}$","description":"The schedule's name, in small letters, digits and underscores: nightly_rollup."}`),
			makes, onDatabases(dbRunSchedule)),
	}
}

// A schedule's name, as the API takes one: small letters, digits and underscores, at most 63 - nightly_rollup.
var dbScheduleName = regexp.MustCompile(`^[a-z0-9_]{1,63}$`)

func dbListSchedules(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/schedules", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbSetScheduleArgs struct {
	Database string          `json:"database"`
	Name     string          `json:"name"`
	When     *string         `json:"when"`
	SQL      json.RawMessage `json:"sql"`
	Active   *bool           `json:"active"`
}

func (x *dbSetScheduleArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbScheduleName.MatchString(x.Name) {
		return inputf("name the schedule in small letters, digits and underscores, at most 63: nightly_rollup")
	}
	if x.When == nil && len(bytes.TrimSpace(x.SQL)) == 0 && x.Active == nil {
		return inputf("give the schedule's when and sql - or, to pause or resume one, active")
	}
	return nil
}

// Only what is given is sent, as a change keeps what it does not give; sql goes as it came - one string, or a list of steps - for
// the route to read.
func dbSetSchedule(ctx context.Context, a *dbAPI, x *dbSetScheduleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if x.When != nil {
		body["when"] = *x.When
	}
	if len(bytes.TrimSpace(x.SQL)) > 0 {
		body["sql"] = x.SQL
	}
	if x.Active != nil {
		body["active"] = *x.Active
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/schedules/"+x.Name, nil, body)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A schedule named: what delete_schedule, get_schedule_runs and run_schedule are given.
type dbScheduleArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
}

func (x *dbScheduleArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbScheduleName.MatchString(x.Name) {
		return inputf("say which schedule: its name, in small letters, digits and underscores")
	}
	return nil
}

// The route answers nothing for a schedule taken out, so the tool says which schedule of which database it was, as the hosted
// server says it.
func dbDeleteSchedule(ctx context.Context, a *dbAPI, x *dbScheduleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if _, err := a.send(ctx, http.MethodDelete, path+"/schedules/"+x.Name, nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"database": strings.TrimPrefix(path, "/v1/databases/"), "schedule": x.Name, "deleted": true}, nil
}

func dbGetScheduleRuns(ctx context.Context, a *dbAPI, x *dbScheduleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/schedules/"+x.Name+"/runs", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbRunSchedule(ctx context.Context, a *dbAPI, x *dbScheduleArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/schedules/"+x.Name+"/run", nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
