package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"wheelmachine/frontend/cli/api"
	"wheelmachine/frontend/cli/internal/fakeapi"
)

// What a database's rules let an agent do alone, and who reads a table through the database's API (tools_databases_asks.go): each
// sent to its route as the hosted server sends it, the table named as schema.name or by its name in public; a step the rules hold
// for the person's OK is answered with its request and where it waits for them, and nothing approves it here.
func TestDatabaseToolsAsks(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	rules := `{"object":"database_agent_rules","database":"` + shop + `","rules":{"public":"ask","signin":"ask","network":"never",` +
		`"webhooks":"alone","pause":"ask","size":"ask","delete":"never"}}`
	readers := `{"schema":"public","table":"orders","readers":"anyone","note":"<b> & é"}`
	request := `{"object":"request","id":"rq_00000000000000000000000002","kind":"database","state":"waiting","database":"` + shop + `","rule":"public"}`
	note := "Waiting for your person's OK: nothing is done yet. Their rules for this database make agents ask first for this. Show them this " +
		"link, where request rq_00000000000000000000000002 waits for them to approve or decline it with one press: " +
		"https://app.wheelmachine.ai/wheelbase/" + shop + "/agents?account=acc_test - then wait for their answer with database_request and " +
		"wait_s, up to 600 seconds a call, again while it still waits. Once approved it is done as you asked, and they can undo it. It runs out in a day."
	badTable := "table is schema.name, or its name in public: a name of 1 to 63 characters"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "get_database_agent_rules", args: obj("database", shop),
			tell:  []dbTold{{"GET /v1/databases/{database_id}/agents/rules", 200, rules}},
			asked: []string{"GET " + D + "/agents/rules"}},
		{tool: "get_database_agent_rules", args: obj(), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_table_readers", args: obj("database", shop, "table", "orders", "readers", "anyone"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/tables/{schema}/{table}/readers", 200, readers}},
			asked: []string{"PUT " + D + `/tables/public/orders/readers {"readers":"anyone"}`}},
		// (schema.name, trimmed, each name escaped in the route whatever it holds)
		{tool: "set_table_readers", args: obj("database", "shop", "table", " app.a b/c ", "readers", "signed_in"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/tables/{schema}/{table}/readers", 200, readers}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/tables/app/a%20b%2Fc/readers {"readers":"signed_in"}`}},
		// (held for the person's OK: the request, with where it waits for them, and who the key is - nothing that approves it)
		{tool: "set_table_readers", args: obj("database", shop, "table", "orders", "readers", "owner"),
			tell:  []dbTold{{"PUT /v1/databases/{database_id}/tables/{schema}/{table}/readers", 202, request}},
			asked: []string{"PUT " + D + `/tables/public/orders/readers {"readers":"owner"}`, "GET /v1/me"},
			want:  strings.TrimSuffix(request, "}") + `,"note":` + compact(note) + "}"},
		{tool: "set_table_readers", args: obj("database", shop, "table", "orders", "readers", "everyone"), refused: "readers is anyone, signed_in or owner"},
		{tool: "set_table_readers", args: obj("database", shop, "table", " ", "readers", "owner"),
			refused: "say which database and which table: schema.name, or its name in public"},
		{tool: "set_table_readers", args: obj("table", "orders", "readers", "owner"),
			refused: "say which database and which table: schema.name, or its name in public"},
		{tool: "set_table_readers", args: obj("database", shop, "table", `app.or\ders`, "readers", "owner"), refused: badTable},
		{tool: "set_table_readers", args: obj("database", shop, "table", ".orders", "readers", "owner"), refused: badTable},
		{tool: "set_table_readers", args: obj("database", shop, "table", strings.Repeat("t", 64), "readers", "owner"), refused: badTable},
	})
}

// dbAsksStep is an agent's step of a database as GET /v1/requests/{id} answers it while it waits for its person's OK, or once it is
// done: a request of kind database, made by an agent, waiting on a person who could make it themselves.
func dbAsksStep(id, database, state string) api.Request {
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	you := api.PersonName{ID: "acc_test", Name: "You"}
	rule, what := "pause", "Pause shop"
	q := api.Request{ID: id, Object: "request", Kind: "database", Way: "agent", Holder: you, Receiver: you, AskedBy: you, State: state,
		WaitingOn: &api.WaitingOn{Who: "person"}, CreatedAt: at, ExpiresAt: at.Add(24 * time.Hour), Rule: &rule, What: &what,
		Call:  &api.RequestCall{Method: "POST", Path: "/v1/databases/" + database + "/pause", Body: json.RawMessage(`{}`)},
		Agent: &api.RequestAgent{Name: "Build Helper", Kind: "known"}}
	if state == "done" {
		done, status := at.Add(time.Minute), 200
		q.WaitingOn, q.DecidedBy, q.DoneAt, q.Call.Status = nil, &you, &done, &status
	}
	return q
}

