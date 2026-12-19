package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"wheelmachine/frontend/cli/api"
)

// A team's databases (Wheelbase): every tool the hosted MCP server offers of them, with the same names, input fields, words and
// answers - each made of calls to the public API by their routes (api.Client.Raw), so that each is held to what the key may do,
// and is marked as an agent's call (main.go clientOptions), as the hosted server's are. A step its person's rules make wait for
// their OK answers the request the API answered, with where it waits for them, and is never approved here. The hosted server's
// test (TestEveryDatabaseToolIsWmMcps) holds the two alike: a tool changed there is changed here, word for word. tools/list gives
// them only where databases are open to the key's account, as the hosted server lists them (server.go databasesOpenTo); they are
// called by name either way, and answer the API's not_open where they are not.
//
// The handlers are the hosted server's, made of the same calls in the same order and answering the same JSON: what a route
// answers is given on as plain JSON (dbPlain) - its keys in the API's order, its characters as they are.

// databaseTools is every tool of a team's databases, in the order the hosted server lists them.
func databaseTools() []tool {
	return slices.Concat(
		databaseCoreTools(), databaseAIColumnsTools(), databaseAskTools(), databaseAsksTools(), databaseCatalogTools(),
		databaseConnectorsTools(), databaseCorsTools(), databaseDashboardsTools(), databaseEmbeddingsTools(), databaseExtensionsTools(),
		databaseForecastTools(), databaseFunctionsTools(), databaseHistoryTools(), databaseKitsTools(), databaseMemoryTools(),
		databaseOpenTools(), databaseQueuesTools(), databaseReplicasTools(), databaseRequestsTools(), databaseRulesTools(),
		databaseSandboxesTools(), databaseSchedulesTools(), databaseSecurityTools(), databaseSharesTools(), databaseSigninTools(),
		databaseSigninEmailsTools(), databaseSizesTools(), databaseSnapshotsTools(), databaseSQLTools(), databaseStatsTools(),
		databaseStorageTools(), databaseTablesTools(), databaseWebhooksTools(),
	)
}

// The one argument nearly every tool of a database takes: which database.
const pDatabase = `"database":{"type":"string","minLength":1,"description":"The database's id (db_...) or its name."}`

