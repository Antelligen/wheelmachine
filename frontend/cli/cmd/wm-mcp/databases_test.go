package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A team's databases through wm-mcp (tools_databases*.go), against the stand-in API: each tool sends the route and the body the
// hosted server's sends, gives back what the API answered as it came, and passes a refusal on in the API's own words; a step held
// for a person's OK is answered with its request and where it waits, and never approved here; and tools/list gives them only
// where databases are open to the key's account.

// A call of a database's tool: what the routes it calls are told to answer, what it asks of the API, and what it answers.
type dbCase struct {
	tool string
	args map[string]any
	// what the routes answer, by the route as the contract writes it; the first is the one a refusal is tried on
	tell []dbTold
	// what the first route's answer says in its header besides
	header map[string]string
	// each call it makes, as askedOf writes it: a line ending … holds what begins so
	asked []string
	// its answer as it gives it: "" for the first route's, as it came
	want string
	// what its answer holds, where the whole of it is made here (TypeScript's types)
	has []string
	// the words it refuses its arguments with, before it asks the API anything
	refused string
}

type dbTold struct {
	route  string
	status int
	body   string
}

// A refusal of a route's, in words no tool could make up: they come through as the API said them.
const dbRefusal = `{"type":"https://docs.wheelmachine.ai/errors/conflict","status":409,"code":"conflict","detail":"the route's own words: <b> & \"é\""}`

// dbFake is a stand-in API whose databases are open to its account, with one database kept there, shop.
func dbFake(t *testing.T) (*fakeapi.Server, *session, string) {
	t.Helper()
	f := fakeapi.New(t)
	f.OpenDatabases()
	shop := f.AddDatabase("shop")
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	return f, s, shop
}

// said calls a tool and gives whether it failed and its words, as they came.
func (s *session) said(id int, name string, args any) (bool, string) {
	s.t.Helper()
	res := ok(s.t, s.request(id, "tools/call", map[string]any{"name": name, "arguments": args}))
	blocks, _ := res["content"].([]any)
	if len(blocks) != 1 {
		s.t.Fatalf("content %v", res)
	}
	text, _ := blocks[0].(map[string]any)["text"].(string)
	return res["isError"] == true, text
}

// A password made for a database, which nobody is told: a capital, a dash and 32 small letters and digits.
var dbUnsaid = regexp.MustCompile(`"password":"W-[a-z2-7]{32}"`)

// askedOf writes each request as "METHOD path?query body": the path as it was sent, the body's JSON with its keys in order and
// its characters as they are, and a password made for a database as (unsaid).
func askedOf(requests []fakeapi.Request) []string {
	var out []string
	for _, r := range requests {
		line := r.Method + " " + r.Escaped
		if q := r.Query.Encode(); q != "" {
			line += "?" + q
		}
		if len(r.Body) > 0 {
			var v any
			dec := json.NewDecoder(bytes.NewReader(r.Body))
			dec.UseNumber()
			if dec.Decode(&v) == nil {
				line += " " + dbUnsaid.ReplaceAllString(compact(v), `"password":"(unsaid)"`)
			} else {
				line += " " + string(r.Body)
			}
		}
		out = append(out, line)
	}
	return out
}

