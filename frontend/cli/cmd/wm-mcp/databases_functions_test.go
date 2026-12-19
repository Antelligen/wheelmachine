package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"testing"

	"wheelmachine/frontend/cli/internal/fakeapi"
)

// A database's server functions through wm-mcp (tools_databases_functions.go), as the hosted server's tools make them: listed,
// their code and their logs read, deployed with verify_jwt sent only where it is said, deleted, restored - a deleted one with
// nothing sent, a version before with previous - and a secret set and taken away; each on its own route of the database, named
// in it as the API names a function, and answered as the API answered it. A name of any other shape, files that are none, a
// version that is not previous, a secret's name the service keeps for itself and a secret with no value are refused before
// anything is asked.
func TestDatabaseToolsFunctions(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	function := "/v1/databases/{database_id}/functions/{function}"
	secret := "PUT /v1/databases/{database_id}/function-secrets/{secret_name}"
	named := "name the function with a letter, then letters, digits, '-' or '_', 64 at most"
	secretNamed := "a secret's name is letters, digits and '_', not beginning with a digit, 128 at most"
	files := obj("index.ts", "Deno.serve(() => new Response('hi'))", "lib/words.ts", `export const hi = "<b> & é"`)
	deployed := `{"object":"function","name":"hello","version":3,"previous":2,"verify_jwt":true,"url":"https://shop.example/functions/v1/hello","said":"<b> & é"}`
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "list_functions", args: obj("database", "shop"),
			tell: []dbTold{{"GET /v1/databases/{database_id}/functions", 200, `{"object":"list","data":[{"name":"hello","url":"https://shop.example/functions/v1/hello",` +
				`"version":2,"verify_jwt":true,"previous":1,"last_call":null}],"deleted":[{"name":"old","kept_until":"2026-12-06T09:00:00Z"}]}`}},
			asked: []string{"GET /v1/databases?limit=200", "GET " + D + "/functions"}},
		{tool: "list_functions", args: obj("database", ""), refused: "say which database: its id (db_...) or its name"},

		{tool: "get_function_code", args: obj("database", shop, "name", "hello"),
			tell: []dbTold{{"GET " + function + "/files", 200, `{"object":"function_code","name":"hello","version":3,"files":[{"path":"index.ts","size":38,` +
				`"text":"Deno.serve(() => new Response('hi'))"},{"path":"logo.png","size":2048,"text":null}]}`}},
			asked: []string{"GET " + D + "/functions/hello/files"}},
		{tool: "get_function_code", args: obj("database", shop, "name", "hello/../x"), refused: named},
		{tool: "get_function_code", args: obj("database", shop, "name", "9lives"), refused: named},
		{tool: "get_function_code", args: obj("database", shop, "name", "a"+strings.Repeat("b", 64)), refused: named},
		{tool: "get_function_code", args: obj("name", "hello"), refused: "say which database: its id (db_...) or its name"},

		{tool: "deploy_function", args: obj("database", shop, "name", "hello", "files", files),
			tell: []dbTold{{"PUT " + function, 200, deployed}},
			asked: []string{"PUT " + D + `/functions/hello {"files":{"index.ts":"Deno.serve(() => new Response('hi'))",` +
				`"lib/words.ts":"export const hi = \"<b> & é\""}}`}},
		// (verify_jwt said, false among what may be said: sent)
		{tool: "deploy_function", args: obj("database", "shop", "name", "Hook_1-a", "files", obj("index.js", "export default () => 1"), "verify_jwt", false),
			tell:  []dbTold{{"PUT " + function, 200, `{"object":"function","name":"Hook_1-a","version":1,"previous":null,"verify_jwt":false}`}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/functions/Hook_1-a {"files":{"index.js":"export default () => 1"},"verify_jwt":false}`}},
		{tool: "deploy_function", args: obj("database", shop, "name", "hello", "files", obj()),
			refused: "files is the function's files, each path to its text, with index.ts or index.js among them"},
		{tool: "deploy_function", args: obj("database", shop, "name", "-hello", "files", files), refused: named},

		{tool: "get_function_logs", args: obj("database", shop, "name", "hello"),
			tell: []dbTold{{"GET " + function + "/logs", 200, `{"object":"function_logs","name":"hello","lines":[{"stream":"out","text":"<b> & é",` +
				`"at":"2026-12-05T09:00:00Z"},{"stream":"run","text":"stopped: out of memory","at":"2026-12-05T09:00:01Z"}],"calls":[{"method":"POST","status":200}]}`}},
			asked: []string{"GET " + D + "/functions/hello/logs"}},
		{tool: "get_function_logs", args: obj("database", shop, "name", ""), refused: named},

		{tool: "delete_function", args: obj("database", shop, "name", "hello"),
			tell:  []dbTold{{"DELETE " + function, 200, `{"object":"function","name":"hello","deleted":true,"kept_until":"2026-12-06T09:00:00Z"}`}},
			asked: []string{"DELETE " + D + "/functions/hello"}},
		{tool: "delete_function", args: obj("database", shop, "name", "hello world"), refused: named},

		// (no version: a deleted function brought back, with nothing sent but an empty object)
		{tool: "restore_function", args: obj("database", shop, "name", "hello"),
			tell:  []dbTold{{"POST " + function + "/restore", 200, `{"object":"function","name":"hello","version":3,"restored":"deleted"}`}},
			asked: []string{"POST " + D + "/functions/hello/restore {}"}},
		{tool: "restore_function", args: obj("database", shop, "name", "hello", "version", "previous"),
			tell:  []dbTold{{"POST " + function + "/restore", 200, `{"object":"function","name":"hello","version":2,"previous":3}`}},
			asked: []string{"POST " + D + `/functions/hello/restore {"version":"previous"}`}},
		{tool: "restore_function", args: obj("database", shop, "name", "hello", "version", "latest"),
			refused: `version is "previous", or left out to bring a deleted function back`},
		{tool: "restore_function", args: obj("database", shop, "name", "9", "version", "previous"), refused: named},

		{tool: "set_function_secret", args: obj("database", shop, "name", "PAYMENTS_KEY", "value", "made-up-value"),
			tell:  []dbTold{{secret, 200, `{"object":"function_secret","name":"PAYMENTS_KEY","set_at":"2026-12-05T09:00:00Z"}`}},
			asked: []string{"PUT " + D + `/function-secrets/PAYMENTS_KEY {"value":"made-up-value"}`}},
		// (a value of nothing is a value: it is sent)
		{tool: "set_function_secret", args: obj("database", "shop", "name", "_empty", "value", ""),
			tell:  []dbTold{{secret, 200, `{"object":"function_secret","name":"_empty"}`}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/function-secrets/_empty {"value":""}`}},
		{tool: "set_function_secret", args: obj("name", "PAYMENTS_KEY", "value", "made-up-value"), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "9KEY", "value", "made-up-value"), refused: secretNamed},
		{tool: "set_function_secret", args: obj("database", shop, "name", "MY-KEY", "value", "made-up-value"), refused: secretNamed},
		{tool: "set_function_secret", args: obj("database", shop, "name", strings.Repeat("K", 129), "value", "made-up-value"), refused: secretNamed},
		{tool: "set_function_secret", args: obj("database", shop, "name", "path", "value", "made-up-value"),
			refused: "a function is given PATH itself: name the secret otherwise"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "supabase_url", "value", "made-up-value"),
			refused: "names beginning SUPABASE_ are the service's own: name the secret otherwise"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "WHEELBASE_TOKEN", "value", "made-up-value"),
			refused: "names beginning WHEELBASE_ are the service's own: name the secret otherwise"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "DENO_DIR", "value", "made-up-value"),
			refused: "this name is the service's own: name the secret otherwise"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "ld_preload", "value", "made-up-value"),
			refused: "this name is the service's own: name the secret otherwise"},
		{tool: "set_function_secret", args: obj("database", shop, "name", "PAYMENTS_KEY"), refused: "value is the secret"},

		// taken away: its name alone in the route, and the route's nothing said in the tool's own words
		{tool: "delete_function_secret", args: obj("database", shop, "name", "PAYMENTS_KEY"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/function-secrets/{secret_name}", 204, ""}},
			asked: []string{"DELETE " + D + "/function-secrets/PAYMENTS_KEY"},
			want:  `{"deleted":"PAYMENTS_KEY","object":"database_function_secret"}`},
		{tool: "delete_function_secret", args: obj("database", "shop", "name", "_empty"),
			tell:  []dbTold{{"DELETE /v1/databases/{database_id}/function-secrets/{secret_name}", 204, ""}},
			asked: []string{"GET /v1/databases?limit=200", "DELETE " + D + "/function-secrets/_empty"},
			want:  `{"deleted":"_empty","object":"database_function_secret"}`},
		{tool: "delete_function_secret", args: obj("name", "PAYMENTS_KEY"), refused: "say which database: its id (db_...) or its name"},
		{tool: "delete_function_secret", args: obj("database", shop, "name", "MY-KEY"), refused: secretNamed},
		{tool: "delete_function_secret", args: obj("database", shop, "name", "../KEY"), refused: secretNamed},
		{tool: "delete_function_secret", args: obj("database", shop, "name", strings.Repeat("K", 129)), refused: secretNamed},
	})
}

