package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// A database's tools of an agent's steps its person decides, as the hosted server's: what the database's rules let an agent do
// alone (get_database_agent_rules), who reads a table through the database's API (set_table_readers) - held there to the rule
// public, by default for the person's OK - and what came of a step that waits for that OK (database_request), read again until it
// is decided, as deploy_request reads Deploy's. Each is made of calls to the public API with the key this server runs with; a held
// step is answered with its request and where it waits for the person (databaseHeldAnswer), and is never approved here.

// The tools of an agent's steps its person decides, as the hosted server lists them.
func databaseAsksTools() []tool {
	return []tool{
		define("get_database_agent_rules", "Get what agents may do alone",
			"What your person's rules let an agent do to a database alone - change how people sign in (signin), who may connect (network), "+
				"webhooks, pause and resume (pause), its size, and deleting or bringing it back (delete) - each ask (it waits for their OK: the "+
				"answer is a request with a link to show them, and the step is done once they approve), alone (done at once, with an Undo for "+
				"them) or never (refused). Every rule is ask until they set it in the console.",
			object([]string{"database"},
				pDatabase),
			reads, onDatabases(dbGetDatabaseAgentRules)),
		define("set_table_readers", "Set who reads a table through the API",
			"Who reads a table or a view through the database's API: anyone (the API's public key: Leak Proof's mark for anyone, and the "+
				"anon role's grant), signed_in (every signed-in user: the mark for them, and the authenticated role's grant) or owner (its own "+
				"role alone). This is the mark Leak Proof answers LP003 to in SQL - never grant to leak_proof_public or leak_proof_signed_in "+
				"yourself: ask with this. Your person's rules decide (get_database_agent_rules, public): by default it waits for their OK - the "+
				"answer is a request with a link to show them - and is done once they approve; then your own SQL may add the row rules "+
				"(policies) that say which rows are read.",
			object([]string{"database", "table", "readers"},
				pDatabase,
				`"table":{"type":"string","minLength":1,"description":"The table or view: schema.name, or its name in public."}`,
				`"readers":{"type":"string","enum":["anyone","signed_in","owner"]}`),
			reads, onDatabases(dbSetTableReaders)),
		define("database_request", "Get what came of a step that waits",
			"What came of a step your person's rules made wait for their OK (a request, rq_...): waiting, done - with what puts it back "+
				"(undo), which they make - declined, failed or run out. With wait_s, read again until it is decided or wait_s runs out, up to "+
				"600 seconds a call; call again while it still waits. It runs out in a day.",
			object([]string{"request"},
				`"request":{"type":"string","minLength":1,"description":"The request's id (rq_...)."}`,
				`"wait_s":{"type":"number","minimum":0,"maximum":600,"description":"Seconds to wait for it to be decided."}`),
			reads, onDatabases(dbDatabaseRequest)),
	}
}

func dbGetDatabaseAgentRules(ctx context.Context, a *dbAPI, x *dbDatabaseArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	raw, err := a.get(ctx, path+"/agents/rules", nil)
	if err != nil {
		return nil, err
	}
	return dbPlain(raw, false)
}

type dbDatabaseRequestArgs struct {
	Request string   `json:"request"`
	WaitS   *float64 `json:"wait_s"`
}

func (x *dbDatabaseRequestArgs) check() error {
	if !dbIDShape(strings.TrimSpace(x.Request), "rq_") {
		return inputf("request is the id a step waiting for your person's OK was given (rq_...)")
	}
	return checkWait(x.WaitS)
}

// database_request: what came of a step its person's rules made wait for their OK - as the API says it; with wait_s, once it is
// decided, done or failed, or as it stands when wait_s runs out (as deploy_request waits).
func dbDatabaseRequest(ctx context.Context, a *dbAPI, x *dbDatabaseRequestArgs) (any, error) {
	id := strings.TrimSpace(x.Request)
	raw, err := a.get(ctx, "/v1/requests/"+id, nil)
	if err != nil {
		return nil, err
	}
	if x.WaitS != nil && *x.WaitS > 0 && dbAsksRequestOpen(raw) {
		if raw, err = dbAsksWaitDecided(ctx, a, id, raw, time.Duration(*x.WaitS*float64(time.Second))); err != nil {
			return nil, err
		}
	}
	return dbPlain(raw, false)
}