func sameAsked(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if prefix, cut := strings.CutSuffix(want[i], "…"); cut && strings.HasPrefix(got[i], prefix) {
			continue
		}
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// runDatabaseCases calls each case's tool, its routes told what to answer: what it asks and what it answers are the case's; then,
// its first route refusing, it passes the refusal on in the API's words. Each case's routes answer as the stand-in keeps after it.
func runDatabaseCases(t *testing.T, f *fakeapi.Server, s *session, cases []dbCase) {
	t.Helper()
	for i, c := range cases {
		for j, told := range c.tell {
			var header map[string]string
			if j == 0 {
				header = c.header
			}
			f.AnswerDatabasesWith(told.route, told.status, told.body, header)
		}
		before := len(f.Requests())
		failed, said := s.said(1000+2*i, c.tool, c.args)
		asked := askedOf(f.Requests()[before:])
		switch {
		case c.refused != "":
			if want := compact(map[string]any{"error": map[string]any{"code": "invalid_request", "detail": c.refused}}); !failed || said != want || len(asked) != 0 {
				t.Errorf("%s %v: %v %s, asked %q; want it refused with %s, nothing asked", c.tool, c.args, failed, said, asked, want)
			}
			continue
		case !sameAsked(asked, c.asked):
			t.Errorf("%s %v asked\n  %q\nwant\n  %q", c.tool, c.args, asked, c.asked)
		}
		want := c.want
		if want == "" && len(c.has) == 0 {
			want = c.tell[0].body
		}
		switch {
		case failed:
			t.Errorf("%s %v failed: %s", c.tool, c.args, said)
		case want != "" && said != want:
			t.Errorf("%s %v answered\n  %s\nwant\n  %s", c.tool, c.args, said, want)
		}
		for _, has := range c.has {
			if !strings.Contains(said, has) {
				t.Errorf("%s %v answered %s, without %q", c.tool, c.args, said, has)
			}
		}
		if len(c.tell) > 0 {
			f.AnswerDatabases(c.tell[0].route, 409, dbRefusal)
			failed, said = s.said(1001+2*i, c.tool, c.args)
			var got struct {
				Error failure `json:"error"`
			}
			if err := json.Unmarshal([]byte(said), &got); err != nil || !failed || got.Error.Status != 409 || got.Error.Code != "conflict" ||
				got.Error.Detail != `the route's own words: <b> & "é"` || got.Error.RequestID == "" {
				t.Errorf("%s %v, refused by %s: %v %s", c.tool, c.args, c.tell[0].route, failed, said)
			}
		}
		for _, told := range c.tell {
			f.AnswerDatabases(told.route, 0, "")
		}
	}
}

func obj(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

// tools/list gives a team's databases' tools where they are open to the key's account, after the others and before CI's - every
// tool of tools.json then, but those wm-mcp holds out - and none of them where they are not, as the hosted server lists them. The API is
// asked once: the list is the same every time after. As the list is the key's own, no cache gives it to another.
func TestDatabaseToolsAreListedWhereDatabasesAreOpen(t *testing.T) {
	raw, err := os.ReadFile(toolsFile)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Tools []any `json:"tools"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	all := withoutHeldOut(file.Tools)
	names := func(list []any) []string {
		var out []string
		for _, tl := range list {
			out = append(out, tl.(map[string]any)["name"].(string))
		}
		return out
	}
	databases := map[string]bool{}
	for _, tl := range databaseTools() {
		databases[tl.Name] = true
	}
	others := []any{}
	for _, tl := range all {
		if !databases[tl.(map[string]any)["name"].(string)] {
			others = append(others, tl)
		}
	}

	shut := fakeapi.New(t)
	s := start(t, connectTo(shut))
	s.initialize("2025-11-25")
	res := ok(t, s.request(1, "tools/list", map[string]any{"_meta": modernMeta()}))
	listed, _ := res["tools"].([]any)
	if slices.Contains(names(listed), "list_databases") || !reflect.DeepEqual(listed, others) || res["cacheScope"] != "private" {
		t.Fatalf("where databases are shut, tools/list answers %v, cached %v", names(listed), res["cacheScope"])
	}
	// called all the same, a tool of theirs answers as the API answers an account they are not open to
	failed, said := s.said(2, "list_databases", map[string]any{})
	if !failed || !strings.Contains(said, `"status":501,"code":"not_open","detail":"databases are not open yet"`) {
		t.Fatalf("list_databases where they are shut: %v %s", failed, said)
	}

	open := fakeapi.New(t)
	open.OpenDatabases()
	s = start(t, connectTo(open))
	res = ok(t, s.request(1, "tools/list", map[string]any{"_meta": modernMeta()}))
	listed, _ = res["tools"].([]any)
	if !slices.Contains(names(listed), "list_databases") || !reflect.DeepEqual(listed, all) || res["cacheScope"] != "private" {
		t.Fatalf("where databases are open, tools/list answers %v, cached %v", names(listed), res["cacheScope"])
	}
	asked := len(open.Requests())
	again := ok(t, s.request(2, "tools/list", map[string]any{"_meta": modernMeta()}))
	if compact(again["tools"]) != compact(res["tools"]) || len(open.Requests()) != asked {
		t.Fatalf("tools/list again: %d calls more", len(open.Requests())-asked)
	}
}

// The tools of a database itself: listing, reading, making, connecting to, pausing and resuming it, and its forks.
func TestTheToolsOfADatabase(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	project := f.Project()
	made := `{"id":"db_00000000000000000000000077","object":"database","name":"orders","size":{"id":"hobby","name":"Hobby","price":{"monthly_usd":5}},"state":"running"}`
	free := `{"id":"db_00000000000000000000000078","object":"database","name":"notes","size":{"id":"free","name":"Free","price":{"monthly_usd":0}}}`
	unsaid := `{"id":"db_00000000000000000000000079","object":"database","name":"logs","size":{"id":"scale","name":"Scale","price":{"monthly_usd":42}}}`
	sizes := `{"object":"list","data":[{"id":"hobby","name":"Hobby","price_in":{"currency":"EUR","monthly":4.6,"hourly":0.0063}}]}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_databases", args: obj(),
			tell:  []dbTold{{"GET /v1/databases", 200, `{"object":"list","data":[{"id":"` + shop + `","name":"shop","note":"<b> & é"}],"next":null}`}},
			asked: []string{"GET /v1/databases?limit=200"}},
		{tool: "list_databases", args: obj("project", "Default"),
			tell:  []dbTold{{"GET /v1/databases", 200, `{"object":"list","data":[],"next":null}`}},
			asked: []string{"GET /v1/projects?limit=200", "GET /v1/databases?limit=200&project=" + project}},
		// (the page after: the next of the page before, as the route gave it)
		{tool: "list_databases", args: obj("after", "db_00000000000000000000000050"),
			tell:  []dbTold{{"GET /v1/databases", 200, `{"object":"list","data":[{"id":"` + shop + `","name":"shop"}],"next":null}`}},
			asked: []string{"GET /v1/databases?after=db_00000000000000000000000050&limit=200"}},
		{tool: "get_database", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}", 200, `{"id":"` + shop + `","object":"database","name":"shop","state":"running"}`},
				{"GET /v1/databases/{database_id}/connect", 200, `{"host":"shop.example","port":5432,"user":"app"}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D, "GET " + D + "/connect"},
			want:  `{"connect":{"host":"shop.example","port":5432,"user":"app"},"database":{"id":"` + shop + `","object":"database","name":"shop","state":"running"}}`},
		{tool: "get_database", args: obj("database", shop),
			tell: []dbTold{{"GET /v1/databases/{database_id}", 200, `{"id":"` + shop + `","state":"deleted"}`},
				{"GET /v1/databases/{database_id}/connect", 404, `{"code":"not_found","detail":"a deleted database has no way in"}`}},
			asked: []string{"GET " + D, "GET " + D + "/connect"},
			want:  `{"database":{"id":"` + shop + `","state":"deleted"}}`},
		{tool: "create_database", args: obj("name", "orders"),
			tell:  []dbTold{{"POST /v1/databases", 201, made}, {"GET /v1/database-sizes", 200, sizes}},
			asked: []string{`POST /v1/databases {"name":"orders","password":"(unsaid)","place":"helsinki","wait_s":60}`, "GET /v1/database-sizes"},
			want: `{"id":"db_00000000000000000000000077","name":"orders","object":"database","price":"Hobby costs €4.60 a month (€0.00630 an hour), ` +
				`charged by the minute while the database runs.","size":{"id":"hobby","name":"Hobby","price":{"monthly_usd":5}},"state":"running"}`},
		{tool: "create_database", args: obj("name", "notes", "project", "Default", "place", "frankfurt", "cpus", 2, "size", "free"),
			tell: []dbTold{{"POST /v1/databases", 201, free}, {"GET /v1/database-sizes", 200, sizes}},
			asked: []string{"GET /v1/projects?limit=200",
				`POST /v1/databases {"cpus":2,"name":"notes","password":"(unsaid)","place":"frankfurt","project":"` + project + `","size":"free","wait_s":60}`,
				"GET /v1/database-sizes"},
			want: `{"id":"db_00000000000000000000000078","name":"notes","object":"database","price":"Free is free.","size":{"id":"free","name":"Free","price":{"monthly_usd":0}}}`},
		// (a size the account's list does not price: the answer as it came, with no price of wm-mcp's own making)
		{tool: "create_database", args: obj("name", "logs", "size", "scale"),
			tell:  []dbTold{{"POST /v1/databases", 201, unsaid}, {"GET /v1/database-sizes", 200, sizes}},
			asked: []string{`POST /v1/databases {"name":"logs","password":"(unsaid)","place":"helsinki","size":"scale","wait_s":60}`, "GET /v1/database-sizes"}},
		{tool: "create_database", args: obj("name", "Orders!"),
			refused: "a database's name is small letters, digits and single dashes, at most 40, beginning with a letter and ending with a letter or a digit"},
		{tool: "get_connection", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/connect", 200, `{"host":"shop.example","ports":{"direct":5432,"pooled":6543},"user":"app"}`}},
			asked: []string{"GET " + D + "/connect"}},
		{tool: "pause_database", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/pause", 200, `{"id":"` + shop + `","object":"database","state":"paused"}`}},
			asked: []string{"POST " + D + "/pause {}"}},
		{tool: "resume_database", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/resume", 200, `{"id":"` + shop + `","object":"database","state":"running"}`}},
			asked: []string{"POST " + D + "/resume {}"}},
		{tool: "fork_database", args: obj("database", shop, "name", "shop-try"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/forks", 201, `{"id":"db_00000000000000000000000079","object":"database","name":"shop-try","fork_of":"` + shop + `"}`}},
			asked: []string{"POST " + D + `/forks {"name":"shop-try","wait_s":60}`}},
		{tool: "fork_database", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/forks", 201, `{"id":"db_00000000000000000000000079","name":"shop-fork-1"}`}},
			asked: []string{"POST " + D + `/forks {"wait_s":60}`}},
		{tool: "fork_database", args: obj("database", shop, "name", "-try"),
			refused: "a database's name is small letters, digits and single dashes, at most 40, beginning with a letter and ending with a letter or a digit"},
		{tool: "list_forks", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/forks", 200, `{"object":"list","data":[{"id":"db_00000000000000000000000079","name":"shop-try"}],"next":null}`}},
			asked: []string{"GET " + D + "/forks?limit=200"}},
		{tool: "pause_database", args: obj(), refused: "say which database: its id (db_...) or its name"},
	})
}

// SQL, through the database's own route: read alone for an agent, written in a fork alone, and checked; its extensions, its
// types for TypeScript, and the rows nearest a vector, each a fixed read of the route's.
func TestTheSQLToolsOfADatabase(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	rows := `{"columns":[{"name":"n","type":"int4"}],"rows":[[1]],"truncated":false}`
	types := `{"columns":[{"name":"types","type":"json"}],"rows":[[{"name":"public","tables":[{"name":"orders","kind":"r","columns":[` +
		`{"name":"id","t":{"type":"int8","array":false,"enum":false},"nullable":false,"has_default":true,"generated":false},` +
		`{"name":"note","t":{"type":"text","array":false,"enum":false},"nullable":true,"has_default":false,"generated":false}],"fks":[]}],` +
		`"enums":[],"functions":[]}]],"truncated":false}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "run_sql", args: obj("database", shop, "sql", "select 1 as n"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, rows}},
			asked: []string{"POST " + D + `/sql {"sql":"select 1 as n"}`}},
		{tool: "run_sql", args: obj("database", shop, "sql", "select count(*) from events", "engine", "analytics"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, rows}},
			asked: []string{"POST " + D + `/sql {"engine":"analytics","sql":"select count(*) from events"}`}},
		{tool: "run_sql", args: obj("database", shop, "sql", "selec 1"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"error":{"message":"syntax error at or near \"selec\"","sqlstate":"42601","position":1}}`}},
			asked: []string{"POST " + D + `/sql {"sql":"selec 1"}`}},
		{tool: "run_sql", args: obj("database", shop, "sql", "select 1", "engine", "warehouse"), refused: "engine is database or analytics"},
		{tool: "run_sql", args: obj("database", shop, "sql", " "), refused: "give the SQL to run as sql"},
		// a read's pages: kept, and read on by the cursor given alone
		{tool: "run_sql", args: obj("database", shop, "sql", "select n from events", "pages", true),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[{"name":"n","type":"int4"}],"rows":[[1]],"truncated":true,"next_cursor":"c1"}`}},
			asked: []string{"POST " + D + `/sql {"pages":true,"sql":"select n from events"}`}},
		{tool: "run_sql", args: obj("database", shop, "cursor", "c1"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, rows}},
			asked: []string{"POST " + D + `/sql {"cursor":"c1"}`}},
		{tool: "run_sql", args: obj("database", shop, "cursor", "c1", "sql", "select 1"),
			refused: "a cursor reads the next page of a result: give it with the database alone"},
		{tool: "run_sql", args: obj("database", shop, "sql", "select 1", "engine", "analytics", "pages", true),
			refused: "pages are a read's of the database itself: leave out engine, or pages"},
		{tool: "run_sql", args: obj("database", shop), refused: "give the SQL to run as sql"},
		{tool: "run_sql_in_fork", args: obj("database", shop, "sql", "insert into t values (1)"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[],"rows":[],"command":"INSERT 0 1"}`}},
			asked: []string{"POST " + D + `/sql {"sql":"insert into t values (1)","write":true}`}},
		// a write's own id, and how a write ended asked by its id alone
		{tool: "run_sql_in_fork", args: obj("database", shop, "sql", "insert into t values (1)", "write_id", "w-1"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[],"rows":[],"command":"INSERT 0 1","write_id":"w-1"}`}},
			asked: []string{"POST " + D + `/sql {"sql":"insert into t values (1)","write":true,"write_id":"w-1"}`}},
		{tool: "get_sql_write", args: obj("database", shop, "write_id", "w-1"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[],"rows":[],"command":"INSERT 0 1","write_id":"w-1"}`}},
			asked: []string{"POST " + D + `/sql {"write_id":"w-1"}`}},
		{tool: "get_sql_write", args: obj("database", shop, "write_id", "no spaces"), refused: "a write_id is 1 to 64 letters, digits, - and _"},
		{tool: "check_sql", args: obj("database", shop, "sql", "drop table orders"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/check-sql", 200, `{"ok":false,"problems":[{"rule":"drop","words":"it drops a table"}]}`}},
			asked: []string{"POST " + D + `/check-sql {"sql":"drop table orders"}`}},
		{tool: "check_sql", args: obj("database", shop), refused: "give the SQL to check as sql"},
		{tool: "list_extensions", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[{"name":"name","type":"name"}],"rows":[["vector"]],"truncated":false}`}},
			asked: []string{"POST " + D + `/sql {"sql":"SELECT e.name, e.installed_version IS NOT NULL AS installed, …`}},
		{tool: "generate_typescript_types", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/sql", 200, types}},
			asked: []string{"POST " + D + `/sql {"sql":"…`},
			has:   []string{`{"language":"typescript","types":"export type Json =`, `id: number`, `note: string | null`}},
		{tool: "search_vectors", args: obj("database", shop, "table", "docs", "column", "embedding", "vector", []float64{0.5, 1}, "k", 3),
			tell: []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[{"name":"row","type":"jsonb"},{"name":"distance","type":"float8"}],"rows":[[{"id":1},0.25]]}`}},
			asked: []string{"POST " + D + `/sql {"sql":"SELECT to_jsonb(r) - 'embedding' AS row, (r.\"embedding\" <=> '[0.5,1]'::vector) AS distance ` +
				`FROM \"public\".\"docs\" AS r ORDER BY r.\"embedding\" <=> '[0.5,1]'::vector LIMIT 3"}`}},
		{tool: "search_vectors", args: obj("database", shop, "table", "docs", "column", "embedding", "vector", []float64{1, -2.5}, "metric", "l2",
			"schema", "kb", "columns", []string{"id", "title"}),
			tell: []dbTold{{"POST /v1/databases/{database_id}/sql", 200, `{"columns":[],"rows":[]}`}},
			asked: []string{"POST " + D + `/sql {"sql":"SELECT jsonb_build_object('id', r.\"id\", 'title', r.\"title\") AS row, ` +
				`(r.\"embedding\" <-> '[1,-2.5]'::vector) AS distance FROM \"kb\".\"docs\" AS r ORDER BY r.\"embedding\" <-> '[1,-2.5]'::vector LIMIT 10"}`}},
		{tool: "search_vectors", args: obj("database", shop, "table", "docs", "column", "embedding", "vector", []float64{1}, "k", 0), refused: "k is 1 to 100"},
	})
}