// A function secret's value goes to the API in the body of its one call, and nowhere else: not into what the tool answers -
// whether the API takes it or refuses it, or the tool refuses its name - nor into what wm-mcp writes to its log.
func TestDatabaseToolsFunctionsSecretValueGoesToTheAPIAlone(t *testing.T) {
	f := fakeapi.New(t)
	f.OpenDatabases()
	shop := f.AddDatabase("shop")
	var logged bytes.Buffer
	srv := newServer(log.New(&logged, "", 0), connectTo(f))
	value := "made-up-value-of-a-secret"
	for _, c := range []struct {
		name   string
		status int
		body   string
		failed bool
	}{
		{"PAYMENTS_KEY", 200, `{"object":"function_secret","name":"PAYMENTS_KEY","set_at":"2026-12-05T09:00:00Z"}`, false},
		{"PAYMENTS_KEY", 409, dbRefusal, true},
		{"SUPABASE_URL", 200, `{"object":"function_secret","name":"SUPABASE_URL"}`, true},
	} {
		f.AnswerDatabases("PUT /v1/databases/{database_id}/function-secrets/{secret_name}", c.status, c.body)
		params, err := json.Marshal(obj("name", "set_function_secret", "arguments", obj("database", shop, "name", c.name, "value", value)))
		if err != nil {
			t.Fatal(err)
		}
		res, rpc := srv.call(context.Background(), params)
		if rpc != nil {
			t.Fatalf("set_function_secret %s: %s", c.name, rpc.Message)
		}
		if said := compact(res); res["isError"] != c.failed || strings.Contains(said, value) {
			t.Errorf("set_function_secret %s, answered %d: %s", c.name, c.status, said)
		}
	}
	sent := 0
	for _, r := range f.Requests() {
		if strings.Contains(string(r.Body), value) {
			sent++
			if r.Method != "PUT" || r.Escaped != "/v1/databases/"+shop+"/function-secrets/PAYMENTS_KEY" {
				t.Errorf("the value went to %s %s", r.Method, r.Escaped)
			}
		}
		if strings.Contains(r.Escaped+"?"+r.Query.Encode()+fmt.Sprint(r.Header), value) {
			t.Errorf("the value went into %s %s or its head", r.Method, r.Escaped)
		}
	}
	if sent != 2 || !strings.Contains(logged.String(), "set_function_secret") || strings.Contains(logged.String(), value) {
		t.Errorf("the value was sent %d times; the log says %q", sent, logged.String())
	}
}