// The tools of a database itself - making it, reading it, its SQL, its tables, pausing it and its forks - as the hosted server
// lists them.
func databaseCoreTools() []tool {
	return []tool{
		define("list_databases", "List databases",
			"The team's databases you see, newest first, 200 a page, each with its address, state, size and place. Answers "+
				"{\"object\":\"list\",\"data\":[database...],\"next\":...}: where next is not null there are more, and after given it "+
				"answers the page after.",
			object(nil,
				`"project":{"type":"string","description":"Only this team's: an id (prj_...) or a name."}`,
				`"after":{"type":"string","minLength":1,"description":"The next of the page before."}`),
			reads, onDatabases(dbListDatabases)),
		define("get_database", "Get a database",
			"One database as it is now, and how to connect to it: its address, the two ports, the user and the public key. Never its "+
				"password, nor a secret key.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetDatabase)),
		define("create_database", "Make a database",
			"Make a database for a team, at an address of its name, and answer it once it runs, with its size's price (charged by the minute "+
				"while it runs). Its password is made at random and told to nobody. Needs a key that may change databases.",
			object([]string{"name"},
				`"name":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"Its name, and its address's first part where that is free: small letters, digits and single dashes."}`,
				`"project":{"type":"string","description":"Its team: an id (prj_...) or a name; the account's first when left out."}`,
				`"place":{"type":"string","default":"helsinki","description":"Where it runs: a region id from list_regions."}`,
				`"size":{"type":"string","enum":["hobby","launch","growth","scale","premium","max","ultra","ultra-16","ultra-32","ultra-48","ultra-64"],"description":"Its size: list_database_sizes gives each one's specifications and price. Ultra 16 and above are by arrangement (contact us): never offer them as ready to make. Hobby for a free account; Launch (the default) and up for a paid one."}`,
				`"cpus":{"type":"integer","enum":[2,4,8],"description":"Older: its CPUs with 2 GB of memory each, and no size. Leave it out and say a size."}`),
			makes, onDatabases(dbCreateDatabase)),
		define("get_connection", "Get a database's connection",
			"How to connect to a database: its address, its session port and its transaction port, the user, the database and TLS, and its "+
				"public key. Never its password, nor a secret key: ask the person for the password and never write it into code or a file.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetConnection)),
		define("run_sql", "Run SQL (read only)",
			"Run SQL in a database and get its last result: each column's name and type, the first rows (at most 1,000, in at most 1 MiB, "+
				"with truncated true where more came) or PostgreSQL's error. For an agent it only READS: it runs as the database's read-only "+
				"role, and anything that writes - insert, update, delete, DDL, a migration - is refused by the database. A masked column "+
				"(get_catalog) comes back masked to you - a***@***.com, ***, a hash - as the database enforces it: read it by its table's name, "+
				"and public.table.column of a masked one is refused. There is no tool that writes a person's data: changes to a database are "+
				"made by a person. A statement may run for 20 seconds; at most 60 asks a minute. With engine \"analytics\" it runs one SELECT on "+
				"the column copies of the tables whose analytics are on (set_table_analytics), naming each table as you would: far faster over "+
				"many rows, and as fresh as each copy (list_analytics_tables). On the analytics engine it reads a linked bucket's files where "+
				"they are too (list_bucket_links), joined with the copies: read_parquet('link://<name>/<path>'), read_csv, read_json or "+
				"iceberg_scan the same way, a glob in the path among them; and a public https:// file by its address. "+dbPagesWords,
			object([]string{"database"},
				pDatabase,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL to run: one or more statements; the last one's result comes back. Left out with cursor."}`,
				`"engine":{"type":"string","enum":["database","analytics"],"default":"database","description":"Where it runs: the database itself, or the column copies of the tables whose analytics are on - one SELECT, read only."}`,
				dbPagesProperties),
			reads, onDatabases(dbRunSQL)),
		define("check_sql", "Check SQL before it is run",
			"Check SQL in a database before you ask a person to run it, and mend it yourself by what comes back. It is tried in the database "+
				"as its owner would run it and always rolled back: nothing it does is kept, and no row comes back. Answers "+
				"{\"object\":\"sql_check\",\"ok\":bool,\"findings\":[{code,severity,table?,column?,policy?,reason,fix}]}: ok is true where the database "+
				"would accept it as it is. Findings of severity error are what the database refuses - SQL that would leave a table or a function "+
				"open to strangers (codes beginning leak_), or any other error (sql_error, with its SQLSTATE); warnings are what costs "+
				"(rls_auth_uid_per_row: write (select auth.uid()) in a policy, and not auth.uid(), which is evaluated on every row; rls_off: a "+
				"table the SQL makes and never turns row level security on for). Leave out BEGIN, COMMIT, ROLLBACK and SAVEPOINT. A check runs "+
				"for 5 seconds at most; it counts with run_sql's 60 asks a minute.",
			object([]string{"database", "sql"},
				pDatabase,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL to check: one or more statements."}`),
			reads, onDatabases(dbCheckSQL)),
		define("list_tables", "List tables",
			"The tables, views, materialized views and foreign tables of a schema (public unless you say another), each with its kind, its "+
				"rows as the planner estimates them, the bytes it takes, its primary key's columns and whether row-level security is on. Read "+
				"only: the database's read-only role reads its catalog.",
			object([]string{"database"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The schema."}`),
			reads, onDatabases(dbListTables)),
		define("list_extensions", "List extensions",
			"The extensions a database has installed and those it may turn on, each with its name, its installed and its default version, "+
				"the schema it is in and what it is for. Read only: fixed SQL on the database's read-only role; it installs nothing.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListExtensions)),
		define("describe_table", "Describe a table",
			"One table as it is: its columns (name, type, whether null is allowed, default, identity or generated, whether it is of the "+
				"primary key, and its mask where it has one - a masked column comes back masked to you on every read), its primary key, its "+
				"foreign keys, its indexes, and its row-level security - whether it is on, whether it is forced, and each policy's name and "+
				"command. Read only: it reads the database's catalog.",
			object([]string{"database", "table"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`),
			reads, onDatabases(dbDescribeTable)),
		define("generate_typescript_types", "Generate TypeScript types",
			"A TypeScript `Database` type of a schema (public unless you say another), in the shape of Supabase's generated types: Tables "+
				"with Row, Insert and Update and their Relationships, Views, Functions (Args and Returns, where they are simple) and Enums, and "+
				"the Json type. Answers {\"language\":\"typescript\",\"types\":\"...\"}. Read only: fixed catalog SQL on the database's read-only role.",
			object([]string{"database"},
				pDatabase,
				`"schema":{"type":"string","default":"public","description":"The schema."}`),
			reads, onDatabases(dbGenerateTypeScriptTypes)),
		define("search_vectors", "Search by vector",
			"The nearest rows of a table to a vector, by one of its vector columns (pgvector), nearest first, each with its distance. At "+
				"most 100 rows (10 unless you say). Read only: fixed SQL on the database's read-only role; it writes nothing.",
			object([]string{"database", "table", "column", "vector"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"column":{"type":"string","minLength":1,"description":"Its vector column."}`,
				`"vector":{"type":"array","items":{"type":"number"},"minItems":1,"maxItems":4096,"description":"The vector to be near: as many numbers as the column has dimensions."}`,
				`"k":{"type":"integer","minimum":1,"maximum":100,"default":10,"description":"How many rows."}`,
				`"metric":{"type":"string","enum":["cosine","l2","inner_product"],"default":"cosine","description":"How distance is measured (inner_product's distance is the negative inner product)."}`,
				`"schema":{"type":"string","default":"public","description":"The table's schema."}`,
				`"columns":{"type":"array","items":{"type":"string"},"maxItems":50,"description":"The columns to give back with each row; every column but the vector one when left out."}`),
			reads, onDatabases(dbSearchVectors)),
		define("list_live_tables", "List live tables",
			"The tables of a database, each with whether live updates are on for it: a table's row changes (INSERT, UPDATE, DELETE) reach "+
				"clients subscribed to it - a channel with postgres_changes - only while it is on. A live table says whether its deletes reach "+
				"the people its row rules let read it (deletes.sent); where they do not, deletes.reason says why and deletes.fix is the one line "+
				"of SQL that mends it, to run with run_sql (null where it takes more than a line). It says too whether its changes reach "+
				"anyone who uses the public key or signs in (changes.sent); where they reach no one - its row rules on with none for "+
				"reading that takes them, or only its owner reading it through the API - changes.reason says what to do. Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListLiveTables)),
		define("set_table_live", "Switch a table's live updates",
			"Switch a table's live updates on or off. A table must be switched on before its change events arrive: a client that subscribes "+
				"to a table that is off joins and is sent nothing. Switching on sends nothing new until the table changes, and loses nothing: "+
				"switch it off again to undo it. Switched on, the table keeps whole old rows where it can, so that its deletes are checked "+
				"against its row rules, and the answer says, as list_live_tables does, whether its deletes are sent and, where not, why and the "+
				"line that mends it, and whether its changes reach anyone who uses the public key or signs in and, where not, what to do. "+
				"Needs a key that may change databases; in an organisation, one of someone who governs the database's team.",
			object([]string{"database", "table", "live"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"live":{"type":"boolean","description":"true to switch live updates on, false to switch them off."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`),
			changes, onDatabases(dbSetTableLive)),
		define("list_analytics_tables", "List analytics tables",
			"The tables of a database, each with whether its analytics are on and how fresh its column copy is: state (off, making, ready or "+
				"failed, with error saying why), rows, bytes, fresh_as_of (the moment the copy holds the table as of) and behind (the table "+
				"changed since). Query the copies with run_sql and engine \"analytics\". Read only.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListAnalyticsTables)),
		define("set_table_analytics", "Switch a table's analytics",
			"Switch a table's analytics on or off. On, the database keeps a column copy of the table - made at once, and again once the "+
				"table changes - so that reports over millions of rows answer in seconds or less: query it with run_sql or execute_sql and "+
				"engine \"analytics\", naming the table as you would. Off drops the copy: that is the undo, and nothing of the table changes "+
				"either way. The copy takes the database's disk: one that would leave less than 15% of it free is refused. Needs a key that may "+
				"change databases; in an organisation, one of someone who governs the database's team.",
			object([]string{"database", "table", "on"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table's name."}`,
				`"on":{"type":"boolean","description":"true to switch its analytics on, false to switch them off and drop its copy."}`,
				`"schema":{"type":"string","default":"public","description":"Its schema."}`),
			changes, onDatabases(dbSetTableAnalytics)),
		define("pause_database", "Pause a database",
			"Pause a database: it stops, and is kept as it is. Your person's rules for the database decide (get_database_agent_rules): by "+
				"default it waits for their OK - the answer is a request, state waiting, with a link to show them - and is done once they "+
				"approve; wait for that with database_request.",
			object([]string{"database"},
				pDatabase),
			makes, onDatabases(dbPauseDatabase)),
		define("resume_database", "Resume a database",
			"Start a paused database again. Your person's rules for the database decide (get_database_agent_rules): by default it waits for "+
				"their OK - the answer is a request, state waiting, with a link to show them - and is done once they approve; wait for that with "+
				"database_request.",
			object([]string{"database"},
				pDatabase),
			makes, onDatabases(dbResumeDatabase)),
		define("fork_database", "Fork a database",
			"Make a fork of a database: a copy of it as it is this moment, which is a database of its own - its own address, keys and "+
				"password - where you build, migrate and test freely: run_sql_in_fork writes there, and nothing in the database you forked "+
				"changes. Answers the fork, running, or on its way (state creating: get_database follows it). It runs, pauses when it is quiet "+
				"and is billed by the second as any database; deleting it undoes it. A person turns forks for agents on for each database "+
				"(forks_for.agent_runs): where they are off this is refused - say so to the person and ask them to turn them on. Needs a key "+
				"that may change databases.",
			object([]string{"database"},
				`"database":{"type":"string","minLength":1,"description":"The database to fork: its id (db_...) or its name."}`,
				`"name":{"type":"string","pattern":"^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$","description":"The fork's name; its database's name with -fork-1, -fork-2... when left out."}`),
			makes, onDatabases(dbForkDatabase)),
		define("list_forks", "List a database's forks",
			"The forks of a database you see, newest first, each with its address, state and size, and what it is a fork of (origin). "+
				"Answers {\"object\":\"list\",\"data\":[database...],\"next\":...}.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbListForks)),
		define("run_sql_in_fork", "Run SQL in a fork",
			"Run SQL that may write - inserts, updates, deletes, DDL, a migration - in a fork of a database (fork_database), as the fork's "+
				"own role, and get its last result as run_sql gives it. Only a fork takes it: in any other database it is refused, and nothing a "+
				"person uses is written. Needs a key that may run SQL. A statement may run for 20 seconds; at most 60 asks a minute, run_sql's "+
				"among them. "+dbWriteIDWords,
			object([]string{"database", "sql"},
				`"database":{"type":"string","minLength":1,"description":"The fork's id (db_...) or its name."}`,
				`"sql":{"type":"string","minLength":1,"maxLength":200000,"description":"The SQL to run: one or more statements; the last one's result comes back."}`,
				pWriteID),
			annotations{DestructiveHint: true}, onDatabases(dbRunSQLInFork)),
		define("get_sql_write", "How a write ended",
			"How a write of SQL ended, by its write_id - the one its answer or its refusal gave, or the one you gave it: execute_sql's, "+
				"run_sql_in_fork's, and a person's Run SQL's. Answers the write's own result, as it came, whatever became of that answer on its "+
				"way; or that it is still running (ask again in a moment), or that how it ended is not known; or that none of that id is kept - "+
				"it never ran: send it again under the same write_id, and it runs once. Each write is kept an hour, for the key that ran it alone. "+
				"Ask it, and never run a write again whose answer did not come but under its own write_id.",
			object([]string{"database", "write_id"},
				pDatabase,
				`"write_id":{"type":"string","pattern":"^[A-Za-z0-9_-]{1,64}$","description":"The write's id, as its answer or its refusal gave it, or as you gave it."}`),
			reads, onDatabases(dbGetSQLWrite)),
	}
}

// What a tool that writes with SQL says of its write's id, and its property of it, as the hosted server says them.
const (
	dbWriteIDWords = "Each write is kept an hour under its write_id - one you give, or one made for it, in its answer and its refusal: " +
		"where its answer does not come, or says it timed out, ask get_sql_write how it ended, and never run it again before you know. " +
		"Asked again under the same write_id, it is not run again: the first one's answer comes back."
	pWriteID = `"write_id":{"type":"string","pattern":"^[A-Za-z0-9_-]{1,64}$","description":"Your own id for this write: asked again under it within the hour, it is not run again. One is made for it where it is left out."}`
)

// A write's id as the API takes one.
var dbWriteIDShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// --- the API, as a database tool calls it -------------------------------------------------------------------------------------

// dbAPI is the API as a database tool calls it: by its routes, with the key this server runs with.
type dbAPI struct{ c *api.Client }

// onDatabases makes a database tool's handler of one that calls the API as dbAPI does.
func onDatabases[A any](do func(ctx context.Context, a *dbAPI, x *A) (any, error)) func(ctx context.Context, c *api.Client, x *A) (any, error) {
	return func(ctx context.Context, c *api.Client, x *A) (any, error) { return do(ctx, &dbAPI{c: c}, x) }
}

// A call whose answer is JSON: its body as it came, or the API's refusal. `in`, when not nil, is sent as JSON.
func (a *dbAPI) send(ctx context.Context, method, path string, q url.Values, in any) ([]byte, error) {
	return a.c.Raw(ctx, method, path, q, in)
}

func (a *dbAPI) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	return a.send(ctx, http.MethodGet, path, q, nil)
}

// The id of the database named by idOrName: an id as it is, else the one database of that name, on any page of the list.
func (a *dbAPI) findDatabase(ctx context.Context, idOrName string) (string, error) {
	return a.c.FindDatabase(ctx, idOrName)
}

// The id of the project named by idOrName, as a database's is found.
func (a *dbAPI) findProject(ctx context.Context, idOrName string) (string, error) {
	return a.c.FindProject(ctx, idOrName)
}

// Every item of a list, page by page, each page asked for only when the one before it is used up; a `next` seen before ends the
// walk, so a list that goes round never runs for ever.
func (a *dbAPI) walk(ctx context.Context, path string, yield func(id, name string) bool) error {
	after, seen := "", map[string]bool{}
	for {
		q := url.Values{"limit": {"200"}}
		if after != "" {
			q.Set("after", after)
		}
		raw, err := a.get(ctx, path, q)
		if err != nil {
			return err
		}
		var page struct {
			Data []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"data"`
			Next *string `json:"next"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return unreadable(err)
		}
		for _, v := range page.Data {
			if !yield(v.ID, v.Name) {
				return nil
			}
		}
		if page.Next == nil || *page.Next == "" || seen[*page.Next] {
			return nil
		}
		seen[*page.Next] = true
		after = *page.Next
	}
}

// The route of the database named by idOrName: found as the API finds it. Another account's database is found by no name, and
// by its id is answered as the API answers it - no such database.
func (a *dbAPI) databasePath(ctx context.Context, database string) (string, error) {
	id, err := a.findDatabase(ctx, database)
	if err != nil {
		return "", err
	}
	if _, err := dbSegment("database", id); err != nil {
		return "", err
	}
	return "/v1/databases/" + id, nil
}

// SQL run through the database's own route, as an agent's call: its last result as the API gives it. Never a write, whatever
// the SQL: the route runs every agent's call as the database's read-only role, and `write` is never sent here.
func (a *dbAPI) readSQL(ctx context.Context, path, sql string) (json.RawMessage, error) {
	raw, err := a.send(ctx, http.MethodPost, path+"/sql", nil, map[string]any{"sql": sql})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// A tool's answer where its step was held for the person's OK: the request, with where it waits for them - false for any other.
func (a *dbAPI) databaseHeldAnswer(ctx context.Context, raw []byte) (any, bool) {
	var head struct {
		Object   string `json:"object"`
		ID       string `json:"id"`
		Database string `json:"database"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Object != "request" {
		return nil, false
	}
	plain, err := dbPlain(raw, false)
	if err != nil {
		return nil, false
	}
	return dbWithNote(plain, dbHeldNote(head.ID, a.databaseApproveAt(ctx, head.Database))), true
}

// What a held step's tool says of it: nothing is done yet; where its person approves it; and how to wait for their answer. The
// hosted server says the same.
func dbHeldNote(id, at string) string {
	return "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request " + id + " waits for them to approve or decline it with one press: " + at + " - then wait for their answer " +
		"with database_request and wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, " +
		"and they can undo it. It runs out in a day."
}

// Where a held step waits for its person in the dashboard: its database's Agents page, Waiting for you - opened in the account
// the key acts in, as the hosted server links it.
func (a *dbAPI) databaseApproveAt(ctx context.Context, database string) string {
	at := dashboard + "/wheelbase"
	if api.IsDatabaseID(database) {
		at += "/" + database + "/agents"
	}
	if me, err := a.c.Me(ctx); err == nil && me.Account.ID != "" {
		at += "?account=" + url.QueryEscape(me.Account.ID)
	}
	return at
}

// --- what a tool answers ------------------------------------------------------------------------------------------------------

// An answer of the API's as a tool gives it on: compact, its keys in the API's order, its characters as they are - what a value
// read and written again with SetEscapeHTML(false) reads, without losing the order of an object's keys. With `listed`, a list
// whose data is null is given as an empty one.
func dbPlain(raw []byte, listed bool) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	type level struct {
		object bool
		n      int    // tokens in it so far: in an object, its keys and values in turn
		key    string // the key of the value an object is at
	}
	var stack []level
	values := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, unreadable(err)
		}
		d, isDelim := tok.(json.Delim)
		opens := !isDelim || d == '{' || d == '['
		if len(stack) == 0 && opens {
			if values++; values > 1 {
				return nil, unreadable(errors.New("more than one value"))
			}
		}
		atData := false
		if len(stack) > 0 && opens {
			top := &stack[len(stack)-1]
			switch {
			case top.object && top.n%2 == 1:
				out.WriteByte(':')
				atData = len(stack) == 1 && top.key == "data"
			case top.n > 0:
				out.WriteByte(',')
			}
			if s, ok := tok.(string); ok && top.object && top.n%2 == 0 {
				top.key = s
			}
			top.n++
		}
		switch v := tok.(type) {
		case json.Delim:
			out.WriteByte(byte(v))
			switch v {
			case '{':
				stack = append(stack, level{object: true})
			case '[':
				stack = append(stack, level{})
			default:
				stack = stack[:len(stack)-1]
			}
		case string:
			dbWriteString(&out, v)
		case json.Number:
			out.WriteString(v.String())
		case bool:
			out.WriteString(strconv.FormatBool(v))
		case nil:
			if atData && listed {
				out.WriteString("[]")
			} else {
				out.WriteString("null")
			}
		}
	}
	if values != 1 || len(stack) != 0 {
		return nil, unreadable(errors.New("no whole value"))
	}
	return json.RawMessage(out.Bytes()), nil
}

func dbWriteString(b *bytes.Buffer, s string) {
	var one bytes.Buffer
	enc := json.NewEncoder(&one)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Write(bytes.TrimRight(one.Bytes(), "\n"))
}

// The data of a list the API answered, as the API gives it; an empty list when it gives none.
func dbData(raw []byte) (json.RawMessage, error) {
	var page struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, unreadable(err)
	}
	if len(page.Data) == 0 || string(page.Data) == "null" {
		return json.RawMessage("[]"), nil
	}
	return dbPlain(page.Data, false)
}

// An answer with a note at its end, its characters as they are (a link's & is not written &); any other answer as it is.
func dbWithNote(out any, note string) any {
	raw, ok := out.(json.RawMessage)
	if note == "" || !ok || len(raw) < 2 || raw[len(raw)-1] != '}' {
		return out
	}
	var said bytes.Buffer
	enc := json.NewEncoder(&said)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(note); err != nil {
		return out
	}
	return json.RawMessage(string(raw[:len(raw)-1]) + `,"note":` + strings.TrimRight(said.String(), "\n") + "}")
}

// A string as JSON writes it, as the hosted server writes one it adds to an answer.
func dbQuoted(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// --- what a tool is given -------------------------------------------------------------------------------------------------------

// A name as it may be said back in words: what is not printable as ?, and at most 80 bytes of it, then ...
func dbPrintable(s string) string {
	cut := ""
	for i := range s {
		if i >= 80 {
			s, cut = s[:i], "..."
			break
		}
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s) + cut
}

// An id as a part of a route: it never names another route.
func dbSegment(what, id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#%") ||
		strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", &api.Error{Code: api.CodeInvalidRequest, Detail: fmt.Sprintf("%q is not a %s id", dbPrintable(id), what)}
	}
	return id, nil
}

// Whether s has the shape of an id: the prefix and 26 lower-case letters and digits.
func dbIDShape(s, prefix string) bool {
	if len(s) != len(prefix)+26 || !strings.HasPrefix(s, prefix) {
		return false
	}
	for _, c := range s[len(prefix):] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

// Whether s is an id as the API makes them: the prefix and 26 letters and digits of the API's own, lower-case Crockford base32,
// which has no i, l, o or u. Where the hosted server holds an id to these letters rather than to the shape above, it refuses any
// other in its own words before it looks anything up, and so does wm-mcp.
func dbValidID(s, prefix string) bool {
	if len(s) != len(prefix)+26 || !strings.HasPrefix(s, prefix) {
		return false
	}
	for i := len(prefix); i < len(s); i++ {
		if !strings.ContainsRune("0123456789abcdefghjkmnpqrstvwxyz", rune(s[i])) {
			return false
		}
	}
	return true
}

func dbWhichDatabase(database string) error {
	if strings.TrimSpace(database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

// A name as an identifier of the database's, quoted - 1 to 63 bytes, with no control character and no backslash, the quote
// doubled so that nothing in it ends it.
func dbIdent(what, name string) (string, error) {
	if name == "" || len(name) > 63 || strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f || r == '\\' || r == 0xFFFD }) {
		return "", inputf("%s must be a name of 1 to 63 characters, with no control character and no backslash", what)
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`, nil
}

// The same name as a string of the database's, quoted (a name that has been through dbIdent's rules).
func dbLiteral(name string) string { return "'" + strings.ReplaceAll(name, "'", "''") + "'" }

func dbSchemaOf(schema string) (string, error) {
	if schema == "" {
		return "public", nil
	}
	if _, err := dbIdent("schema", schema); err != nil {
		return "", err
	}
	return schema, nil
}

// A database's name, as the API takes one.
var databaseNameShape = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$`)

const databaseNameWords = "a database's name is small letters, digits and single dashes, at most 40, beginning with a letter and ending with a letter or a digit"

func databaseNamed(name string) bool {
	return databaseNameShape.MatchString(name) && !strings.Contains(name, "--")
}

// Arguments of a tool that takes nothing.
type dbNoArgs struct{}

// Arguments of a tool of one database.
type dbDatabaseArgs struct {
	Database string `json:"database"`
}

func (x *dbDatabaseArgs) check() error {
	if strings.TrimSpace(x.Database) == "" {
		return inputf("say which database: its id (db_...) or its name")
	}
	return nil
}

// --- the tools of a database itself --------------------------------------------------------------------------------------------

type dbListDatabasesArgs struct {
	Project string `json:"project"`
	After   string `json:"after"`
}

func dbListDatabases(ctx context.Context, a *dbAPI, x *dbListDatabasesArgs) (any, error) {
	q := url.Values{"limit": {"200"}}
	if x.Project != "" {
		id, err := a.findProject(ctx, x.Project)
		if err != nil {
			return nil, err
		}
		q.Set("project", id)
	}
	if x.After != "" {
		q.Set("after", x.After)
	}
	raw, err := a.get(ctx, "/v1/databases", q)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbGetDatabase(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	id, err := a.findDatabase(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	if _, err := dbSegment("database", id); err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, "/v1/databases/"+id, nil)
	if err != nil {
		return nil, err
	}
	database, err := dbPlain(raw, false)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"database": database}
	// (how to connect, where it can be: a deleted database has no way in)
	if raw, err := a.get(ctx, "/v1/databases/"+id+"/connect", nil); err == nil {
		if connect, err := dbPlain(raw, false); err == nil {
			out["connect"] = connect
		}
	}
	return out, nil
}

type dbCreateDatabaseArgs struct {
	Name    string `json:"name"`
	Project string `json:"project"`
	Place   string `json:"place"`
	CPUs    *int   `json:"cpus"`
	Size    string `json:"size"`
}

func (x *dbCreateDatabaseArgs) check() error {
	if !databaseNamed(x.Name) {
		return inputf("%s", databaseNameWords)
	}
	return nil
}

func dbCreateDatabase(ctx context.Context, a *dbAPI, x *dbCreateDatabaseArgs) (any, error) {
	ask := map[string]any{"name": x.Name, "place": cmpOr(x.Place, "helsinki"), "password": dbUnsaidPassword(), "wait_s": 60}
	if x.CPUs != nil {
		ask["cpus"] = *x.CPUs
	}
	if x.Size != "" {
		ask["size"] = x.Size
	}
	if x.Project != "" {
		id, err := a.findProject(ctx, x.Project)
		if err != nil {
			return nil, err
		}
		ask["project"] = id
	}
	raw, err := a.send(ctx, http.MethodPost, "/v1/databases", nil, ask)
	if err != nil {
		return nil, err
	}
	made, err := dbPlain(raw, false)
	if err != nil {
		return nil, err
	}
	return dbWithPrice(ctx, a, made), nil
}

// A database's password that nobody is told - not the agent, which never holds one: a capital, a dash, and 32 small letters
// and digits, of three kinds whatever the letters are. The API keeps no more than what checks it, and the words themselves go
// nowhere else.
func dbUnsaidPassword() string {
	var b [20]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("wm-mcp: no randomness for a password: " + err.Error())
	}
	return "W-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

func cmpOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// The signs of the currencies a price is said in; a currency of none is said in dollars.
var dbCurrencySigns = map[string]string{"USD": "$", "GBP": "£", "EUR": "€"}

// A database made as its answer says it, with its price said in a sentence beside it, in the account's currency, as the sizes
// say it (GET /v1/database-sizes); a free size is said to be free. Where the sizes do not say the account's price of it, the
// answer is given as it came: the hosted server then says the dollars of its own list of sizes, and this one says no price of
// its own making.
func dbWithPrice(ctx context.Context, a *dbAPI, made json.RawMessage) any {
	var db map[string]json.RawMessage
	if json.Unmarshal(made, &db) != nil {
		return made
	}
	var size *struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Price struct {
			MonthlyUSD float64 `json:"monthly_usd"`
		} `json:"price"`
	}
	if json.Unmarshal(db["size"], &size) != nil || size == nil {
		return made
	}
	var in *struct {
		Currency string  `json:"currency"`
		Monthly  float64 `json:"monthly"`
		Hourly   float64 `json:"hourly"`
	}
	if raw, err := a.get(ctx, "/v1/database-sizes", nil); err == nil {
		var list struct {
			Data []struct {
				ID      string `json:"id"`
				PriceIn struct {
					Currency string  `json:"currency"`
					Monthly  float64 `json:"monthly"`
					Hourly   float64 `json:"hourly"`
				} `json:"price_in"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &list) == nil {
			for _, s := range list.Data {
				if s.ID == size.ID {
					in = &s.PriceIn
				}
			}
		}
	}
	var price string
	switch {
	case size.Price.MonthlyUSD == 0:
		price = fmt.Sprintf("%s is free.", size.Name)
	case in != nil:
		sign := cmpOr(dbCurrencySigns[in.Currency], "$")
		price = fmt.Sprintf("%s costs %s%.2f a month (%s%.5f an hour), charged by the minute while the database runs.", size.Name, sign, in.Monthly, sign, in.Hourly)
	default:
		return made
	}
	db["price"] = json.RawMessage(dbQuoted(price))
	out, err := json.Marshal(db)
	if err != nil {
		return made
	}
	return json.RawMessage(out)
}

func dbGetConnection(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/connect", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// --- inside a database: through Run SQL's own route ----------------------------------------------------------------------------

type dbRunSQLArgs struct {
	Database string `json:"database"`
	SQL      string `json:"sql"`
	Engine   string `json:"engine"`
	Pages    bool   `json:"pages"`
	Next     string `json:"cursor"`
	// (run_sql_in_fork's alone: its write's own id)
	WriteID string `json:"write_id"`
}

func (x *dbRunSQLArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Next != "" {
		if x.SQL != "" || x.Engine != "" || x.Pages {
			return inputf("a cursor reads the next page of a result: give it with the database alone")
		}
		return nil
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the SQL to run as sql")
	}
	if x.Pages && x.Engine == "analytics" {
		return inputf("pages are a read's of the database itself: leave out engine, or pages")
	}
	return dbEngineChecked(x.Engine)
}

// What run_sql says of a read's pages, and its two properties of them: as the hosted server's tool says them.
const (
	dbPagesWords = "To read past the first 1,000 rows, ask with pages true: the database keeps the whole result - up to 100,000 rows or " +
		"32 MiB, for an hour - and next_cursor comes back where more follows; give it as cursor, with the database alone, for the next " +
		"page, and so on until no next_cursor comes. A result cut there (truncated true, and no next_cursor) held more than is kept: " +
		"narrow the SQL. Pages count apart from the 60 asks a minute."
	dbPagesProperties = `"pages":{"type":"boolean","default":false,"description":"Keep the whole result, to read past its first 1,000 rows by next_cursor."},` +
		`"cursor":{"type":"string","minLength":1,"maxLength":512,"description":"The next page of a result read with pages: next_cursor as it came. Given with the database alone."}`
)

// An engine a tool is given, held to the two there are before anything is asked.
func dbEngineChecked(engine string) error {
	if engine != "" && engine != "database" && engine != "analytics" {
		return inputf("engine is database or analytics")
	}
	return nil
}

func dbRunSQL(ctx context.Context, a *dbAPI, x *dbRunSQLArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	var ask map[string]any
	switch {
	case x.Next != "":
		ask = map[string]any{"cursor": x.Next}
	case x.Pages:
		ask = map[string]any{"sql": x.SQL, "pages": true}
	case x.Engine == "analytics":
		ask = map[string]any{"sql": x.SQL, "engine": x.Engine}
	default:
		return a.readSQL(ctx, path, x.SQL)
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/sql", nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbCheckSQLArgs struct {
	Database string `json:"database"`
	SQL      string `json:"sql"`
}

func (x *dbCheckSQLArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if strings.TrimSpace(x.SQL) == "" {
		return inputf("give the SQL to check as sql")
	}
	return nil
}

// The route's own check of the SQL: what it finds is as the route says it.
func dbCheckSQL(ctx context.Context, a *dbAPI, x *dbCheckSQLArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/check-sql", nil, map[string]any{"sql": x.SQL})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbListTablesArgs struct {
	Database string `json:"database"`
	Schema   string `json:"schema"`
}

func (x *dbListTablesArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	_, err := dbSchemaOf(x.Schema)
	return err
}

// The table editor's list (GET .../tables), of the schema asked for alone: its tables as the route gives them, those of the other
// schemas left out.
func dbListTables(ctx context.Context, a *dbAPI, x *dbListTablesArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	raw, err := a.get(ctx, path+"/tables", nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Object    string            `json:"object"`
		Database  string            `json:"database"`
		Data      []json.RawMessage `json:"data"`
		Truncated bool              `json:"truncated"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, unreadable(err)
	}
	kept := []json.RawMessage{}
	for _, one := range list.Data {
		var t struct {
			Schema string `json:"schema"`
		}
		if json.Unmarshal(one, &t) == nil && t.Schema == schema {
			kept = append(kept, one)
		}
	}
	list.Data = kept
	out, err := json.Marshal(list)
	if err != nil {
		return nil, unreadable(err)
	}
	return dbPlain(out, true)
}

type dbDescribeTableArgs struct {
	Database string `json:"database"`
	Table    string `json:"table"`
	Schema   string `json:"schema"`
}

func (x *dbDescribeTableArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if _, err := dbIdent("table", x.Table); err != nil {
		return err
	}
	_, err := dbSchemaOf(x.Schema)
	return err
}

// The table editor's one table (GET .../tables/{schema}/{table}): the names go in its path, escaped, and the route checks them
// again and reads the table.
func dbDescribeTable(ctx context.Context, a *dbAPI, x *dbDescribeTableArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	raw, err := a.get(ctx, path+"/tables/"+url.PathEscape(schema)+"/"+url.PathEscape(x.Table), nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// The most rows search_vectors gives, how many when it is not told, the most numbers a vector asked for holds and the most
// columns it gives back.
const (
	dbVectorRowsMost    = 100
	dbVectorRowsDefault = 10
	dbVectorDimsMost    = 4096
	dbVectorColumnsMost = 50
)

type dbSearchVectorsArgs struct {
	Database string    `json:"database"`
	Table    string    `json:"table"`
	Column   string    `json:"column"`
	Vector   []float64 `json:"vector"`
	K        *int      `json:"k"`
	Metric   string    `json:"metric"`
	Schema   string    `json:"schema"`
	Columns  []string  `json:"columns"`
}

func (x *dbSearchVectorsArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	// (table before column, whichever is wrong, as the hosted server says it: it reads them in no set order, and a call with one
	// wrong is put right either way)
	for _, w := range [][2]string{{"table", x.Table}, {"column", x.Column}} {
		if _, err := dbIdent(w[0], w[1]); err != nil {
			return err
		}
	}
	if _, err := dbSchemaOf(x.Schema); err != nil {
		return err
	}
	if len(x.Vector) == 0 || len(x.Vector) > dbVectorDimsMost {
		return inputf("vector is 1 to %d numbers", dbVectorDimsMost)
	}
	for _, v := range x.Vector {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return inputf("vector holds numbers alone")
		}
	}
	if x.K != nil && (*x.K < 1 || *x.K > dbVectorRowsMost) {
		return inputf("k is 1 to %d", dbVectorRowsMost)
	}
	switch x.Metric {
	case "", "cosine", "l2", "inner_product":
	default:
		return inputf("metric is cosine, l2 or inner_product")
	}
	if len(x.Columns) > dbVectorColumnsMost {
		return inputf("columns is at most %d names", dbVectorColumnsMost)
	}
	for _, c := range x.Columns {
		if _, err := dbIdent("a column", c); err != nil {
			return err
		}
	}
	return nil
}

// The nearest rows, in fixed SQL: the names quoted, k a number counted here, the operator one of three, and the vector written
// as the numbers it holds - nothing else is let into it. (The route takes SQL alone, with no parameters to bind: a number
// written by strconv is no more than a number.)
func (x *dbSearchVectorsArgs) sql() string {
	schema, _ := dbSchemaOf(x.Schema)
	s, _ := dbIdent("schema", schema)
	t, _ := dbIdent("table", x.Table)
	col, _ := dbIdent("column", x.Column)
	k := dbVectorRowsDefault
	if x.K != nil {
		k = *x.K
	}
	op := map[string]string{"": "<=>", "cosine": "<=>", "l2": "<->", "inner_product": "<#>"}[x.Metric]
	var lit strings.Builder
	lit.WriteString("'[")
	for i, v := range x.Vector {
		if i > 0 {
			lit.WriteByte(',')
		}
		lit.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
	}
	lit.WriteString("]'::vector")
	row := "to_jsonb(r) - " + dbLiteral(x.Column)
	if len(x.Columns) > 0 {
		pairs := make([]string, 0, len(x.Columns))
		for _, c := range x.Columns {
			q, _ := dbIdent("a column", c)
			pairs = append(pairs, dbLiteral(c)+", r."+q)
		}
		row = "jsonb_build_object(" + strings.Join(pairs, ", ") + ")"
	}
	return "SELECT " + row + " AS row, (r." + col + " " + op + " " + lit.String() + ") AS distance FROM " + s + "." + t + " AS r " +
		"ORDER BY r." + col + " " + op + " " + lit.String() + " LIMIT " + strconv.Itoa(k)
}

func dbSearchVectors(ctx context.Context, a *dbAPI, x *dbSearchVectorsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	return a.readSQL(ctx, path, x.sql())
}

// --- live updates and analytics, switched on per table ---------------------------------------------------------------------------

func dbListLiveTables(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/live-tables", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbSetTableLiveArgs struct {
	Database string `json:"database"`
	Table    string `json:"table"`
	Live     *bool  `json:"live"`
	Schema   string `json:"schema"`
}

func (x *dbSetTableLiveArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if _, err := dbIdent("table", x.Table); err != nil {
		return err
	}
	if x.Live == nil {
		return inputf("say live: true to switch live updates on, false to switch them off")
	}
	_, err := dbSchemaOf(x.Schema)
	return err
}

// The route's own: the table's name goes in its path, escaped, and the route checks it again and looks for the table first.
func dbSetTableLive(ctx context.Context, a *dbAPI, x *dbSetTableLiveArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	raw, err := a.send(ctx, http.MethodPut, path+"/live-tables/"+url.PathEscape(schema)+"/"+url.PathEscape(x.Table), nil, map[string]any{"live": *x.Live})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbListAnalyticsTables(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/analytics-tables", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbSetTableAnalyticsArgs struct {
	Database string `json:"database"`
	Table    string `json:"table"`
	On       *bool  `json:"on"`
	Schema   string `json:"schema"`
}

func (x *dbSetTableAnalyticsArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if _, err := dbIdent("table", x.Table); err != nil {
		return err
	}
	if x.On == nil {
		return inputf("say on: true to switch the table's analytics on, false to switch them off")
	}
	_, err := dbSchemaOf(x.Schema)
	return err
}

// The route's own: the table's name goes in its path, escaped, and the route checks it again and looks for the table first.
func dbSetTableAnalytics(ctx context.Context, a *dbAPI, x *dbSetTableAnalyticsArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, _ := dbSchemaOf(x.Schema)
	raw, err := a.send(ctx, http.MethodPut, path+"/analytics-tables/"+url.PathEscape(schema)+"/"+url.PathEscape(x.Table), nil, map[string]any{"on": *x.On})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// --- pause and resume: the routes' own, held to their rules -----------------------------------------------------------------------

// An agent's pause and resume are held to the database's rule pause, which holds them for its person's OK by default: a held one
// is answered with where it waits.
func dbPauseDatabase(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	return dbByHand(ctx, a, x, "/pause")
}

func dbResumeDatabase(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	return dbByHand(ctx, a, x, "/resume")
}

func dbByHand(ctx context.Context, a *dbAPI, x *dbDatabaseArgs, verb string) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+verb, nil, map[string]any{})
	if err != nil {
		return nil, err
	}
	if held, ok := a.databaseHeldAnswer(ctx, raw); ok {
		return held, nil
	}
	return dbPlain(raw, false)
}

// --- forks: a database of its own, copied from another, where an agent writes ------------------------------------------------------

type dbForkDatabaseArgs struct {
	Database string `json:"database"`
	Name     string `json:"name"`
}

func (x *dbForkDatabaseArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if x.Name != "" && !databaseNamed(x.Name) {
		return inputf("%s", databaseNameWords)
	}
	return nil
}

// A fork made through the route's own rules, its password one nobody is told, as the route makes it where none is given: the
// agent never holds one.
func dbForkDatabase(ctx context.Context, a *dbAPI, x *dbForkDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	ask := map[string]any{"wait_s": 60}
	if x.Name != "" {
		ask["name"] = x.Name
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/forks", nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

func dbListForks(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/forks", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

// SQL that may write, through Run SQL's own route: taken in a fork alone, as its owner - any other database refuses it, in the
// route's own words.
func dbRunSQLInFork(ctx context.Context, a *dbAPI, x *dbRunSQLArgs) (any, error) {
	if x.Next != "" || x.Pages || x.SQL == "" {
		return nil, inputf("give the SQL to run as sql: a fork's SQL answers its result whole, with no pages")
	}
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	ask := map[string]any{"sql": x.SQL, "write": true}
	if x.WriteID != "" {
		ask["write_id"] = x.WriteID
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/sql", nil, ask)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbGetSQLWriteArgs struct {
	Database string `json:"database"`
	WriteID  string `json:"write_id"`
}

func (x *dbGetSQLWriteArgs) check() error {
	if err := dbWhichDatabase(x.Database); err != nil {
		return err
	}
	if !dbWriteIDShape.MatchString(x.WriteID) {
		return inputf("a write_id is 1 to 64 letters, digits, - and _")
	}
	return nil
}

// How a write ended, by its id alone, through Run SQL's own route: its answer as it came, or how it stands.
func dbGetSQLWrite(ctx context.Context, a *dbAPI, x *dbGetSQLWriteArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.send(ctx, http.MethodPost, path+"/sql", nil, map[string]any{"write_id": x.WriteID})
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}