// The tables of a database: the list of one schema's, one table by its name (escaped in the route, whatever it holds), and
// live updates and analytics switched on and off per table.
func TestTheTableToolsOfADatabase(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	tables := `{"object":"list","database":"` + shop + `","data":[{"schema":"public","name":"orders","rows":3},{"schema":"auth","name":"users","rows":1}],"truncated":false}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_tables", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables", 200, tables}},
			asked: []string{"GET " + D + "/tables"},
			want:  `{"object":"list","database":"` + shop + `","data":[{"schema":"public","name":"orders","rows":3}],"truncated":false}`},
		{tool: "list_tables", args: obj("database", shop, "schema", "auth"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables", 200, tables}},
			asked: []string{"GET " + D + "/tables"},
			want:  `{"object":"list","database":"` + shop + `","data":[{"schema":"auth","name":"users","rows":1}],"truncated":false}`},
		{tool: "list_tables", args: obj("database", shop, "schema", "nowhere"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables", 200, tables}},
			asked: []string{"GET " + D + "/tables"},
			want:  `{"object":"list","database":"` + shop + `","data":[],"truncated":false}`},
		{tool: "describe_table", args: obj("database", shop, "table", "a/b c"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables/{schema}/{table}", 200, `{"schema":"public","name":"a/b c","columns":[{"name":"id","type":"int8"}]}`}},
			asked: []string{"GET " + D + "/tables/public/a%2Fb%20c"}},
		{tool: "describe_table", args: obj("database", shop, "table", "users", "schema", "auth"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/tables/{schema}/{table}", 200, `{"schema":"auth","name":"users","columns":[]}`}},
			asked: []string{"GET " + D + "/tables/auth/users"}},
		{tool: "describe_table", args: obj("database", shop, "table", "a\\b"), refused: "table must be a name of 1 to 63 characters, with no control character and no backslash"},
		{tool: "list_live_tables", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/live-tables", 200, `{"object":"list","data":[{"schema":"public","name":"orders","live":true}]}`}},
			asked: []string{"GET " + D + "/live-tables"}},
		{tool: "set_table_live", args: obj("database", shop, "table", "orders", "live", true),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/live-tables/{schema}/{table}", 200, `{"schema":"public","name":"orders","live":true}`}},
			asked: []string{"PUT " + D + `/live-tables/public/orders {"live":true}`}},
		{tool: "set_table_live", args: obj("database", shop, "table", "orders"), refused: "say live: true to switch live updates on, false to switch them off"},
		{tool: "list_analytics_tables", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/analytics-tables", 200, `{"object":"list","data":[]}`}},
			asked: []string{"GET " + D + "/analytics-tables"}},
		{tool: "set_table_analytics", args: obj("database", shop, "table", "events", "on", false, "schema", "app"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/analytics-tables/{schema}/{table}", 200, `{"schema":"app","name":"events","on":false}`}},
			asked: []string{"PUT " + D + `/analytics-tables/app/events {"on":false}`}},
		{tool: "set_table_analytics", args: obj("database", shop, "table", "events"),
			refused: "say on: true to switch the table's analytics on, false to switch them off"},
	})
}

// A step the database's rules hold for its person's OK answers the request the API answered, with where it waits for them - and
// nothing approves it here: the only calls made are the step's own and who the key is.
func TestAHeldDatabaseStepWaitsForItsPerson(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	request := `{"object":"request","id":"rq_00000000000000000000000001","kind":"database","state":"waiting","database":"` + shop + `","call":{"tool":"pause_database"}}`
	note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request rq_00000000000000000000000001 waits for them to approve or decline it with one press: " +
		"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
		"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "pause_database", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/pause", 202, request}},
			asked: []string{"POST " + D + "/pause {}", "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
		{tool: "resume_database", args: obj("database", shop),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/resume", 202, request}},
			asked: []string{"POST " + D + "/resume {}", "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
	})
}

// A database is named by its id or its name, found as the API finds it; another account's, or one nobody made, is refused in
// the API's words, whether it is there or not.
func TestADatabaseIsFoundAsTheAPIFindsIt(t *testing.T) {
	f, s, _ := dbFake(t)
	other := "db_00000000000000000000000099"
	for i, c := range []struct {
		database string
		asked    []string
		said     string
	}{
		{other, []string{"GET /v1/databases/" + other + "/connect"}, "no such database"},
		{"nowhere", []string{"GET /v1/databases?limit=200"}, `no database has the id or name "nowhere"`},
	} {
		before := len(f.Requests())
		failed, said := s.said(10+i, "get_connection", obj("database", c.database))
		var got struct {
			Error failure `json:"error"`
		}
		if err := json.Unmarshal([]byte(said), &got); err != nil || !failed || got.Error.Status != 404 || got.Error.Code != "not_found" || got.Error.Detail != c.said {
			t.Errorf("%s: %v %s", c.database, failed, said)
		}
		if asked := askedOf(f.Requests()[before:]); !slices.Equal(asked, c.asked) {
			t.Errorf("%s asked %q, want %q", c.database, asked, c.asked)
		}
	}
}
