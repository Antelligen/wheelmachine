package main

import (
	"strings"
	"testing"
)

// An extension turned on or off through wm-mcp (tools_databases_extensions.go), as the hosted server's set_extension does it:
// the extension's route of the database, sent on or off and answered as the API answered it. Its name goes into the route as it
// is, so a name of any other shape than the API's own - small letters, digits, _ and -, 63 at most - is refused before anything is
// asked.
func TestDatabaseToolsExtensions(t *testing.T) {
	f, s, shop := dbFake(t)
	D := "/v1/databases/" + shop
	extension := "PUT /v1/databases/{database_id}/extensions/{name}"
	refusedName := "say which extension: its name, as list_extensions gives it"
	runDatabaseCases(t, f, s, []dbCase{
		{tool: "set_extension", args: obj("database", "shop", "name", "postgis", "on", true),
			tell: []dbTold{{extension, 200, `{"object":"extension","name":"postgis","on":false,"state":"turning_on","version":null,` +
				`"default_version":"3.5.0","about":"<b> & é","turned_on_by":"service"}`}},
			asked: []string{"GET /v1/databases?limit=200", "PUT " + D + `/extensions/postgis {"on":true}`}},
		{tool: "set_extension", args: obj("database", shop, "name", "pg_trgm", "on", false),
			tell:  []dbTold{{extension, 200, `{"object":"extension","name":"pg_trgm","on":false,"state":"off"}`}},
			asked: []string{"PUT " + D + `/extensions/pg_trgm {"on":false}`}},
		{tool: "set_extension", args: obj("database", shop, "name", "uuid-ossp", "on", true),
			tell:  []dbTold{{extension, 200, `{"object":"extension","name":"uuid-ossp","on":true,"state":"on"}`}},
			asked: []string{"PUT " + D + `/extensions/uuid-ossp {"on":true}`}},
		{tool: "set_extension", args: obj("database", " ", "name", "postgis", "on", true), refused: "say which database: its id (db_...) or its name"},
		{tool: "set_extension", args: obj("database", shop, "on", true), refused: refusedName},
		{tool: "set_extension", args: obj("database", shop, "name", "PostGIS", "on", true), refused: refusedName},
		{tool: "set_extension", args: obj("database", shop, "name", "../sql", "on", true), refused: refusedName},
		{tool: "set_extension", args: obj("database", shop, "name", strings.Repeat("a", 64), "on", true), refused: refusedName},
		{tool: "set_extension", args: obj("database", shop, "name", "postgis"), refused: "say on: true to turn it on, or false to turn it off"},
	})
}
