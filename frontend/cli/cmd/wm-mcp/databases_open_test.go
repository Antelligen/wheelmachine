package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// A database's open formats through wm-mcp (tools_databases_open.go): its linked buckets, listed and set, and the exports,
// imports and move-ins that write and read them. Each is begun through its route and waited for as the hosted server waits for
// it - its list read again until it ends, or, once the wait is over, answered as it stands; one begun before is answered by its
// id, none begun, and waited for again.

// dbOpenQuick has a run of an export or an import looked at every millisecond while it is waited for, and waited for as long as
// wait, so that a test of the waiting takes no seconds of its own; both are as they were after the test.
func dbOpenQuick(t *testing.T, wait time.Duration) {
	t.Helper()
	every, most := dbMoveEvery, dbMoveWait
	dbMoveEvery, dbMoveWait = time.Millisecond, wait
	t.Cleanup(func() { dbMoveEvery, dbMoveWait = every, most })
}

func TestDatabaseToolsOpen(t *testing.T) {
	// (long enough that each run below ends while it is waited for: what is past the wait is the next test's)
	dbOpenQuick(t, 5*time.Second)
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	ex, im := "dbx_00000000000000000000000001", "dbi_00000000000000000000000002"
	exBegun := `{"object":"export","id":"` + ex + `","state":"running"}`
	exDone := `{"state":"done","id":"` + ex + `","rows":3,"bytes":1200,"file":"exports/orders.parquet"}`
	exports := `{"object":"list","data":[{"id":"dbx_00000000000000000000000009","state":"running"},` + exDone + `]}`
	imBegun := `{"object":"import","id":"` + im + `","state":"running"}`
	imDone := `{"state":"done","id":"` + im + `","rows":40,"snapshot":"snap_made_up"}`
	imports := `{"object":"list","data":[` + imDone + `]}`
	movedDone := `{"state":"done","id":"` + im + `","move_in":{"said":"3 rows into sales, typed","columns":[{"name":"order_date","type":"date","unread":0}]}}`
	moved := `{"object":"list","data":[` + movedDone + `]}`
	restoredDone := `{"state":"done","id":"` + im + `","restore":{"tables":[{"name":"public.orders","rows":12}]}}`
	restored := `{"object":"list","data":[` + restoredDone + `]}`
	from := "say where from: link and path, a linked bucket and the files in it; url, a public https:// address; or bucket and path, " +
		"a file of the database's own storage - one of them"
	runDatabaseCases(t, f, s, []dbCase{
		// linked buckets: as they came, and a list of none as an empty one
		{tool: "list_bucket_links", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/buckets", 200, `{"object":"list","data":[{"name":"lake","url":"gs://made-up-lake/rows","kind":"gcs"}]}`}},
			asked: []string{"GET " + D + "/buckets"}},
		{tool: "list_bucket_links", args: obj("database", "shop"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/buckets", 200, `{"object":"list","data":null}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/buckets"},
			want:  `{"object":"list","data":[]}`},
		{tool: "set_bucket_link", args: obj("database", shop, "name", "lake", "kind", "s3", "url", "s3://made-up-bucket/rows",
			"endpoint", "https://storage.example", "region", "eu-central-1", "key_id", "made-up-key-id", "secret", "made-up-value"),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/buckets/{link}", 200, `{"name":"lake","url":"s3://made-up-bucket/rows","kind":"s3"}`}},
			asked: []string{"PUT " + D + `/buckets/lake {"endpoint":"https://storage.example","key_id":"made-up-key-id","kind":"s3",` +
				`"region":"eu-central-1","secret":"made-up-value","url":"s3://made-up-bucket/rows"}`}},
		// (what is given is sent, an empty one too, and nothing else)
		{tool: "set_bucket_link", args: obj("database", shop, "name", "files", "kind", "azure", "url", "az://made-up-container/in",
			"account_name", "madeup", "sas_token", "made-up-value", "region", ""),
			tell: []dbTold{{"PUT /v1/databases/{database_id}/buckets/{link}", 200, `{"name":"files","url":"az://made-up-container/in","kind":"azure"}`}},
			asked: []string{"PUT " + D + `/buckets/files {"account_name":"madeup","kind":"azure","region":"","sas_token":"made-up-value",` +
				`"url":"az://made-up-container/in"}`}},
		{tool: "set_bucket_link", args: obj("database", shop, "name", "lake", "url", "gs://made-up-lake/rows"),
			refused: "say the link's name, its kind (s3, gcs or azure) and the bucket's url"},
		{tool: "set_bucket_link", args: obj("database", shop, "name", "a/b", "kind", "gcs", "url", "gs://made-up-lake/rows"),
			refused: `"a/b" is not a link id`},
		{tool: "set_bucket_link", args: obj("name", "lake", "kind", "gcs", "url", "gs://made-up-lake/rows"),
			refused: "say which database: its id (db_...) or its name"},

		// an export begun, and its list read again until it ends: the export as the list then gives it, another's passed by
		{tool: "export_table", args: obj("database", shop, "table", "orders", "link", "lake", "path", "exports/orders.parquet"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/exports", 201, exBegun}, {"GET /v1/databases/{database_id}/exports", 200, exports}},
			asked: []string{"POST " + D + `/exports {"table":"orders","to":{"link":"lake","path":"exports/orders.parquet"}}`, "GET " + D + "/exports"},
			want:  exDone},
		// (one that ended as it began is answered at once)
		{tool: "export_table", args: obj("database", shop, "sql", "select id from orders", "link", "lake", "path", "orders.csv", "format", "csv"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/exports", 201, `{"state":"failed","id":"` + ex + `","error":"no table orders"}`}},
			asked: []string{"POST " + D + `/exports {"format":"csv","sql":"select id from orders","to":{"link":"lake","path":"orders.csv"}}`}},
		// (by its id: none begun, the one the list gives answered)
		{tool: "export_table", args: obj("database", shop, "id", ex),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/exports", 200, exports}},
			asked: []string{"GET " + D + "/exports"},
			want:  exDone},
		{tool: "export_table", args: obj("database", shop, "id", ex, "format", "csv"),
			refused: "an id answers an export begun before: give it alone, beside the database"},
		{tool: "export_table", args: obj("database", shop, "link", "lake", "path", "o.parquet"),
			refused: "say what to export: table, or sql - one of them"},
		{tool: "export_table", args: obj("database", shop, "table", "orders", "sql", "select 1", "link", "lake", "path", "o.parquet"),
			refused: "say what to export: table, or sql - one of them"},
		{tool: "export_table", args: obj("database", shop, "table", "orders", "link", "lake"),
			refused: "say where to: link, a linked bucket's name (list_bucket_links), and path, the file's path in it"},
		{tool: "export_table", args: obj("table", "orders", "link", "lake", "path", "o.parquet"),
			refused: "say which database: its id (db_...) or its name"},

		// an import begun and waited for as an export is
		{tool: "import_files", args: obj("database", shop, "link", "lake", "path", "in/*.parquet", "table", "people", "format", "parquet", "mode", "replace"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/imports", 201, imBegun}, {"GET /v1/databases/{database_id}/imports", 200, imports}},
			asked: []string{"POST " + D + `/imports {"format":"parquet","from":{"link":"lake","path":"in/*.parquet"},"mode":"replace","table":"people"}`,
				"GET " + D + "/imports"},
			want: imDone},
		// (its list refused while it is waited for: the import as it stood, not a failure)
		{tool: "import_files", args: obj("database", shop, "bucket", "uploads", "path", "people.csv", "table", "app.people"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/imports", 201, imBegun},
				{"GET /v1/databases/{database_id}/imports", 500, `{"code":"internal","detail":"made-up trouble"}`}},
			asked: []string{"POST " + D + `/imports {"from":{"bucket":"uploads","path":"people.csv"},"table":"app.people"}`, "GET " + D + "/imports"}},
		// (nor where its list cannot be read)
		{tool: "import_files", args: obj("database", shop, "url", "https://files.example/people.csv", "table", "people"),
			tell: []dbTold{{"POST /v1/databases/{database_id}/imports", 201, imBegun},
				{"GET /v1/databases/{database_id}/imports", 200, `{"object":"list","data":{"id":"` + im + `"}}`}},
			asked: []string{"POST " + D + `/imports {"from":{"url":"https://files.example/people.csv"},"table":"people"}`, "GET " + D + "/imports"}},
		{tool: "import_files", args: obj("database", shop, "id", im),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/imports", 200, imports}},
			asked: []string{"GET " + D + "/imports"},
			want:  imDone},
		{tool: "import_files", args: obj("database", shop, "table", "people"), refused: from},
		{tool: "import_files", args: obj("database", shop, "link", "lake", "table", "people"), refused: from},
		{tool: "import_files", args: obj("database", shop, "bucket", "uploads", "table", "people"), refused: from},
		{tool: "import_files", args: obj("database", shop, "link", "lake", "path", "a.csv", "url", "https://files.example/a.csv", "table", "people"),
			refused: from},
		{tool: "import_files", args: obj("database", shop, "url", "https://files.example/a.csv"),
			refused: "say which table to load the rows into: name or schema.name"},
		{tool: "import_files", args: obj("database", shop, "id", im, "mode", "append"),
			refused: "an id answers an import begun before: give it alone, beside the database"},

		// a move-in: begun through its own route, and waited for as an import is, in the imports' list
		{tool: "move_in", args: obj("database", shop, "url", "https://files.example/sales.csv", "table", "sales", "format", "csv"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/move-in", 201, imBegun}, {"GET /v1/databases/{database_id}/imports", 200, moved}},
			asked: []string{"POST " + D + `/move-in {"format":"csv","from":{"url":"https://files.example/sales.csv"},"table":"sales"}`, "GET " + D + "/imports"},
			want:  movedDone},
		{tool: "move_in", args: obj("database", shop, "link", "lake", "path", "sales/*.csv", "table", "sales"),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/move-in", 201, movedDone}},
			asked: []string{"POST " + D + `/move-in {"from":{"link":"lake","path":"sales/*.csv"},"table":"sales"}`}},
		{tool: "move_in", args: obj("database", shop, "id", im),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/imports", 200, moved}},
			asked: []string{"GET " + D + "/imports"},
			want:  movedDone},
		{tool: "move_in", args: obj("database", shop, "bucket", "uploads", "path", "sales.csv"),
			refused: "say which table to load the rows into: name or schema.name"},
		{tool: "move_in", args: obj("database", shop, "table", "sales"), refused: from},
		// (in an import's words: a move-in is an import of its own)
		{tool: "move_in", args: obj("database", shop, "id", im, "table", "sales"),
			refused: "an id answers an import begun before: give it alone, beside the database"},

		// another database moved in by its dump, waited for as an import is
		{tool: "move_in_dump", args: obj("database", shop, "url", "https://files.example/db.dump", "schemas", []string{"public", "app"}),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/move-in/dump", 201, imBegun}, {"GET /v1/databases/{database_id}/imports", 200, restored}},
			asked: []string{"POST " + D + `/move-in/dump {"from":{"url":"https://files.example/db.dump"},"schemas":["public","app"]}`, "GET " + D + "/imports"},
			want:  restoredDone},
		// (no schemas sent where none are said)
		{tool: "move_in_dump", args: obj("database", shop, "bucket", "uploads", "path", "db.dump", "schemas", []string{}),
			tell:  []dbTold{{"POST /v1/databases/{database_id}/move-in/dump", 201, restoredDone}},
			asked: []string{"POST " + D + `/move-in/dump {"from":{"bucket":"uploads","path":"db.dump"}}`}},
		// (by its id, whatever else is said beside it)
		{tool: "move_in_dump", args: obj("database", shop, "id", im, "url", "https://files.example/db.dump"),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/imports", 200, restored}},
			asked: []string{"GET " + D + "/imports"},
			want:  restoredDone},
		{tool: "move_in_dump", args: obj("database", " ", "url", "https://files.example/db.dump"), refused: "say which database"},
		{tool: "move_in_dump", args: obj("database", shop), refused: "say where the dump is: url, or bucket and path"},
		{tool: "move_in_dump", args: obj("database", shop, "url", "https://files.example/db.dump", "bucket", "uploads", "path", "db.dump"),
			refused: "say where the dump is: url, or bucket and path"},
		{tool: "move_in_dump", args: obj("database", shop, "bucket", "uploads"), refused: "say which file of the bucket: path"},
	})
}

// Past its wait, an export is answered as its list last gave it - still running, for its id to be asked again - and one its list
// never gives is answered as it began: neither is a failure. Every call after the one that begins it reads the list.
func TestDatabaseToolsOpenAnswersARunAsItStandsPastItsWait(t *testing.T) {
	dbOpenQuick(t, 30*time.Millisecond)
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	ex := "dbx_00000000000000000000000001"
	began := `{"object":"export","id":"` + ex + `","state":"running"}`
	still := `{"state":"running","id":"` + ex + `","rows":1000}`
	for i, c := range []struct{ list, want string }{
		{`{"object":"list","data":[` + still + `]}`, still},
		{`{"object":"list","data":[{"id":"dbx_00000000000000000000000009","state":"done"}]}`, began},
	} {
		f.AnswerDatabases("POST /v1/databases/{database_id}/exports", 201, began)
		f.AnswerDatabases("GET /v1/databases/{database_id}/exports", 200, c.list)
		before := len(f.Requests())
		failed, said := s.said(10+i, "export_table", obj("database", shop, "table", "orders", "link", "lake", "path", "o.parquet"))
		if failed || said != c.want {
			t.Errorf("past its wait, with the list %s: %v %s, want %s", c.list, failed, said, c.want)
		}
		asked := askedOf(f.Requests()[before:])
		if len(asked) < 2 || asked[0] != "POST "+D+`/exports {"table":"orders","to":{"link":"lake","path":"o.parquet"}}` {
			t.Errorf("past its wait, asked %q", asked)
			continue
		}
		for _, a := range asked[1:] {
			if a != "GET "+D+"/exports" {
				t.Errorf("while it was waited for, asked %q", a)
			}
		}
	}
}

// An id that the list of a database's exports or imports does not give is said not to be there, in words of the tool's own:
// nothing is begun, and an id that cannot be printed is said with ? for what cannot.
func TestDatabaseToolsOpenSaysAnIdItDoesNotFind(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	f.AnswerDatabases("GET /v1/databases/{database_id}/exports", 200, `{"object":"list","data":[{"id":"dbx_00000000000000000000000009","state":"done"}]}`)
	f.AnswerDatabases("GET /v1/databases/{database_id}/imports", 200, `{"object":"list","data":[]}`)
	for i, c := range []struct{ tool, id, list, said string }{
		{"export_table", "dbx_00000000000000000000000001", "/exports", "no export of this database's newest has the id dbx_00000000000000000000000001"},
		{"import_files", "dbi_a\tb", "/imports", "no import of this database's newest has the id dbi_a?b"},
		{"move_in", "dbi_00000000000000000000000002", "/imports", "no import of this database's newest has the id dbi_00000000000000000000000002"},
		{"move_in_dump", "dbi_00000000000000000000000003", "/imports", "no import of this database's newest has the id dbi_00000000000000000000000003"},
	} {
		before := len(f.Requests())
		failed, said := s.said(10+i, c.tool, obj("database", shop, "id", c.id))
		var got struct {
			Error failure `json:"error"`
		}
		if err := json.Unmarshal([]byte(said), &got); err != nil || !failed || got.Error != (failure{Status: 404, Code: "not_found", Detail: c.said}) {
			t.Errorf("%s %q: %v %s", c.tool, c.id, failed, said)
		}
		if asked := askedOf(f.Requests()[before:]); !slices.Equal(asked, []string{"GET " + D + c.list}) {
			t.Errorf("%s %q asked %q", c.tool, c.id, asked)
		}
	}
}
