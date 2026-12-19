package main

import (
	"slices"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// The sizes of a database through wm-mcp (tools_databases_sizes.go), against the stand-in API: the sizes as the account sees them,
// as they came; and a change of size, asked of the database's own route once the size is one of those the list gives - held for
// the person's OK as the route holds it, and never approved here.
func TestDatabaseToolsSizes(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	sizes := dbSizesListed()
	resized := `{"id":"` + shop + `","object":"database","size":{"name":"Growth","id":"growth"},"state":"running"}`
	request := `{"object":"request","id":"rq_00000000000000000000000004","kind":"database","state":"waiting","database":"` + shop + `","call":{"tool":"resize_database"}}`
	note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request rq_00000000000000000000000004 waits for them to approve or decline it with one press: " +
		"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
		"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_database_sizes", args: obj(),
			tell:  []dbTold{{"GET /v1/database-sizes", 200, sizes}},
			asked: []string{"GET /v1/database-sizes"}},
		{tool: "resize_database", args: obj("database", shop, "size", "growth"),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}", 200, resized}, {"GET /v1/database-sizes", 200, sizes}},
			asked: []string{"GET /v1/database-sizes", "PATCH " + D + ` {"size":"growth"}`}},
		// (the database is found before its size is held to the list, as the hosted server finds it; and the list refused, its
		// refusal comes through)
		{tool: "resize_database", args: obj("database", "shop", "size", "launch"),
			tell:  []dbTold{{"GET /v1/database-sizes", 200, sizes}, {"PATCH /v1/databases/{database_id}", 200, resized}},
			asked: []string{"GET /v1/databases?limit=200", "GET /v1/database-sizes", "PATCH " + D + ` {"size":"launch"}`},
			want:  resized},
		{tool: "resize_database", args: obj("database", shop, "size", "growth"),
			tell:  []dbTold{{"PATCH /v1/databases/{database_id}", 202, request}, {"GET /v1/database-sizes", 200, sizes}},
			asked: []string{"GET /v1/database-sizes", "PATCH " + D + ` {"size":"growth"}`, "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
		{tool: "resize_database", args: obj("database", shop, "size", " "), refused: "say the size: an id from list_database_sizes"},
		{tool: "resize_database", args: obj("size", "growth"), refused: "say which database: its id (db_...) or its name"},
	})

	// A size the list does not give is refused in the hosted server's words, with the list's ids in its order; and where the list
	// is refused, its refusal comes through. Either way nothing is asked of the database.
	for i, c := range []struct {
		sizes dbTold
		size  string
		said  string
	}{
		{dbTold{"GET /v1/database-sizes", 200, sizes}, "ultra-99",
			`{"error":{"code":"invalid_request","detail":"no size \"ultra-99\": the sizes are hobby, launch, growth (list_database_sizes)"}}`},
		{dbTold{"GET /v1/database-sizes", 200, sizes}, "Growth",
			`{"error":{"code":"invalid_request","detail":"no size \"Growth\": the sizes are hobby, launch, growth (list_database_sizes)"}}`},
		{dbTold{"GET /v1/database-sizes", 409, dbRefusal}, "growth", ""},
	} {
		f.AnswerDatabases(c.sizes.route, c.sizes.status, c.sizes.body)
		f.AnswerDatabases("PATCH /v1/databases/{database_id}", 200, resized)
		dbSizesNotAsked(t, f, s, 50+i, obj("database", shop, "size", c.size), c.said)
	}
}

// dbSizesListed is the sizes as GET /v1/database-sizes answers them, in an account's own currency: made-up prices, its keys in the
// API's order and not in a sorted one.
func dbSizesListed() string {
	return `{"object":"list","data":[` +
		`{"id":"hobby","name":"Hobby","memory_mib":512,"price":{"monthly_usd":0},"free":true,"self_serve":true,"price_in":{"currency":"GBP","monthly":0,"hourly":0}},` +
		`{"id":"launch","name":"Launch","memory_mib":1024,"price":{"monthly_usd":1.5},"free":false,"self_serve":true,"price_in":{"currency":"GBP","monthly":1.2,"hourly":0.0016}},` +
		`{"id":"growth","name":"Growth","memory_mib":2048,"price":{"monthly_usd":2.5},"free":false,"self_serve":true,"price_in":{"currency":"GBP","monthly":2,"hourly":0.0027}}],` +
		`"default":"launch","free":"hobby","currency":"USD","plans":{"team_monthly_usd":9,"pro_monthly_usd":3},"storage":{"included_disk_gb":1},` +
		`"usage":[{"id":"egress_gb","name":"Egress","unit":"GB","price_usd":0.01}],"you":{"currency":"GBP","free":false,"default":"launch","may":["launch","growth"]}}`
}

// dbSizesNotAsked calls resize_database where it is to fail before it asks anything of the database: its answer is `said` (or, where
// that is "", the stand-in's refusal in the API's words), and the only call it made was for the sizes.
func dbSizesNotAsked(t *testing.T, f *fakeapi.Server, s *session, id int, args map[string]any, said string) {
	t.Helper()
	before := len(f.Requests())
	failed, got := s.said(id, "resize_database", args)
	switch {
	case !failed:
		t.Errorf("resize_database %v: %s, want it refused", args, got)
	case said != "" && got != said:
		t.Errorf("resize_database %v answered\n  %s\nwant\n  %s", args, got, said)
	case said == "" && !strings.Contains(got, `"status":409,"code":"conflict","detail":"the route's own words: <b> & \"é\""`):
		t.Errorf("resize_database %v, its sizes refused: %s", args, got)
	}
	if asked := askedOf(f.Requests()[before:]); !slices.Equal(asked, []string{"GET /v1/database-sizes"}) {
		t.Errorf("resize_database %v asked %q, want the sizes alone", args, asked)
	}
}