// Whether a request, as the API answered it, is still to be decided or carried out.
func dbAsksRequestOpen(raw []byte) bool {
	var q struct {
		State string `json:"state"`
	}
	return json.Unmarshal(raw, &q) == nil && requestOpen(q.State)
}

// The request as the API answers it once it is no longer open, or as it stands when `wait` runs out. The hosted server watches its
// own record of the request and then asks the API once more; wm-mcp has the API alone, so it asks it as deploy_request does - a
// second after the wait began, then a second later each time, to five (requestPoll, requestPollMost) - each read one of the key's
// calls a minute, and the last read the answer.
func dbAsksWaitDecided(ctx context.Context, a *dbAPI, id string, raw []byte, wait time.Duration) ([]byte, error) {
	until := time.Now().Add(wait)
	for every := requestPoll; dbAsksRequestOpen(raw); every = min(every+requestPoll, requestPollMost) {
		left := time.Until(until)
		if left <= 0 {
			break
		}
		t := time.NewTimer(min(every, left))
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
		var err error
		if raw, err = a.get(ctx, "/v1/requests/"+id, nil); err != nil {
			return nil, err
		}
	}
	return raw, nil
}

// Who reads a table through the database's API, as the route takes it: anyone (its public key), every signed-in user, or the
// table's own role alone. Held here so that another word is put right before anything is asked.
const (
	dbReadersAnyone   = "anyone"
	dbReadersSignedIn = "signed_in"
	dbReadersOwner    = "owner"
)

type dbTableReadersArgs struct {
	Database string `json:"database"`
	Table    string `json:"table"`
	Readers  string `json:"readers"`
}

func (x *dbTableReadersArgs) check() error {
	if strings.TrimSpace(x.Database) == "" || strings.TrimSpace(x.Table) == "" {
		return inputf("say which database and which table: schema.name, or its name in public")
	}
	if x.Readers != dbReadersAnyone && x.Readers != dbReadersSignedIn && x.Readers != dbReadersOwner {
		return inputf("readers is anyone, signed_in or owner")
	}
	return nil
}

// set_table_readers: who reads a table through the API, asked of its route, held there to the database's rule public - by default
// for the person's OK - and a held one answered with where it waits.
func dbSetTableReaders(ctx context.Context, a *dbAPI, x *dbTableReadersArgs) (any, error) {
	path, err := a.databasePath(ctx, x.Database)
	if err != nil {
		return nil, err
	}
	schema, table, err := dbReadersTable(strings.TrimSpace(x.Table))
	if err != nil {
		return nil, inputf("table is schema.name, or its name in public: a name of 1 to 63 characters")
	}
	raw, err := a.send(ctx, http.MethodPut, path+"/tables/"+url.PathEscape(schema)+"/"+url.PathEscape(table)+"/readers", nil,
		map[string]any{"readers": x.Readers})
	if err != nil {
		return nil, err
	}
	if held, ok := a.databaseHeldAnswer(ctx, raw); ok {
		return held, nil
	}
	return dbPlain(raw, false)
}

// A table as an export or an import names it - "table" or "schema.table", the schema public where it is left out - each name held
// to an identifier's rules: the schema and the table. The API's own rule, as set_table_readers is given a table to name.
func dbReadersTable(name string) (string, string, error) {
	schema, table, two := strings.Cut(name, ".")
	if !two {
		schema, table = "public", name
	}
	if _, err := dbIdent("schema", schema); err != nil {
		return "", "", err
	}
	if _, err := dbIdent("table", table); err != nil {
		return "", "", err
	}
	return schema, table, nil
}