// What came of a step that waits for the person's OK (database_request), as GET /v1/requests/{id} answers it: at once; or, with
// wait_s, read again until it is decided - answered within seconds of it - or as it stands once wait_s runs out, as deploy_request
// reads Deploy's. Only the request is read: nothing approves it here. One the key does not see is refused in the API's words.
func TestDatabaseToolsAsksRequestWaits(t *testing.T) {
	f := fakeapi.New(t)
	f.OpenDatabases()
	shop := f.AddDatabase("shop")
	waiting := dbAsksStep("rq_00000000000000000000000001", shop, "waiting")
	done := dbAsksStep("rq_00000000000000000000000003", shop, "done")
	// (kept before the first call, as the stand-in's fields are set; DecideDatabaseStep decides one while a call waits)
	f.Asks = append(f.Asks, waiting, done)
	s := start(t, connectTo(f))
	s.initialize("2025-11-25")
	shape := "request is the id a step waiting for your person's OK was given (rq_...)"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "database_request", args: obj("request", waiting.ID),
			asked: []string{"GET /v1/requests/" + waiting.ID}, want: compact(waiting)},
		// (decided already: answered at once, whatever wait_s says)
		{tool: "database_request", args: obj("request", " "+done.ID+" ", "wait_s", 60),
			asked: []string{"GET /v1/requests/" + done.ID}, want: compact(done)},
		{tool: "database_request", args: obj("request", "rq_1"), refused: shape},
		{tool: "database_request", args: obj("request", "dep_00000000000000000000000001"), refused: shape},
		{tool: "database_request", args: obj(), refused: shape},
		{tool: "database_request", args: obj("request", waiting.ID, "wait_s", 601), refused: "wait_s is between 0 and 600"},
		{tool: "database_request", args: obj("request", waiting.ID, "wait_s", -1), refused: "wait_s is between 0 and 600"},
	})

	nobodys := "rq_00000000000000000000000009"
	before := len(f.Requests())
	failed, said := s.said(10, "database_request", obj("request", nobodys))
	var got struct {
		Error failure `json:"error"`
	}
	if err := json.Unmarshal([]byte(said), &got); err != nil || !failed || got.Error.Status != 404 || got.Error.Code != "not_found" ||
		got.Error.Detail != "No such request" || got.Error.RequestID == "" {
		t.Errorf("a request nobody asked: %v %s", failed, said)
	}
	if asked := askedOf(f.Requests()[before:]); len(asked) != 1 || asked[0] != "GET /v1/requests/"+nobodys {
		t.Errorf("a request nobody asked: asked %q", asked)
	}

	onlyRead := func(asked []string, id string) bool {
		for _, a := range asked {
			if a != "GET /v1/requests/"+id {
				return false
			}
		}
		return true
	}
	// still waiting once wait_s runs out: as it stands then, read more than once
	before, began := len(f.Requests()), time.Now()
	failed, said = s.said(11, "database_request", obj("request", waiting.ID, "wait_s", 1.5))
	took, asked := time.Since(began), askedOf(f.Requests()[before:])
	if failed || said != compact(waiting) || took < 1500*time.Millisecond || len(asked) < 2 || !onlyRead(asked, waiting.ID) {
		t.Errorf("waiting once wait_s ran out, after %s: %v %s, asked %q", took, failed, said, asked)
	}

	// decided while it waits: answered within seconds of it, as the request is now
	decided := make(chan time.Time, 1)
	go func() {
		time.Sleep(300 * time.Millisecond)
		if !f.DecideDatabaseStep(waiting.ID, true) {
			t.Errorf("%s did not wait to be decided", waiting.ID)
		}
		decided <- time.Now()
	}()
	before = len(f.Requests())
	failed, said = s.said(12, "database_request", obj("request", waiting.ID, "wait_s", 60))
	answered, asked := time.Now(), askedOf(f.Requests()[before:])
	at := <-decided
	var now struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(said), &now); err != nil || failed || now.State != "done" || said != compact(f.Asks[0]) || !onlyRead(asked, waiting.ID) {
		t.Errorf("decided while it waited: %v %s, asked %q", failed, said, asked)
	}
	if after := answered.Sub(at); after > 3*time.Second {
		t.Errorf("answered %s after it was decided", after)
	}
}
